+++
id = "summarise-project"
name = "Summarise Project"
description = "Collect target structure, language signals, commands, and a concise project summary."
target_types = ["project", "file", "website"]
risk = "safe"
outputs = ["report.md", "report.json", "tests", "run-tests.sh"]
+++

# Objective

Summarise the target so a developer can quickly understand what it is, how it is structured, and what commands are likely relevant.

# Required Report Sections

- Investigation of the target structure or website response
- Important files, markers, frameworks, languages, or headers
- What can and cannot be proved programmatically
- Runnable report-completeness check
- Summary of findings
- Steps to continue exploring the target

# Rules

- Prefer observed facts over assumptions.
- Keep speculative statements clearly labelled.
- Do not execute project commands during summarisation.
