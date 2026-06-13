package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wingitman/scry/internal/report"
	"github.com/wingitman/scry/internal/target"
	"github.com/wingitman/scry/internal/tasks"
)

func GenerateArtifacts(runDir string, info target.Info, task tasks.Task) ([]report.Artifact, error) {
	testsDir := filepath.Join(runDir, "tests")
	if err := os.MkdirAll(testsDir, 0o755); err != nil {
		return nil, err
	}

	artifacts := []report.Artifact{}
	readme := filepath.Join(testsDir, "README.md")
	if err := os.WriteFile(readme, []byte(testReadme(info, task)), 0o644); err != nil {
		return nil, err
	}
	artifacts = append(artifacts, report.Artifact{Path: "tests/README.md", Description: "Explains generated tests and their proof scope.", Command: "open tests/README.md"})

	switch task.Meta.ID {
	case "security":
		more, err := securityArtifacts(testsDir, info)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, more...)
	case "build-run":
		more, err := buildRunArtifacts(testsDir, info)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, more...)
	case "automated-tests":
		more, err := automatedTestArtifacts(testsDir, info)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, more...)
	case "fuzz-tests":
		more, err := fuzzArtifacts(testsDir, info)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, more...)
	case "summarise-project":
		more, err := summaryArtifacts(testsDir)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, more...)
	}

	if err := writeRunTests(runDir); err != nil {
		return nil, err
	}
	artifacts = append(artifacts, report.Artifact{Path: "run-tests.sh", Description: "Runs every generated shell test artifact.", Command: "./run-tests.sh"})
	return artifacts, nil
}

