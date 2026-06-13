+++
id = "automated-tests"
name = "Develop Automated Tests"
description = "Find testable behaviour and generate repeatable test commands or scaffolds."
target_types = ["project", "file"]
risk = "safe"
outputs = ["report.md", "report.json", "tests", "run-tests.sh"]
+++

# Objective

Investigate the target for behaviours that should be covered by automated tests.

# Required Report Sections

- Current test framework and command discovery
- Behaviour that can be proved or disproved with tests
- Missing automated test coverage
- Runnable generated tests or wrappers
- Summary of findings
- Steps to add the tests to the project permanently

# Rules

- Prefer the project's existing test framework and command conventions.
- Do not invent APIs that are not present in the target.
- If only wrappers can be generated safely, explain what project-specific tests still need to be written.
- Generated tests must be invocable by the end user.
