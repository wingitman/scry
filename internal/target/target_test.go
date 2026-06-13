package target

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpandPathHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	expanded, err := ExpandPath("~/Work/delbysoft")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "Work", "delbysoft")
	if expanded != want {
		t.Fatalf("expected %q, got %q", want, expanded)
	}
}

func TestExpandPathWindowsHomePrefix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	expanded, err := ExpandPath(`~\Work\delbysoft`)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "Work", "delbysoft")
	if expanded != want {
		t.Fatalf("expected %q, got %q", want, expanded)
	}
}

func TestExpandPathLeavesRelativeAndURLsAlone(t *testing.T) {
	for _, input := range []string{".", "../project", "https://example.com"} {
		expanded, err := ExpandPath(input)
		if err != nil {
			t.Fatal(err)
		}
		if expanded != input {
			t.Fatalf("expected %q to remain unchanged, got %q", input, expanded)
		}
	}
}

func TestResolveGoProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.test/project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Kind != KindProject || info.Project == nil {
		t.Fatalf("expected project info, got %#v", info)
	}
	if len(info.Project.BuildCommands) == 0 || info.Project.BuildCommands[0].Command != "go build ./..." {
		t.Fatalf("expected go build command, got %#v", info.Project.BuildCommands)
	}
}

func TestResolveGoCmdProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.test/project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdDir := filepath.Join(dir, "cmd", "demo")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Project.RunCommands) != 1 || info.Project.RunCommands[0].Command != "go run ./cmd/demo" {
		t.Fatalf("expected cmd run command, got %#v", info.Project.RunCommands)
	}
}
