package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wingitman/scry/internal/config"
	"github.com/wingitman/scry/internal/report"
)

type Run struct {
	ID           string
	LocationName string
	LocationPath string
	RunDir       string
	ReportPath   string
	JSONPath     string
	TestsPath    string
	PromptsDir   string
	Data         report.Data
	Warnings     []string
}

type Result struct {
	Runs     []Run
	Warnings []string
	Scanned  time.Time
}

func Scan(ctx context.Context, cfg config.Config) Result {
	out := Result{Scanned: time.Now()}
	for _, loc := range cfg.Locations {
		if loc.Path == "" {
			continue
		}
		runs, warnings := scanLocation(ctx, loc)
		out.Runs = append(out.Runs, runs...)
		out.Warnings = append(out.Warnings, warnings...)
	}
	out.Runs = dedupe(out.Runs)
	sort.SliceStable(out.Runs, func(i, j int) bool {
		return out.Runs[i].Data.GeneratedAt.After(out.Runs[j].Data.GeneratedAt)
	})
	return out
}

func Filter(all []Run, raw string) []Run {
	q := parse(raw)
	if strings.TrimSpace(raw) == "" {
		return append([]Run(nil), all...)
	}
	out := make([]Run, 0, len(all))
	for _, run := range all {
		if match(run, q) {
			out = append(out, run)
		}
	}
	return out
}

func Summary(raw string) string {
	q := parse(raw)
	parts := []string{}
	for _, free := range q.Free {
		parts = append(parts, "text:"+free)
	}
	for key, values := range q.Fields {
		parts = append(parts, key+":"+strings.Join(values, "|"))
	}
	if !q.From.IsZero() {
		parts = append(parts, "from:"+q.From.Format("2006-01-02"))
	}
	if !q.To.IsZero() {
		parts = append(parts, "to:"+q.To.Format("2006-01-02"))
	}
	return strings.Join(parts, "  ")
}

func (r Run) ProjectName() string {
	if r.Data.Target.Root != "" {
		return filepath.Base(r.Data.Target.Root)
	}
	if r.Data.Target.DisplayName != "" {
		return r.Data.Target.DisplayName
	}
	if r.RunDir != "" {
		return filepath.Base(filepath.Dir(filepath.Dir(r.RunDir)))
	}
	return "unknown"
}

func (r Run) Title() string {
	return fmt.Sprintf("%s on %s", r.Data.Task.ID, r.ProjectName())
}

func (r Run) AllText() string {
	var b strings.Builder
	fields := []string{
		r.ID,
		r.LocationName,
		r.LocationPath,
		r.RunDir,
		r.Data.Task.ID,
		r.Data.Task.Name,
		r.Data.Task.Description,
		r.Data.Target.Input,
		r.Data.Target.Kind,
		r.Data.Target.DisplayName,
		r.Data.Target.Root,
		r.Data.Summary,
		r.Data.LLMAnalysis,
		r.Data.LLMSkippedReason,
	}
	for _, field := range fields {
		b.WriteString(field)
		b.WriteString(" ")
	}
	for _, finding := range r.Data.Findings {
		b.WriteString(finding.Title)
		b.WriteString(" ")
		b.WriteString(finding.Severity)
		b.WriteString(" ")
		b.WriteString(finding.Evidence)
		b.WriteString(" ")
		b.WriteString(finding.ProofStatus)
		b.WriteString(" ")
	}
	for _, artifact := range r.Data.Artifacts {
		b.WriteString(artifact.Path)
		b.WriteString(" ")
		b.WriteString(artifact.Description)
		b.WriteString(" ")
		b.WriteString(artifact.Command)
		b.WriteString(" ")
	}
	return b.String()
}

