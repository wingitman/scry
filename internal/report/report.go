package report

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wingitman/scry/internal/target"
	"github.com/wingitman/scry/internal/tasks"
)

type Finding struct {
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	Evidence    string `json:"evidence"`
	Testable    bool   `json:"testable"`
	ProofStatus string `json:"proof_status"`
}

type Artifact struct {
	Path        string `json:"path"`
	Description string `json:"description"`
	Command     string `json:"command"`
}

type Data struct {
	GeneratedAt      time.Time      `json:"generated_at"`
	RunDir           string         `json:"run_dir"`
	Task             tasks.Metadata `json:"task"`
	TaskSource       string         `json:"task_source"`
	Target           target.Info    `json:"target"`
	Findings         []Finding      `json:"findings"`
	Artifacts        []Artifact     `json:"artifacts"`
	Summary          string         `json:"summary"`
	ResolutionSteps  []string       `json:"resolution_steps"`
	LLMUsed          bool           `json:"llm_used"`
	LLMSkippedReason string         `json:"llm_skipped_reason,omitempty"`
	LLMAnalysis      string         `json:"llm_analysis,omitempty"`
}

func Write(runDir string, data Data) (string, string, error) {
	mdPath := filepath.Join(runDir, "report.md")
	jsonPath := filepath.Join(runDir, "report.json")

	if err := os.WriteFile(mdPath, []byte(Markdown(data)), 0o644); err != nil {
		return "", "", err
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(jsonPath, append(encoded, '\n'), 0o644); err != nil {
		return "", "", err
	}
	return mdPath, jsonPath, nil
}

func Markdown(data Data) string {
	var b strings.Builder
	b.WriteString("# Scry Report\n\n")
	b.WriteString(fmt.Sprintf("- Task: `%s` - %s\n", data.Task.ID, data.Task.Name))
	b.WriteString(fmt.Sprintf("- Target: `%s` (%s)\n", data.Target.DisplayName, data.Target.Kind))
	b.WriteString(fmt.Sprintf("- Generated: %s\n", data.GeneratedAt.Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("- Run directory: `%s`\n\n", data.RunDir))

	b.WriteString("## Investigation\n\n")
	b.WriteString(investigation(data.Target))
	b.WriteString("\n")

	b.WriteString("## Testable Hypotheses And Programmatic Tests\n\n")
	if len(data.Artifacts) == 0 {
		b.WriteString("No runnable test artifacts were generated for this task.\n\n")
	} else {
		b.WriteString("The following files were generated so the end user can prove or disprove task-relevant claims programmatically.\n\n")
		b.WriteString("| Artifact | Purpose | Invoke |\n")
		b.WriteString("|---|---|---|\n")
		for _, artifact := range data.Artifacts {
			b.WriteString(fmt.Sprintf("| `%s` | %s | `%s` |\n", artifact.Path, escapeTable(artifact.Description), escapeTable(artifact.Command)))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Findings\n\n")
	if len(data.Findings) == 0 {
		b.WriteString("No findings were produced by the deterministic collector.\n\n")
	} else {
		b.WriteString("| Finding | Severity | Evidence | Testable | Proof Status |\n")
		b.WriteString("|---|---|---|---|---|\n")
		for _, finding := range data.Findings {
			b.WriteString(fmt.Sprintf("| %s | %s | %s | %t | `%s` |\n", escapeTable(finding.Title), finding.Severity, escapeTable(finding.Evidence), finding.Testable, finding.ProofStatus))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Summary\n\n")
	b.WriteString(data.Summary)
	b.WriteString("\n\n")

	b.WriteString("## Steps To Resolve The Task\n\n")
	for i, step := range data.ResolutionSteps {
		b.WriteString(fmt.Sprintf("%d. %s\n", i+1, step))
	}
	b.WriteString("\n")

	b.WriteString("## AI Analysis\n\n")
	if data.LLMUsed && strings.TrimSpace(data.LLMAnalysis) != "" {
		b.WriteString(data.LLMAnalysis)
		b.WriteString("\n")
	} else if data.LLMSkippedReason != "" {
		b.WriteString("Skipped: ")
		b.WriteString(data.LLMSkippedReason)
		b.WriteString(".\n")
	} else {
		b.WriteString("Skipped.\n")
	}

	return b.String()
}

func DefaultFindings(info target.Info, task tasks.Task) []Finding {
	switch task.Meta.ID {
	case "security":
		return securityFindings(info)
	case "build-run":
		return buildFindings(info)
	case "automated-tests":
		return testFindings(info)
	case "fuzz-tests":
		return fuzzFindings(info)
	case "summarise-project":
		return summaryFindings(info)
	default:
		return nil
	}
}

func DefaultSummary(info target.Info, task tasks.Task) string {
	switch task.Meta.ID {
	case "security":
		return "Scry generated passive security-oriented checks and a scoped investigation report. Confirmed issues require running the generated tests and reviewing any AI analysis."
	case "build-run":
		return "Scry detected likely build, test, and run commands and generated a safe invocation script. Run commands are gated behind SCRY_ALLOW_RUN=1 to avoid accidentally starting long-lived services."
	case "automated-tests":
		return "Scry detected existing test commands where possible and generated a wrapper script for repeatable invocation."
	case "fuzz-tests":
		return "Scry generated fuzz-test discovery or language-specific fuzz invocation scaffolding where the target supports it."
	case "summarise-project":
		return "Scry collected target structure, language signals, and command hints to produce a project summary report."
	default:
		return "Scry collected target context and generated task-scoped report artifacts."
	}
}

func DefaultResolutionSteps(info target.Info, task tasks.Task) []string {
	steps := []string{
		"Review `report.md` and `report.json` for the generated investigation output.",
		"Run `./run-tests.sh` from the run directory to execute generated proof checks.",
		"Treat generated tests as starting points and commit only the checks that match the project conventions.",
	}
	if task.Meta.ID == "security" {
		steps = append(steps, "Prioritise confirmed high-severity findings before plausible or unverified findings.")
	}
	if task.Meta.ID == "build-run" {
		steps = append(steps, "If the safe build script succeeds, run with `SCRY_ALLOW_RUN=1 ./run-tests.sh` only when you are ready for the app to start.")
	}
	return steps
}

func investigation(info target.Info) string {
	var b strings.Builder
	switch info.Kind {
	case target.KindWebsite:
		w := info.Website
		b.WriteString(fmt.Sprintf("Website `%s` responded with `%s` and content type `%s`.\n\n", w.URL, w.Status, w.ContentType))
		if w.Title != "" {
			b.WriteString(fmt.Sprintf("Page title: %s.\n\n", w.Title))
		}
		keys := make([]string, 0, len(w.Headers))
		for key := range w.Headers {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		b.WriteString("Observed response headers:\n\n")
		for _, key := range keys {
			b.WriteString(fmt.Sprintf("- `%s`: `%s`\n", key, w.Headers[key]))
		}
	case target.KindFile:
		f := info.File
		b.WriteString(fmt.Sprintf("File `%s` has extension `%s`, %d bytes, and approximately %d lines.\n", f.Path, f.Ext, f.SizeBytes, f.Lines))
	case target.KindProject:
		p := info.Project
		b.WriteString(fmt.Sprintf("Project root `%s` contains %d scanned files and %d scanned directories.\n\n", p.Root, p.TotalFiles, p.TotalDirs))
		if len(p.Markers) > 0 {
			b.WriteString("Detected project markers: ")
			b.WriteString(strings.Join(wrapBackticks(p.Markers), ", "))
			b.WriteString(".\n\n")
		}
		if len(p.Languages) > 0 {
			b.WriteString("Language/file signals:\n\n")
			pairs := sortedMapPairs(p.Languages)
			for _, pair := range pairs {
				b.WriteString(fmt.Sprintf("- %s: %d files\n", pair.Key, pair.Value))
			}
		}
		if len(p.BuildCommands)+len(p.TestCommands)+len(p.RunCommands) > 0 {
			b.WriteString("\nDetected commands:\n\n")
			for _, cmd := range append(append([]target.Command{}, p.BuildCommands...), append(p.TestCommands, p.RunCommands...)...) {
				b.WriteString(fmt.Sprintf("- `%s` - %s\n", cmd.Command, cmd.Reason))
			}
		}
	}
	return b.String()
}

func securityFindings(info target.Info) []Finding {
	if info.Kind == target.KindWebsite && info.Website != nil {
		findings := []Finding{}
		required := map[string]string{
			"Content-Security-Policy":   "helps constrain script and asset execution",
			"X-Content-Type-Options":    "prevents MIME sniffing",
			"Referrer-Policy":           "reduces accidental referrer leakage",
			"Strict-Transport-Security": "enforces HTTPS on repeat visits",
		}
		for header, reason := range required {
			if headerValue(info.Website.Headers, header) == "" {
				findings = append(findings, Finding{Title: "Missing " + header, Severity: "medium", Evidence: reason, Testable: true, ProofStatus: "confirmed_by_generated_test_after_execution"})
			}
		}
		return findings
	}
	return []Finding{{Title: "Static security scan needed", Severity: "info", Evidence: "Project/file targets need pattern checks for secrets, dangerous eval, shell execution, and unsafe SQL construction.", Testable: true, ProofStatus: "testable_with_generated_artifact"}}
}

func buildFindings(info target.Info) []Finding {
	if info.Project == nil {
		return []Finding{{Title: "Build command detection unavailable", Severity: "info", Evidence: "Target is not a project directory.", Testable: false, ProofStatus: "not_testable"}}
	}
	if len(info.Project.BuildCommands) == 0 {
		return []Finding{{Title: "No build command detected", Severity: "medium", Evidence: "No known build markers or scripts were detected.", Testable: false, ProofStatus: "plausible_unverified"}}
	}
	return []Finding{{Title: "Build command detected", Severity: "info", Evidence: info.Project.BuildCommands[0].Command, Testable: true, ProofStatus: "testable_with_generated_artifact"}}
}

func testFindings(info target.Info) []Finding {
	if info.Project == nil || len(info.Project.TestCommands) == 0 {
		return []Finding{{Title: "No existing test command detected", Severity: "medium", Evidence: "Scry did not find common test markers.", Testable: false, ProofStatus: "plausible_unverified"}}
	}
	return []Finding{{Title: "Existing test command detected", Severity: "info", Evidence: info.Project.TestCommands[0].Command, Testable: true, ProofStatus: "testable_with_generated_artifact"}}
}

func fuzzFindings(info target.Info) []Finding {
	if info.Project != nil {
		for _, marker := range info.Project.Markers {
			if marker == "go.mod" {
				return []Finding{{Title: "Go fuzz runner generated", Severity: "info", Evidence: "Go supports built-in fuzzing via `go test -fuzz`.", Testable: true, ProofStatus: "testable_with_generated_artifact"}}
			}
		}
	}
	return []Finding{{Title: "Fuzz harness requires manual target selection", Severity: "info", Evidence: "Scry could not infer a safe fuzz entrypoint automatically.", Testable: false, ProofStatus: "not_testable"}}
}

func summaryFindings(info target.Info) []Finding {
	return []Finding{{Title: "Target summary generated", Severity: "info", Evidence: fmt.Sprintf("Target kind: %s", info.Kind), Testable: false, ProofStatus: "not_testable"}}
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func escapeTable(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

func wrapBackticks(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, "`"+value+"`")
	}
	return out
}

type pair struct {
	Key   string
	Value int
}

func sortedMapPairs(values map[string]int) []pair {
	pairs := make([]pair, 0, len(values))
	for key, value := range values {
		pairs = append(pairs, pair{Key: key, Value: value})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Value == pairs[j].Value {
			return pairs[i].Key < pairs[j].Key
		}
		return pairs[i].Value > pairs[j].Value
	})
	return pairs
}
