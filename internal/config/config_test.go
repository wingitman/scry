package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanUserPathExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got := CleanUserPath("~/Work")
	want := filepath.Join(home, "Work")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestBuildTOMLIncludesLocations(t *testing.T) {
	cfg := Default()
	cfg.Locations = []Location{{Name: "Work", Path: "/tmp/work"}}

	out := BuildTOML(cfg)
	for _, want := range []string{"[[locations]]", `name = "Work"`, `path = "/tmp/work"`, "[llm]", "[apps]", "editor =", "[keybinds]", "open_config = \"o\""} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected config TOML to contain %q:\n%s", want, out)
		}
	}
}

func TestConfigPathUsesDelbysoftRoot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))

	path, err := ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "config", "delbysoft", "scry.toml")
	if path != want {
		t.Fatalf("expected %q, got %q", want, path)
	}

	tasksDir, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	wantTasksDir := filepath.Join(dir, "config", "delbysoft", "scry")
	if tasksDir != wantTasksDir {
		t.Fatalf("expected %q, got %q", wantTasksDir, tasksDir)
	}
}

func TestAddLocationsDedupes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	if err := os.MkdirAll(filepath.Join(dir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := Default()
	var err error
	cfg, err = AddLocations(cfg, []string{filepath.Join(dir, "work"), filepath.Join(dir, "work")})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Locations) != 1 {
		t.Fatalf("expected one location, got %#v", cfg.Locations)
	}
}
