+++
id = "build-run"
name = "Build And Run Project"
description = "Detect build, test, and run commands, then generate a safe invocation wrapper."
target_types = ["project"]
risk = "safe-with-run-gate"
outputs = ["report.md", "report.json", "tests", "run-tests.sh"]
+++

# Objective

Investigate how the project is built, tested, and run, then generate a safe script the user can invoke.

# Required Report Sections

- Build, test, and run command discovery
- Evidence for each command
- Which commands prove or disprove that the project builds/runs
- Runnable generated wrapper
- Summary of findings
- Steps to resolve build or run failures

# Rules

- Do not run long-lived application commands by default.
- Gate run commands behind an explicit environment variable or timeout.
- Prefer commands found in project files over generic guesses.
- Separate build verification from runtime verification.
