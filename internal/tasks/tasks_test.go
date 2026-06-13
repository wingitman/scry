package tasks

import "testing"

func TestLoadAllIncludesDefaults(t *testing.T) {
	loaded, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"security", "automated-tests", "fuzz-tests", "summarise-project", "build-run"} {
		if _, ok := Find(loaded, id); !ok {
			t.Fatalf("default task %q not loaded", id)
		}
	}
}

func TestParseTask(t *testing.T) {
	raw := `+++
id = "example"
name = "Example"
description = "Test"
target_types = ["project"]
risk = "safe"
outputs = ["report.md"]
+++

# Objective
Test body.
`
	task, err := Parse(raw, "test")
	if err != nil {
		t.Fatal(err)
	}
	if task.Meta.ID != "example" || task.Body == "" {
		t.Fatalf("unexpected task: %#v", task)
	}
}