func securityArtifacts(testsDir string, info target.Info) ([]report.Artifact, error) {
	if info.Kind == target.KindWebsite && info.Website != nil {
		path := filepath.Join(testsDir, "security_headers.sh")
		script := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

target=%q
headers_file="$(mktemp)"
trap 'rm -f "$headers_file"' EXIT

curl -fsSI "$target" > "$headers_file"

missing=0
check_header() {
  local header="$1"
  if ! awk -v h="$header" 'BEGIN{IGNORECASE=1} $0 ~ "^" h ":" {found=1} END{exit found ? 0 : 1}' "$headers_file"; then
    printf 'missing security header: %%s\n' "$header"
    missing=1
  else
    printf 'present security header: %%s\n' "$header"
  fi
}

check_header "Content-Security-Policy"
check_header "X-Content-Type-Options"
check_header "Referrer-Policy"

if [[ "$target" == https://* ]]; then
  check_header "Strict-Transport-Security"
fi

exit "$missing"
`, info.Website.URL)
		if err := writeExecutable(path, script); err != nil {
			return nil, err
		}
		return []report.Artifact{{Path: "tests/security_headers.sh", Description: "Checks passive HTTP response security headers.", Command: "bash tests/security_headers.sh"}}, nil
	}

	targetPath := info.Root
	if info.Kind == target.KindFile && info.File != nil {
		targetPath = info.File.Path
	}
	path := filepath.Join(testsDir, "security_static_checks.sh")
	script := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

target=${1:-%q}

if ! command -v rg >/dev/null 2>&1; then
  printf 'rg is required for this generated static security check\n' >&2
  exit 2
fi

status=0
run_check() {
  local name="$1"
  local pattern="$2"
  printf '\n[%%s]\n' "$name"
  if rg --hidden --glob '!/.git/**' --glob '!node_modules/**' --glob '!vendor/**' --glob '!dist/**' --glob '!build/**' --glob '!target/**' --glob '!.scry/**' -n "$pattern" "$target"; then
    status=1
  else
    printf 'no matches\n'
  fi
}

run_check "possible hard-coded secret assignment" '(?i)(api[_-]?key|secret|password|token)\s*[:=]\s*["'"''][^"'"'']{8,}["'"'']'
run_check "possible AWS access key" 'AKIA[0-9A-Z]{16}'
run_check "possible dangerous eval/exec" '\b(eval|exec)\s*\('
run_check "possible shell execution" '\b(system|popen|exec.Command|child_process\.exec)\b'

exit "$status"
`, targetPath)
	if err := writeExecutable(path, script); err != nil {
		return nil, err
	}
	return []report.Artifact{{Path: "tests/security_static_checks.sh", Description: "Searches the target for common secret and dangerous execution patterns.", Command: "bash tests/security_static_checks.sh"}}, nil
}

func buildRunArtifacts(testsDir string, info target.Info) ([]report.Artifact, error) {
	path := filepath.Join(testsDir, "build_and_run.sh")
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n\n")
	if info.Project == nil {
		b.WriteString("printf 'target is not a project; no build/run commands detected\\n' >&2\nexit 2\n")
	} else {
		b.WriteString(fmt.Sprintf("cd %q\n\n", info.Project.Root))
		if len(info.Project.BuildCommands) == 0 {
			b.WriteString("printf 'no build command detected\\n'\n")
		} else {
			for _, cmd := range info.Project.BuildCommands {
				b.WriteString(fmt.Sprintf("printf '\\n$ %s\\n'\n%s\n", shellEscapeForPrintf(cmd.Command), cmd.Command))
			}
		}
		if len(info.Project.TestCommands) > 0 {
			for _, cmd := range info.Project.TestCommands {
				b.WriteString(fmt.Sprintf("printf '\\n$ %s\\n'\n%s\n", shellEscapeForPrintf(cmd.Command), cmd.Command))
			}
		}
		if len(info.Project.RunCommands) > 0 {
			b.WriteString("\nif [[ \"${SCRY_ALLOW_RUN:-0}\" == \"1\" ]]; then\n")
			for _, cmd := range info.Project.RunCommands {
				b.WriteString(fmt.Sprintf("  printf '\\n$ timeout 20s %s\\n'\n  timeout 20s %s || true\n", shellEscapeForPrintf(cmd.Command), cmd.Command))
			}
			b.WriteString("else\n")
			b.WriteString("  printf '\\nrun commands detected but skipped. Set SCRY_ALLOW_RUN=1 to execute them with a 20 second timeout.\\n'\n")
			for _, cmd := range info.Project.RunCommands {
				b.WriteString(fmt.Sprintf("  printf 'would run: %s\\n'\n", shellEscapeForPrintf(cmd.Command)))
			}
			b.WriteString("fi\n")
		}
	}
	if err := writeExecutable(path, b.String()); err != nil {
		return nil, err
	}
	return []report.Artifact{{Path: "tests/build_and_run.sh", Description: "Runs detected build/test commands and optionally starts detected run commands.", Command: "bash tests/build_and_run.sh"}}, nil
}

func automatedTestArtifacts(testsDir string, info target.Info) ([]report.Artifact, error) {
	path := filepath.Join(testsDir, "run_detected_tests.sh")
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n\n")
	if info.Project == nil || len(info.Project.TestCommands) == 0 {
		b.WriteString("printf 'no test command detected for this target\\n' >&2\nexit 2\n")
	} else {
		b.WriteString(fmt.Sprintf("cd %q\n\n", info.Project.Root))
		for _, cmd := range info.Project.TestCommands {
			b.WriteString(fmt.Sprintf("printf '\\n$ %s\\n'\n%s\n", shellEscapeForPrintf(cmd.Command), cmd.Command))
		}
	}
	if err := writeExecutable(path, b.String()); err != nil {
		return nil, err
	}
	return []report.Artifact{{Path: "tests/run_detected_tests.sh", Description: "Runs test commands detected from project markers.", Command: "bash tests/run_detected_tests.sh"}}, nil
}

func fuzzArtifacts(testsDir string, info target.Info) ([]report.Artifact, error) {
	path := filepath.Join(testsDir, "run_fuzz.sh")
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n\n")
	if info.Project != nil && hasMarker(info.Project.Markers, "go.mod") {
		b.WriteString(fmt.Sprintf("cd %q\n", info.Project.Root))
		b.WriteString("go test ./... -run=^$ -fuzz=. -fuzztime=${SCRY_FUZZ_TIME:-30s}\n")
	} else {
		b.WriteString("printf 'scry could not infer a language-native fuzz command for this target\\n' >&2\n")
		b.WriteString("printf 'add a project-specific fuzz harness, then update this script.\\n' >&2\n")
		b.WriteString("exit 2\n")
	}
	if err := writeExecutable(path, b.String()); err != nil {
		return nil, err
	}
	return []report.Artifact{{Path: "tests/run_fuzz.sh", Description: "Runs detected language-native fuzz tests where supported.", Command: "bash tests/run_fuzz.sh"}}, nil
}

func summaryArtifacts(testsDir string) ([]report.Artifact, error) {
	path := filepath.Join(testsDir, "report_completeness.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail

report=${1:-report.md}
required=("# Scry Report" "## Investigation" "## Testable Hypotheses And Programmatic Tests" "## Findings" "## Summary" "## Steps To Resolve The Task")

for section in "${required[@]}"; do
  if ! grep -Fq "$section" "$report"; then
    printf 'missing report section: %s\n' "$section" >&2
    exit 1
  fi
done

printf 'report contains required sections\n'
`
	if err := writeExecutable(path, script); err != nil {
		return nil, err
	}
	return []report.Artifact{{Path: "tests/report_completeness.sh", Description: "Checks that the generated report contains required sections.", Command: "bash tests/report_completeness.sh"}}, nil
}

func writeRunTests(runDir string) error {
	path := filepath.Join(runDir, "run-tests.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

for test_script in tests/*.sh; do
  [[ -e "$test_script" ]] || continue
  printf '\n==> %s\n' "$test_script"
  bash "$test_script"
done
`
	return writeExecutable(path, script)
}

func testReadme(info target.Info, task tasks.Task) string {
	return fmt.Sprintf("# Generated Test Artifacts\n\n"+
		"Task: `%s` - %s\n"+
		"Target: `%s` (%s)\n\n"+
		"These files are generated by scry to make task-relevant claims proveable or disproveable by the end user.\n\n"+
		"Run all generated shell tests from the run directory:\n\n"+
		"```bash\n./run-tests.sh\n```\n\n"+
		"Generated tests are intentionally conservative. Review them before copying them into the target project.\n",
		task.Meta.ID, task.Meta.Name, info.DisplayName, info.Kind)
}

func writeExecutable(path, content string) error {
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		return err
	}
	return os.Chmod(path, 0o755)
}

func hasMarker(markers []string, marker string) bool {
	for _, value := range markers {
		if value == marker {
			return true
		}
	}
	return false
}

func shellEscapeForPrintf(value string) string {
	return strings.ReplaceAll(value, "'", "'\\''")
}
