# Staged change: add single and batch export

Fictional paths, source versions and commands illustrate plan detail; they are
not verified for the current project or evidence of authorization. Adapt the
substance; this is not a required template.

```markdown
# Export saved reports

Source: docs/features/report-export.md at commit <brief revision>.
Outcome: export one report, then an ordered batch of reports, as JSON files.
Scope: local CLI only; no remote delivery or new report format.

Existing code: app/reports.py:load_report loads one report by ID;
app/cli.py owns command dispatch. There is no file export command.
Decisions from the brief: refuse existing destinations; batch stops at the first
failure and retains earlier successful files. Do not infer batch rollback.

Stage 1 — Single-report export (detailed)
Add app/export.py using the existing loader and JSON representation, and wire
the single-report CLI command. Refuse an existing destination and report a missing
report through the CLI's existing failure convention. Document these outcomes.
Validate expected output, missing report and preservation of an existing file in
tests/test_export.py; exercise CLI wiring in tests/test_cli.py. Run the documented
python -m unittest tests.test_export tests.test_cli command.
Deliverable: a usable single-report command with passing behavioral checks.
Reviewers: workflow

Stage 2 — Batch export (outline; cannot execute yet)
Depends on stage 1's shared writer and error behavior. Add ordered batch CLI input
and reuse single-report export. Prove that a failure on the second report retains
the first output and prevents the third; repeat with a destination collision.
Run the single-report regressions alongside batch checks to cover shared behavior.
Before detailing, ask the owner how report IDs map to destination filenames and
how colliding names within a batch should be handled. Do not choose a naming rule.

Feasibility uncertainty: confirm from the installed loader implementation and
its documentation whether reports can be loaded independently. Batch export needs
that property to reuse the single-report path. If unsupported, revisit that
approach before dependent implementation; any executable probe belongs to
authorized implementation. Stage 2 remains outline until this is resolved.
```

The stages each deliver usable behavior, preserve the full scope and name their
integration checks. Later detail waits for a consequential decision and evidence,
without prescribing every edit or claiming the outlined stage is ready.
