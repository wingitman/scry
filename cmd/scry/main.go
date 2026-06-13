package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wingitman/scry/internal/runner"
	"github.com/wingitman/scry/internal/tasks"
	"github.com/wingitman/scry/internal/tui"
)

const version = "0.1.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "scry: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return tui.Run()
	}

	switch args[0] {
	case "run":
		return runCommand(args[1:])
	case "tasks":
		return tasksCommand(args[1:])
	case "help", "--help", "-h":
		printHelp()
		return nil
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runCommand(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	target := fs.String("target", ".", "project directory, file, or http(s) website target")
	taskID := fs.String("task", "", "task harness id to run")
	outDir := fs.String("out", "", "output directory for generated report artifacts")
	noAI := fs.Bool("no-ai", false, "skip OpenAI-compatible LLM analysis even if configured")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*taskID) == "" {
		return errors.New("--task is required; run `scry tasks list` to see options")
	}

	result, err := runner.Run(context.Background(), runner.Options{
		Target: *target,
		TaskID: *taskID,
		OutDir: *outDir,
		NoAI:   *noAI,
	})
	if err != nil {
		return err
	}

	fmt.Printf("Report: %s\n", result.ReportPath)
	fmt.Printf("JSON:   %s\n", result.JSONPath)
	fmt.Printf("Tests:  %s\n", result.RunTestsPath)
	if result.LLMUsed {
		fmt.Println("AI:     used configured LLM")
	} else if result.LLMSkippedReason != "" {
		fmt.Printf("AI:     skipped (%s)\n", result.LLMSkippedReason)
	}
	return nil
}

func tasksCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("tasks requires a subcommand: list, edit, path")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		loaded, err := tasks.LoadAll(cwd)
		if err != nil {
			return err
		}
		for _, task := range loaded {
			fmt.Printf("%-20s %-34s %s\n", task.Meta.ID, task.Meta.Name, task.Source)
		}
		return nil
	case "edit":
		if len(args) < 2 {
			return errors.New("usage: scry tasks edit <task-id>")
		}
		path, err := tasks.EnsureUserEditable(args[1], cwd)
		if err != nil {
			return err
		}
		if err := tasks.OpenEditor(path); err != nil {
			return err
		}
		return nil
	case "path":
		path, err := tasks.UserTasksDir()
		if err != nil {
			return err
		}
		fmt.Println(filepath.Clean(path))
		return nil
	default:
		return fmt.Errorf("unknown tasks subcommand %q", args[0])
	}
}

func printHelp() {
	fmt.Print(`scry - task-scoped AI investigation reports for projects, files, and websites

Usage:
  scry                                  Launch the TUI
  scry run --target . --task security   Run a task directly
  scry tasks list                       List available task harnesses
  scry tasks edit <task-id>             Copy/open a harness for editing
  scry tasks path                       Print the user task directory

LLM configuration is optional. If SCRY_MODEL is set, scry calls an
OpenAI-compatible /v1/chat/completions endpoint.

Environment:
  SCRY_MODEL       Chat model name, for example qwen2.5-coder:7b
  SCRY_BASE_URL    Base URL, default http://localhost:11434/v1
  SCRY_API_KEY     Optional API key
`)
}
