package runs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wingitman/scry/internal/config"
	"github.com/wingitman/scry/internal/report"
	"github.com/wingitman/scry/internal/target"
	"github.com/wingitman/scry/internal/tasks"
)

func TestScanFindsScryReportsAcrossLocations(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "demo")
	runDir := filepath.Join(project, ".scry", "runs", "20260612-security")
	writeRun(t, runDir, "security", project)

	result := Scan(context.Background(), config.Config{Locations: []config.Location{{Name: "Root", Path: root}}})
	if len(result.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %#v", result.Warnings)
	}
	if len(result.Runs) != 1 {
		t.Fatalf("expected one run, got %#v", result.Runs)
	}
	if result.Runs[0].ProjectName() != "demo" {
		t.Fatalf("expected project demo, got %q", result.Runs[0].ProjectName())
	}
	if result.Runs[0].LocationName != "Root" {
		t.Fatalf("expected location annotation, got %#v", result.Runs[0])
	}
}

func TestFilterMatchesTaskAndProject(t *testing.T) {
	runs := []Run{
		{Data: report.Data{Task: tasks.Metadata{ID: "security", Name: "Security"}, Target: target.Info{DisplayName: "api", Root: "/tmp/api"}}},
		{Data: report.Data{Task: tasks.Metadata{ID: "build-run", Name: "Build"}, Target: target.Info{DisplayName: "web", Root: "/tmp/web"}}},
	}

	filtered := Filter(runs, "task:security project:api")
	if len(filtered) != 1 || filtered[0].Data.Task.ID != "security" {
		t.Fatalf("unexpected filtered result: %#v", filtered)
	}
}

func writeRun(t *testing.T, runDir, taskID, project string) {
	t.Helper()
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := report.Data{
		GeneratedAt: time.Date(2026, 6, 12, 12, 0, 0, 0, time.UTC),
		RunDir:      runDir,
		Task:        tasks.Metadata{ID: taskID, Name: "Security"},
		Target:      target.Info{Kind: target.KindProject, DisplayName: filepath.Base(project), Root: project, Project: &target.ProjectInfo{Root: project}},
		Summary:     "summary",
	}
	if _, _, err := report.Write(runDir, data); err != nil {
		t.Fatal(err)
	}
}
