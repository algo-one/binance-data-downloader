# Configuration selection and startup report

For every non-help invocation, apply this procedure before task work or dispatch.
All three skills accept one optional `--config FILE` before the command (before
reviewer options and, for sf-review, before scope text). Recognize an unambiguous
ordinary-language file selection equivalently. Refuse missing, blank or repeated
values; never guess between files. A leading `--backend ID` may also appear, in
either order; strip both before parsing the rest. Help remains static and reads no config.

Pin the project root and identify existing work first. For a new external-plan
build, carry any supplied handoff's configuration selection into the new work;
project-relative references resolve from the destination root. If needed files
were not transferred, stop and name them. Otherwise new work uses optional
project-root `sf.toml`, then built-in defaults. One complete file is used; no
merging or inheritance.

Resolve with `sf config --project ROOT --json`, adding `--work ID` for existing
work and `--config FILE` only when explicitly selected. Saved selection is reused
on resume and same-work plan-to-build handoff; a different file refuses. Pass the
same work and selection to every later workflow, preview and execution call. Do
not forward `--config` to `version` or `init`. Relative configuration, prompt and
records paths resolve from the project root. Pass `--backend` to every
`sf config --json`, `execution-preview` and `execution-prepare` call of this
invocation, even after answer-and-resume, never to later commands or handoffs.

After successful resolution, report the actual absolute `file` returned by the CLI:

- `Loaded configuration: /absolute/project/sf.toml`
- If `file` is absent: `Using built-in defaults; /absolute/project/sf.toml was not found.`

Report once per invocation, including status, resume and recovery, before task
work; for status, after the required next-command line. Never claim a successful
load after a configuration error; report the named file and failure and stop.
Prompt readability and execution settings are checked before dispatch; the
harness keeps permissions.