func scanLocation(ctx context.Context, loc config.Location) ([]Run, []string) {
	warnings := []string{}
	locationPath := config.CleanUserPath(loc.Path)
	if _, err := os.Stat(locationPath); err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", locationPath, err)}
	}

	runs := []Run{}
	err := filepath.WalkDir(locationPath, func(path string, entry os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		if entry.IsDir() {
			if path != locationPath && shouldSkipDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() != "report.json" || !isScryReport(path) {
			return nil
		}
		run, err := loadRun(path, loc.Name, locationPath)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		runs = append(runs, run)
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		warnings = append(warnings, err.Error())
	}
	return runs, warnings
}

func loadRun(path, locationName, locationPath string) (Run, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Run{}, err
	}
	var parsed report.Data
	if err := json.Unmarshal(data, &parsed); err != nil {
		return Run{}, err
	}
	runDir := filepath.Dir(path)
	if parsed.RunDir != "" {
		runDir = parsed.RunDir
	}
	return Run{
		ID:           filepath.Base(runDir),
		LocationName: locationName,
		LocationPath: locationPath,
		RunDir:       runDir,
		ReportPath:   filepath.Join(runDir, "report.md"),
		JSONPath:     path,
		TestsPath:    filepath.Join(runDir, "run-tests.sh"),
		PromptsDir:   filepath.Join(runDir, "prompts"),
		Data:         parsed,
	}, nil
}

func isScryReport(path string) bool {
	runDir := filepath.Dir(path)
	runsDir := filepath.Dir(runDir)
	scryDir := filepath.Dir(runsDir)
	return filepath.Base(runsDir) == "runs" && filepath.Base(scryDir) == ".scry"
}

func shouldSkipDir(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build", "target", "bin", "obj", ".next", ".nuxt", "coverage", ".venv", "venv", "__pycache__":
		return true
	default:
		return false
	}
}

func dedupe(input []Run) []Run {
	seen := map[string]bool{}
	out := input[:0]
	for _, run := range input {
		key := run.JSONPath
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, run)
	}
	return out
}

type query struct {
	Free   []string
	Fields map[string][]string
	From   time.Time
	To     time.Time
}

func parse(raw string) query {
	q := query{Fields: map[string][]string{}}
	for _, token := range strings.Fields(raw) {
		key, value, ok := strings.Cut(token, ":")
		if !ok || value == "" {
			q.Free = append(q.Free, strings.Trim(token, `"'`))
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch key {
		case "from":
			q.From = parseDate(value, false)
		case "to":
			q.To = parseDate(value, true)
		default:
			q.Fields[key] = append(q.Fields[key], value)
		}
	}
	return q
}

func match(run Run, q query) bool {
	if !q.From.IsZero() && run.Data.GeneratedAt.Before(q.From) {
		return false
	}
	if !q.To.IsZero() && run.Data.GeneratedAt.After(q.To) {
		return false
	}
	for key, values := range q.Fields {
		if !matchAny(fieldValues(run, key), values) {
			return false
		}
	}
	all := strings.ToLower(run.AllText())
	for _, free := range q.Free {
		if !strings.Contains(all, strings.ToLower(free)) {
			return false
		}
	}
	return true
}

func fieldValues(run Run, key string) []string {
	switch key {
	case "task":
		return []string{run.Data.Task.ID, run.Data.Task.Name}
	case "project", "proj":
		return []string{run.ProjectName(), run.Data.Target.Root}
	case "target":
		return []string{run.Data.Target.Input, run.Data.Target.DisplayName, run.Data.Target.Root}
	case "kind", "type":
		return []string{run.Data.Target.Kind}
	case "ai":
		return []string{fmt.Sprintf("%t", run.Data.LLMUsed)}
	case "location", "loc":
		return []string{run.LocationName, run.LocationPath}
	case "severity":
		values := make([]string, 0, len(run.Data.Findings))
		for _, finding := range run.Data.Findings {
			values = append(values, finding.Severity)
		}
		return values
	case "finding", "findings":
		values := make([]string, 0, len(run.Data.Findings)*3)
		for _, finding := range run.Data.Findings {
			values = append(values, finding.Title, finding.Evidence, finding.ProofStatus)
		}
		return values
	case "id", "run":
		return []string{run.ID, run.RunDir}
	default:
		return []string{run.AllText()}
	}
}

func matchAny(haystack []string, needles []string) bool {
	for _, needle := range needles {
		needle = strings.ToLower(needle)
		for _, value := range haystack {
			if strings.Contains(strings.ToLower(value), needle) {
				return true
			}
		}
	}
	return false
}

func parseDate(value string, endOfDay bool) time.Time {
	for _, layout := range []string{"2006-01-02", "2006/01/02", time.RFC3339} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			if endOfDay && layout != time.RFC3339 {
				parsed = parsed.Add(24*time.Hour - time.Nanosecond)
			}
			return parsed
		}
	}
	return time.Time{}
}
