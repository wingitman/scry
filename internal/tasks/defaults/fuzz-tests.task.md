+++
id = "fuzz-tests"
name = "Develop Fuzzy Tests"
description = "Identify fuzzable boundaries and generate safe fuzz-test runners or scaffolds."
target_types = ["project", "file"]
risk = "bounded"
outputs = ["report.md", "report.json", "tests", "run-tests.sh"]
+++

# Objective

Investigate the target for input boundaries that are good candidates for fuzz testing.

# Required Report Sections

- Candidate parsers, decoders, validators, protocol handlers, and user-input boundaries
- Properties that can be proved or disproved by fuzz tests
- Runnable fuzz command or scaffold
- Summary of findings
- Steps to make fuzzing part of regular development

# Rules

- Keep fuzz runs bounded and configurable.
- Avoid network fuzzing unless a local test server is explicitly part of the target.
- Prefer language-native fuzzing tools where available.
- Do not claim a function is fuzzed unless a runnable fuzz target exists.
