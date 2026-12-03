# CLI, compatibility 1

Build with Go 1.27: `go build -o /tmp/sf ./cmd/sf`. Git and an existing committed
checkout are required for workflow operations, but not for `sf init`. The CLI never runs tests, commits code, chooses a next workflow operation or merges.
The explicit execution-start command may launch an Orca worker; native launches
are performed by the coordinator through its harness. Single scopes,
plan review, ordered stages and whole-feature review share one record format
(schema 1, additive fields). The executable embeds all three skills; see development installation (`docs/installation.md` in the source repository). No release has been published.

Commands fall into three groups. **Setup** (`init`) prints text only and takes no
`--json`. **Inspection** (`version`, `config`, `execution-preview`, `plan-guidance`, `plan-reviewers`, `build-reviewers`, `build-writers`, `writer-result-check`, `reviewer-result-check`, `status`, `findings`, `reviewer-stats`, `handoff`) and help print text
by default and the JSON envelope with `--json`, or when the environment sets
`SF_OUTPUT=json`. **Workflow** commands (every other command, including `gate`) always
print the JSON envelope; `--json` is accepted and changes nothing. Skills always pass
`--json` to inspection commands. `SF_OUTPUT` with any other non-empty value refuses
with exit 2; `sf init` ignores it. No command changes harness settings to set it.

`sf help` lists the commands by group: setup and inspection commands with a one-line
summary, workflow commands by name (`sf help --all` adds their summaries). `sf help
<command>` (also `sf <command> help|--help|-h`) prints one command's summary, usage,
output mode and where this reference specifies it: a heading and, for a numbered
concrete operation, its item. When a command reads input fields, help includes a
minimal JSON example, labeled examples of other common inputs (such as answering a
recorded decision or an owner-agreed team change) and the accepted top-level fields.
In JSON, each `summaries` entry carries `name`, `summary` and `group` (`setup`,
`inspect` or `workflow`); command help carries `group`, `section`, `item` (numbered
operations only) and, for input commands, `example`, `fields` and `variants` (each
with `use` and `input`). `sf version` and `sf help` do not initialize a workflow. `sf version` reports
`version`, `cli_compat` (the `--compat` level mutations require), `record_schema` and
`skills_fingerprint` (a SHA-256 over the assembled files with each file keyed by
harness, area and path).

The JSON envelope is one object: `{"schema":1,"ok":true,"data":...}` or
`{"schema":1,"ok":false,"category":"missing","error":"..."}`; diagnostics go to stderr.
Text output summarizes the same data on stdout (`handoff` and `findings` print their Markdown alone); a
text-mode refusal prints `sf: <error>` on stderr and nothing on stdout. Exit codes are the
same in both modes: 0 success, 2 invalid, 3 missing evidence, 4 stale, 5 busy,
6 incompatible format or version, 7 corruption/I/O, 8 file conflict. Unknown formats are never converted.

Every workflow operation takes `--project ABSOLUTE_ROOT --work SAFE_ID`. The
records location comes from project-root `sf.toml`, falling back to the project's
`.sf` when no location is configured. Projects are canonicalized,
including aliases; records roots reject symlink components, traversal IDs and
roots that contain the project or any tracked file. On macOS use canonical
`/private/var/...` temporary paths when selecting an external records root. Only
untracked files under the selected records root are excluded from source
comparisons. `sf init` creates `.sf/.gitignore` (`*`) for that default; a project
not using `sf init` adds `/.sf/` to its ignore file and commits it before capturing
snapshots. Workflow commands do not edit ignore rules or hide other source. External inputs are read-only evidence;
reading a plan does not authorize writing at its source location.

## Local CLI diagnostics

Diagnostics are optional local usage records for improving the CLI and its skill
instructions. They have no role in workflow authority, progression or recovery.
There is no upload, background process or new inspection command.

Enable them in the selected complete configuration file (`sf.toml` by default):

```toml
[diagnostics]
enabled = true
path = ".sf-diagnostics/events.jsonl"
```

`enabled` defaults to false and must be a boolean. `path` must be a string and
must be nonblank when enabled. Unknown keys are rejected. Relative destinations
resolve from the project root, including when using `--config`; task files do not
inherit diagnostics from project `sf.toml`. Existing work uses its saved
configuration selection. Add `/.sf-diagnostics/` to the project's Git ignore
rules before use, so logging does not make source snapshots dirty. Prefer a
location outside the project when collecting across projects. Keep diagnostics
outside workflow records and use a dedicated log file.

`SF_DIAGNOSTICS` overrides the configured destination for this process:

```sh
export SF_DIAGNOSTICS="$HOME/.local/state/sf/diagnostics.jsonl"
# Or override a project's enabled setting locally:
export SF_DIAGNOSTICS=off
```

An unset or empty variable uses configuration. A nonempty absolute path enables
logging; `off` disables it. Any other nonempty value also disables logging,
without a warning or fallback. There is no default destination. Missing parent
directories are created with private permissions; new log files use mode 0600.
Existing log files are restricted to 0600 before appending. Symlink destinations
or parents are rejected. Choose a local destination writable by the process;
a sandbox can prevent recording. Environment propagation and writable mounts
must be arranged by the caller; no harness-specific propagation is assumed.

Every completed invocation records one schema-1 JSON line, including successes.
Fields include `invocation_id`, `ts` (start time in UTC), `duration_ms`, CLI
`version`, `skills_fingerprint`, known `command` (or `unknown`), parsed known
flag names, `exit`, and available `project_id` and `work`. Project identity is a
truncated SHA-256 of the canonical path, not an absolute path or an anonymity
guarantee. Work IDs are retained verbatim after ID validation. Unknown flag names,
flag values, raw arguments, stdin, input files, source contents and interpolated
error messages are excluded.

Failures add `category`, `error_code` and, for categorized CLI errors, a
source-authored `error_template` containing format placeholders rather than
interpolated values. Templates above 2 KiB are omitted. The code combines the
category with a hash of the template; it groups identical templates and changes
when their wording changes. Uncategorized errors use `io.unclassified` without
error text. Error producers must pass literal, source-authored templates to
`store.Fail`, with all runtime data in formatting arguments. Panics on the command
goroutine add `runtime.panic` and stack function names, file basenames and line
numbers, excluding panic values and runtime argument values. The panic is rethrown;
its recorded exit is 2, the ordinary Go unrecovered-panic status.

Configuration logging becomes available once project/selection flags are parsed
and configuration can be resolved. Early argument failures can be recorded when
the relevant flags were parsed before the failure. Help, version, unknown commands,
invalid output settings and failures that prevent configuration resolution need
the environment override. `init` reads diagnostics from an existing project-root
`sf.toml`, even outside Git; it does not require or create workflow records for
logging. A malformed diagnostics section, or an `sf.toml` that is not a regular
file, is ignored by init's best-effort recorder, while configuration-aware commands reject it as invalid configuration.

Append and rotation share a nonblocking cross-process lock. Before an append
would exceed 5 MiB, the current file replaces `<path>.1`; one previous file is
retained. `<path>.lock` is a persistent lock file, not a workflow guard. Watchers
must follow rotation. Events may be dropped on contention, permission errors,
invalid destinations or other logging failures. Command output and normal exit
status remain unchanged, with no additional stderr warning. Logs are best-effort
and are not an audit trail: abrupt termination, other-goroutine panics or machine
failure may leave no event. Append order is completion order, not invocation
start order; use IDs, timestamps and work identity when interpreting sequences.

Examples for inspecting the current file (optional `jq` dependency):

```sh
# Follow failures through rotation (where tail supports -F):
tail -F "$HOME/.local/state/sf/diagnostics.jsonl" |
  jq --unbuffered -c 'select(.exit != 0) | {ts, command, category, error_code, error_template}'

# Counts and failure rates per command:
jq -s 'group_by(.command) | map({command: .[0].command,
  calls: length, failures: (map(select(.exit != 0)) | length)}) |
  map(. + {failure_rate: (.failures / .calls)})' \
  "$HOME/.local/state/sf/diagnostics.jsonl"
```

Inspect `.1` too when the previous window is relevant. Counts describe retained
observations, not guaranteed complete usage. Expected refusals (`stale`, `busy`,
missing evidence, conflicts) can reveal friction; `invalid` does not prove agent
misuse and `io` does not prove a CLI bug. Review local logs before sharing them:
work IDs, templates and stack symbols still carry project context.

## Project skill installation

For an introduction to the installation manifest and how to maintain it, see
What is sf.lock? (`docs/installation.md` in the source repository).

`--execution` selects a registered backend for a new project configuration (default `native`); `sf help execution-preview` lists the registered choices. An existing `sf.toml` is preserved: an explicit matching selection is a no-op and a conflicting selection refuses before installation. An explicit selection also refuses when `sf.toml` exists but is not a regular file (or a symlink to one). Edit `execution.backend` explicitly to change it. Selection does not contact a runtime or alter a task-specific `--config`. `--remove` cannot be combined with `--execution`.

`sf init [--project DIR] [--harness claude-code|codex|all] [--skill plan|build|review|all] [--execution BACKEND] [--upgrade] [--remove] [--dry-run]` installs the embedded skills and a copy of the executable into a project. The project defaults to the current directory; Git is not required. Both harnesses and all three skills are selected by default. Human-readable output lists changes and warns about personal copies. Commit `sf.lock`, `sf.toml` and the selected harness directories; `.sf/.bin/.gitignore` ignores the executable copy.

`sf.lock` records the version, fingerprint, compatibility and record schema, selections, and each installed file's path, SHA-256 and mode. Unknown lock formats refuse with exit 6; malformed or unsafe locks refuse with exit 2. Unowned target files refuse with exit 8. A matching installation restores a missing or different project executable, but modified or missing owned skill files refuse with exit 8. A newer executable offers an upgrade; `--upgrade` accepts it without a prompt, while non-interactive use without that flag and a declined prompt exit 6 without changes. An explicitly accepted upgrade may replace modified or missing owned files. Same-version fingerprint changes and unordered versions are offered as upgrades with a warning. An older executable refuses with exit 6 even with `--upgrade`.

Selection changes are upgrades and can remove files from the previous selection. `--remove` removes unmodified owned files, the lock and project executable; modified files refuse with exit 8. Missing owned files are skipped. Removal cannot be combined with `--upgrade`, `--harness` or `--skill` (exit 2); no lock exits 3 and version or fingerprint drift exits 6. `--dry-run` prints the plan without writing. An apply error or interruption attempts rollback and exits 7, reporting whether rollback succeeded.

`sf init` also creates a commented `sf.toml` with default values and a commented
example of every other supported option when the path is absent, including on reruns and
upgrades. Existing configuration is preserved without parsing or changing it.
The configuration is user-owned, excluded from `sf.lock` and drift checks, and
kept by `sf init --remove`. Dry-run lists its creation without writing it; a
failed installation rolls back its creation along with the other changes.

`.sf/.gitignore` is handled the same way: created with `*` when absent so default
workflow records stay out of Git, never added to `sf.lock`, preserved when present
and kept on removal. The project's own ignore files are not edited. A team that
commits records edits this file (for example to `.bin/`) rather than deleting it,
since a missing file is recreated.

## Drift checks

When `sf.lock` exists, workflow mutations compare its version and fingerprint with the executable and verify the installed file hashes and modes. A mismatch refuses with exit 6, names both versions and any changed files, and suggests restoring files, `sf init --upgrade` when an upgrade is available, or installing the locked version. `sf init` handles its own upgrade rules; `version` and `help` remain available. `status`, `gate`, `handoff`, `findings` and `config` continue to run and include `skills: current|drift` when a lock exists, plus `skills_detail` only on `drift` (as text, `status` and `config` show a `Skills` line and `handoff` and `findings` report drift on stderr). Without a lock their output is unchanged.

`sf version --project DIR` reports `skills: current|drift|absent`, `lock_version`, `harnesses`, `installed_skills` and `differing_files` alongside the executable version. Plain `sf version` retains its original fields.

## Project configuration

All configuration-aware inspection and workflow commands accept `--config FILE`.
For example, `sf config --project . --config sf-configs/frontend.toml --json`.
Select exactly one complete file; no merging, inheritance, environment selection
or parent/global discovery. Relative file, prompt and records paths resolve from
the project root, even when the TOML file is in a subdirectory. Absolute file paths
are accepted. Explicit blank, repeated, missing, nonregular, unreadable or invalid
files refuse without fallback or record creation. `version` and `init` do not
accept this option; init still creates only optional project-root `sf.toml`.

For new work, omission selects optional `<project>/sf.toml`; if absent, built-in
defaults apply. The explicit absolute selection is saved in work and checkout
ownership. With `--work ID`, config inspection, guide and writer/reviewer previews and all
workflow operations reuse that selection before loading settings, even when the
default file is invalid. A different explicit file for existing work refuses.
The existing checkout binding locates bound work's saved records. Other saved work
is discovered in the binding's records root, default `.sf`, or the explicitly
selected records root, without scanning directories. Config changes cannot move
existing records. Keep the same records root across task configurations. No new registry
or automatic search of configuration files is introduced.

`sf config --project ROOT [--work ID] [--config FILE] [--backend ID]` returns the absolute loaded
`file`, omitted only for absent optional sf.toml, and `selection` for explicit
selection. Other inspection commands do not repeat the configuration: the
writer, reviewer, guidance and execution previews, `handoff` and `findings`
return only the fields their decisions need (see each command).
Skills accept `--config FILE` **before** their command (or standalone review scope)
and report `Loaded configuration: /absolute/path.toml` after successful validation,
before task work. They explicitly report built-in defaults and the absent absolute
sf.toml path when absent; errors never produce a successful-load message. This
applies to non-help invocations including status, recovery and resume. Help stays
static. TOML validation does not imply selected prompts have been read.

An optional `<project>/sf.toml` supplies CLI defaults:

```toml
version = 1
records = ".sf"

[plan]
review_rounds = 3

[plan.reviewers.security]
prompt = "sf-reviewers/plan/security.md"

[build]
review_rounds = 3
```

`version` is required and must be the integer 1; `records` is optional and must be
a nonblank string when present. Shared CLI settings sit at the top level; each skill's
settings sit in its own table: `plan` for planning, `build` for sf-build, and `review`
for standalone review. All tables are optional and may also be written as dotted keys
(`plan.review_rounds = 2`) or inline tables. `plan.review_rounds` and `build.review_rounds` set the completed-round budget, an
integer from 1 to 10, defaulting to 3. A scope copies it into its persistent
budget when it starts: plan review when review is first requested, the single
scope at `establish`, and each stage or `final` scope when it opens. Editing the
file never changes the budget of a started scope; only an owner `extension` or
`plan-extension` adds rounds there. The records location is selected solely by `records` in
the selected file, falling back to `.sf`. Relative paths resolve from the selected project
root, independently of the working directory. No parent/global configuration discovery
or environment-variable/tilde expansion is performed. Comments are allowed.
Malformed TOML, unknown keys and tables, and invalid types (including floats such
as `3.0` where an integer is required) refuse (exit 2), and unsupported/missing
versions refuse (exit 6). An unreadable file refuses (exit 7).

`sf config --project ROOT [--work ID] [--config FILE] [--backend ID]` requires neither work, compatibility,
input nor guard flags. It reads configuration without creating records or checkout
bindings. Its JSON `data` (`--json`) contains `project`, absolute `records`, `records_source`
(`config` or `default`), `file` when configuration was read, and the resolved
`plan.review_rounds`, `plan.reviewers`, `build.review_rounds`, `build.reviewers`
and `review.reviewers`, each workflow's `specialists` mode (`configured` when
omitted) and optional `max_auto_specialists`, each specialist's `required` and
`select_when` when set (see [Automatic specialist selection](#automatic-specialist-selection)),
optional per-scope `general` and build writer prompt settings, optional
`approvals` with the configured `prompt` path, and parsed `execution` settings. The execution object lists worker settings under
`workers`, keyed by configuration table path. See [Execution settings](#execution-settings).
Configuration inspection validates syntax and types, including optional
`plan.guidance` entries. It leaves prompt and guide files unread. Workflow
status includes the same object under `data.configuration` with `--full`. The configuration schema (`contracts/config-v1.schema.json` in the source repository)
documents the file format.

### Plan-writing guidance

`sf plan-guidance --project ROOT [--work ID] [--config FILE] [--guidance id,id] [--json]`
resolves repository Markdown under `[plan.guidance]`. Guide names follow the
work-ID syntax and are case-sensitive. `default` is reserved for automatic use.
The CLI reads the default first when configured, then the explicit names in
order. Without `--guidance`, it uses the saved names for `--work ID`, or only
the configured default for new work. Blank, malformed, unknown, duplicate and
reserved selections refuse. Configuration with no guidance gives an empty list.

JSON `data.selection` contains the ordered names excluding the default.
`data.guides` contains each `name`, absolute `path`, `source_dir` for relative
references, and exact `text`. Preview also resolves the [owner approval criteria](#owner-approval-criteria)
when configured. Guide paths must stay
inside the project and outside the records root, including after symlink
resolution. Each selected guide must be a readable regular file with nonblank
content. Preview needs no guard and creates no workflow records. Configuration,
status and review skip writing-guide resolution.

For an authored `plan_content` publication, pass `data.selection` as
`plan_guidance` to `establish`, `plan` or `detail`. An explicit array replaces
the named selection after successful publication, and `[]` selects only the
configured default. Omitting the field preserves saved names. Adoption
publishes the original Markdown at establishment and omits the field to skip
guide resolution. Review enablement omits both fields. Status JSON exposes
saved names at `data.work.plan.guidance` when present. The saved names guide
future authoring using the current Markdown files. Plan identity and the context
for review and checks are independent of this selection. Configured guide paths
and their symlink targets follow the usual source freshness rules during plan
review. Editing or removing an inspected file can make review evidence stale.
The usual freshness checks also apply when a guide serves as a binding input
or reviewer prompt.

### Owner approval criteria

The optional top-level `[approvals]` table takes a single key, `prompt`, with
a nonblank project-relative Markdown path. The file must be readable, regular
and nonblank, inside the project and outside the records root before and after
symlink resolution. Configuration inspection validates the table without reading
the file. Commands that freeze or preview the input refuse an unusable file and
name its path. Omit the table to disable the feature. There is no bundled file.

When enabled, inputs include the following fields.

| Input | Approvals and decisions |
| --- | --- |
| `sf plan-guidance --json` | `data.approvals` has the absolute `path`, `source_dir` for relative references, content `fingerprint` and exact `text`. |
| Build writer assignment | `approvals` has `origin`, project-relative `resource`, `source_dir`, `fingerprint` and frozen `content`, using the same shape as `instructions`. Before launch the CLI resolves the file again and refuses stale inputs. A replacement assignment uses the current file. |
| Plan and build rounds | `approvals` freezes the absolute configured `path`, absolute artifact `blob` path and `fingerprint` once at opening. Only the general reviewer receives this reference as `task.approvals`. The general build task also receives the work's answered `task.decisions` at opening, including the question, answer and record date. |
| Plan reassessment | `task.approvals` copies the judged round's reference. Both opening and carrying a reassessment require the current configuration to resolve to the same path and fingerprint, or to remain absent if the judged round had no approvals. Status uses the same eligibility rule. |
| Build dispute verifier | `approvals` and `decisions` copy the inputs of the round that reported the finding. |

Absent inputs are omitted. Standalone review receives neither approvals nor the
build decisions. Build verification rounds with approvals always include the
general reviewer, including when a specialist owns every open blocker.

Plan-review snapshots exclude the configured approvals path and all previously
frozen approvals paths, including their in-project symlink targets. A round's
`approvals.target` records the target its symlink led to when it froze, so a
removed or retargeted link keeps excluding the old file. Pending
reviewers and results use the text frozen at round opening. An edit to the file,
committed or not, leaves existing open rounds and recorded passes current; a commit
that also changes other files does not. The snapshot's `policy` fingerprint covers
the committed tree without the approvals files. The next round freezes
the current text. Turning approvals off or changing the configured path leaves
the old frozen path excluded. If enabling approvals or selecting a new path
removes previously inspected code from the snapshot, including a clean tracked file, plan advance and open-round
results refuse as stale. Take a new plan snapshot and run a full review.
Approval inputs are independent of the reviewer roster and plan binding sources.

Build snapshots treat the approvals file as ordinary source. Changes follow
build source-freshness rules, including during an open round.

### Build writers

Implementation and fixes use dedicated implementer and fixer roles. Their optional
selected-file configuration is:

```toml
[build.implementer]
prompt = "sf-prompts/build/implementer.md"
[build.fixer]
prompt = "sf-prompts/build/fixer.md"
```

Each table accepts the [execution settings](#execution-settings) and an optional
nonblank `prompt`. Omit `prompt` to use bundled task guidance while configuring
the worker's execution settings. A configured prompt replaces the task guidance
and retains the mandatory bundled writer protocol. These tables are valid only
under `build`.

`sf build-writers --project ROOT [--operation implement|fix] [--json]` is a read-only
preview requiring no work, guard or compatibility flags. With no operation it
resolves both writers; otherwise it reads only the selected role's prompt. Prompt
paths follow the reviewer path rules: project-relative, regular readable nonblank
files, inside the canonical project and outside records, including after symlinks.
An unusable configured prompt refuses with the role and path; no fallback occurs.

Text lists origins, resources and fingerprints. JSON `data` includes `project`,
`records`, `protocol` (origin/resource/fingerprint), `protocol_text`, and `writers`.
Each writer contains `id`, `kind`, `origin`, `prompt`, optional absolute `path`,
`source_dir`, `fingerprint`, and exact inline `instructions`. The coordinator
supplies the selected bytes and fingerprints unchanged in a fresh native
assignment. Relative prompt references resolve from `source_dir`; a `bundled:`
source directory is a resource identifier. The preview retains no execution state
and grants no authority. Resume resolves current guidance and inspects partial
work rather than replaying an old assignment.

Workers edit source and run affected automated checks; the coordinator observes
stop, inspects evidence, commits selected paths and publishes existing snapshot,
check and response records. Neither prompt replacement nor worker completion can
change scope, accept risk, clear findings or authorize merging. Reviewers retain
independent verification. See the [setup guide](configuring.md#implementation-and-fixer-prompts).

### Execution settings

The selected file sets the backend, shared defaults, and individual worker
preferences. A worker's prompt and execution settings can share its own table.

```toml
[execution]
backend = "native"             # default; "orca" also registered

[execution.defaults]
harness = "codex"              # preferred harness only

[execution.models.codex]
model = "gpt-6.1-sol"
effort = "medium"

[execution.models.claude-code]
model = "opus"
effort = "medium"

[execution.roles.fixer]        # general-reviewer | specialist-reviewer | implementer | fixer
harness = "claude-code"
claude-code = { effort = "high" }

[build.reviewers.security]
prompt = "sf-reviewers/build/security.md"
harness = "codex"
codex = { effort = "xhigh" }

[build.fixer]
claude-code = { model = "sonnet" }
```

Role tables and worker tables accept a preferred `harness` plus inline
entries such as `codex = { model = "gpt-6.1-sol", effort = "high" }`.
The worker tables are `[<scope>.general]`, `[<scope>.reviewers.<id>]`,
`[build.implementer]` and `[build.fixer]`; the scopes are `plan`, `build`
and `review`. General and writer prompts are optional, while specialists
require a prompt. Team selection follows the reviewer rules below.

A backend with `cross_harness = false` (native) always uses the coordinator's
harness, with source `coordinator`. A backend with `cross_harness = true`
(Orca) uses the highest preference set by `execution.defaults`, the role and
the worker, in that order, or uses the coordinator's harness if none is set.
For the effective harness, model and effort each come from the highest layer
that specifies that key: `execution.models.<harness>`, then the role, then the
worker. Values apply only to their own harness. Unset fields are omitted so the
harness applies its defaults. With no known effective harness in an offline
preview, the three fields stay unset and notes list the configured entries by
harness. The one selected file supplies every layer.

Unknown keys, invalid types and out-of-bounds values refuse with the offending
dotted path (exit 2). In particular, `execution.reviewers` and flat `model`
or `effort` in a role table are unknown keys. `sf config`,
`sf execution-preview` and `execution-prepare` also check backend and harness
registration. The registered harness IDs are `claude-code` and `codex`;
`sf help execution-preview` lists registered backends. The backend must
support preferred harnesses when it can launch across harnesses. Entries for
other registered harnesses can still supply values for another backend.

Each per-harness entry is validated against its own harness, including entries
for unselected workers. A model is an opaque string of 1–128 bytes of letters,
digits and `._:/@[]-`, starting with a letter or digit. Native Claude Code
accepts only `sonnet`, `opus`, `haiku` and `fable`. Effort is 1–32 bytes of
lowercase letters, digits, `_` and `-`, starting with a letter. Claude Code
accepts `low`, `medium`, `high`, `xhigh` and `max`. Codex also allows
model-defined values, including an explicit `none` distinct from unset.
When a backend declares `effort_requires_model` (Orca), a resolved worker with
effort and no model has a problem in preview and preparation. A required worker
with this problem stops its group before launch.

#### Per-command backend

`sf config`, `sf execution-preview` and `execution-prepare` accept one
`--backend ID`. It replaces `execution.backend` for that command with source
`--backend`; validation, resolution and preparation then use that backend, so
per-harness entries are checked against its syntax. An unregistered ID refuses
(exit 2) with the registered list, and a blank or repeated value refuses. Every
other command refuses the option. It is not a saved configuration selection:
work state and the checkout binding keep only the configuration file, and later
commands without the option resolve `execution.backend` from it; `sf config`,
`execution-preview` and `status --full` (in `data.configuration`) report it. The backend frozen in a group's profile (with source
`--backend`) and in each of its attempts is execution evidence; already-prepared
groups start, observe and recover under that frozen backend whatever a later
command selects.

Skills accept a leading `--backend ID` with `--config FILE`, in either order,
before the command or standalone review scope, on any explicit skill command,
including `continue` and `run` on saved work. They pass it to every `sf config`,
`execution-preview` and `execution-prepare` call of that invocation, including
after an explicit answer-and-resume. Groups of one invocation share one frozen
profile, so a later group of the same invocation that resolves another backend
refuses (`invocation ... already froze another execution profile`); a new
explicit command starts a new invocation and may use another backend. Separate
handoffs, later commands and help never inherit it.

The bundled skills launch every worker through the
[execution commands](#execution-commands) with these settings; `execution-preview`
reports what they resolve to.

`sf execution-preview --project ROOT [--work ID] [--config FILE] [--backend ID] [--skill
plan|build|review [--reviewers id,id | --reviewers auto[,id,...] | --reviewers
configured | --general-only]] [--check-runtime [--input -]] [--json]` is
read-only: it needs no work, guard or compatibility flags, reads
no prompt and creates no records. It lists the selected workers of every scope, or
of `--skill`: each scope's general reviewer, the specialists selected as in
[Reviewer selection](#reviewer-selection), and the build implementer and fixer.
In auto mode a scope lists its required and named specialists and every
candidate, since the coordinator may choose any of them.
Reviewer flags need `--skill`; `--skill` and `--check-runtime` on another command
refuse. JSON `data` holds `project`, `records`, `config_file` (the loaded
configuration file; absent with built-in defaults), `backend`
(`value`, `source`, `descriptor` with `id`, `mode`, `harnesses`, `cross_harness`,
`effort_requires_model`, `uncertain_start`, `contract_version`, and `registered`), `current_harness`, `environment`,
`workers`, `profile_hash` and `runtime`. Each worker has `role`, `scope`, optional
`reviewer`, `backend`, `harness`, `model`, `effort` (each `{value, source}`),
`file`, and optional `notes` and `problems`. `source` is a table path, `default`,
`--backend` (backend only), `coordinator`, `detected`, `coordinator-reported` or `unset` (value omitted). `profile_hash`
covers the backend, every listed worker's resolved values and the adapter
contract versions. Sources, comments and unrelated tables do not affect the hash.

`environment` reports environment hints, never values: `harness` with `status`
`detected`, `ambiguous` or `none`, the `harness`, ambiguous `candidates` and the
marker `variables` present (`CLAUDE_CODE_CHILD_SESSION` or `CLAUDECODE` for
Claude Code, `CODEX_THREAD_ID` for Codex; `CODEX_HOME` and API keys are not
evidence), and `overrides` (`CLAUDE_CODE_SUBAGENT_MODEL` as `alias` with its value,
`model-id` or `empty`; `CLAUDE_CODE_SUBAGENT_MODEL_FORCE` as `enabled` or `other`;
`CLAUDE_CODE_EFFORT_LEVEL` as `effort` with its value or `other`). Hints are not an
authenticated identity: nested processes can inherit them, and markers of both
harnesses are `ambiguous`, never a precedence choice. The coordinator harness
comes from a capability report or an unambiguous hint. Worker `problems` show
conditions that would prevent preparation. These include an effort without a
model on a backend that requires one and known environment overrides that defeat
an explicit native setting (`CLAUDE_CODE_SUBAGENT_MODEL_FORCE=1` with a model
other than the `CLAUDE_CODE_SUBAGENT_MODEL` alias it forces, `CLAUDE_CODE_EFFORT_LEVEL`
with a different effort).

#### Native capability report

Offline (the default) the preview makes no runtime connection. `--check-runtime`
adds the selected backend's bounded read-only check and never launches a worker,
starts an application or makes a model request. Native execution has no runtime of
its own; its check reads the coordinator-reported capability from
`{"execution":{"capability":{...}}}` on `--input -` (stdin only). The capability
object is limited to 16 KiB ([input schema](input-v1.schema.json)
`$defs/capability`), and the complete input, including the envelope and
whitespace, is limited to 17 KiB. Additional envelope fields, trailing JSON and
oversized input are refused. The capability object has this shape:

```json
{"harness":"claude-code","version":"2.1.315","session":"<coordinator session id>",
 "fresh_context":true,"fixed_roles":true,
 "tools":{
  "start":{"name":"Agent","variant":"claude-code-agent-1","params":["description","prompt","subagent_type","model","effort","run_in_background"]},
  "wait":{"mode":"foreground"},
  "stop":{"name":"TaskStop","deferred":true,"loaded":true},
  "reply":{"name":"SendMessage","deferred":true,"loaded":true}}}
```

`harness`, `fresh_context`, `tools.start` (with `name`, `variant` and `params`, `[]`
when no parameters are reported) and `tools.wait` are required; `wait.mode`
is `tool` (with `name`), `notification` or `foreground`; optional `stop`, `reply`
and `release` need `name` and `loaded`, and `loaded:false` makes that action
unsupported. `fixed_roles` reports whether the fixed `sf-*`/`sf_*` role agent
types are registered; omit it when unknown. Only `fixed_roles:false` selects the
local-development general-purpose path (see [Native calls](#native-calls)).
Unknown fields refuse. The CLI keeps the report as `coordinator-reported` and never claims to have verified it. A
report naming a different harness than an unambiguous hint, or a harness absent
from ambiguous hints, refuses with both facts named; otherwise it settles the
current harness. `--input` without `--check-runtime` refuses. `runtime` holds
`checked`, `ready` and `report` (`backend`, `ready`, `capability` with `source`,
`report` and the derived `capabilities` booleans `fresh_context`,
`explicit_model`, `explicit_effort`, `observe_effective`, `completion`,
`stop_request`, `stop_confirmed`, `questions`, `correlation`, `release`, `replay`;
`unsupported` actions; `problems`). The native check is not ready without a
report, without fresh context control, when an explicit model or effort lacks
its start-tool parameter (`model`/`effort` for Claude Code, `model`/
`reasoning_effort` for Codex), or when the harness's native encoder cannot
express the reported tools (an unknown start `variant` or tool name, a missing
required start parameter, an unknown lifecycle tool name, or a reported
`release` tool; see [Native calls](#native-calls)); any worker problem also
makes `runtime.ready` false.

### Plan reviewers

The plan-review team comes from the repository, not from the coordinator. One
general reviewer always exists. Set `[plan.general].prompt` to use a
repository prompt in place of the bundled prompt. Specialists
exist only when named as `[plan.reviewers.<id>]` tables with
a `prompt`: a project-relative path to a Markdown prompt that defines the
specialist's whole remit. Optional `opt_in = true` leaves the specialist out of the
default team, so it reviews only when named with `--reviewers` (see Reviewer
selection); omitting the key or `opt_in = false` keeps it in the default team. Prompt files that are not named do nothing. Commenting out
a whole table removes the specialist from future teams; commenting out only its
`prompt` leaves an invalid entry. `general` (any case) is reserved, IDs follow the
work ID syntax, and duplicates, unknown properties (there is no `focus` or `remit`),
wrong types and blank paths refuse (exit 2). Both `plan` and `build` accept independent reviewer tables. Parsing
never reads a prompt, so a broken prompt does not block `status` or inspection of
saved work.

A repository prompt must be a relative path to a regular, readable, nonblank file
inside the canonical project root (also after symlinks) and outside the records root;
absolute or escaping paths refuse. Its relative links resolve from the directory the
prompt lives in (a symlinked prompt: its target's directory). The team is ordered
general first, then specialists by ID, whatever their order in the selected configuration. Prompts are
assessment logic only; the mandatory reviewer protocol (evidence, independence,
allowed writes, result shape, verification) is always the one bundled in the
executable and no prompt can change it.

`sf plan-reviewers --project ROOT` is read-only: it needs no work, compatibility,
guard or initialized records, writes nothing and starts no agent. Its JSON `data`
has the `project`, `records`, the `protocol` (origin, resource, SHA-256
`fingerprint`) and the ordered `reviewers`, each with `id`, `kind`, `origin`
(`bundled` or `repository`), `prompt` (the project-relative path or the bundled
resource), `path` (repository prompts), `source_dir` and the prompt `fingerprint`.
A failure names the reviewer and the path. The result is a preview, not an
authorization or a roster to copy: `plan-round` resolves the team again itself.

Build review uses the same rules with `[build.general].prompt`,
`[build.reviewers.<id>]` and `sf build-reviewers --project ROOT`.

```toml
[build.reviewers.security]
prompt = "sf-reviewers/build/security.md"
[build.reviewers.data-integrity]
prompt = "sf-reviewers/build/data-integrity.md"
```

Each table adds one specialist to the default team unless it sets `opt_in = true`;
remove or comment out the whole table to remove it. An invalid prompt prevents opening the round without partial publication.

### Reviewer selection

`sf plan-reviewers`, `sf build-reviewers` and `sf review-reviewers` accept
`--reviewers id,id` (general plus exactly those specialists) or `--general-only`
(general alone); without either the preview shows the default team: every configured
specialist not marked `opt_in`. `--reviewers` may name opt-in specialists.
An empty list, both flags together, an unknown or duplicate ID, or either flag on
another command refuses (exit 2) and names the available IDs. Only the selected
specialists' prompts are read, so a broken unselected prompt does not block the
preview or the round.

`round` and `plan-round` accept optional input `reviewers` (an array of specialist
IDs; empty means general only). The CLI validates it against the current
configuration and saves the sorted IDs before the round opens: `work.reviewers` for
build review and `work.plan_review.reviewers` for plan review, independently. Later
rounds, stages, continuation and recovery reuse the saved selection when `reviewers`
is omitted; with nothing saved, the default team is selected. A different
selection after an earlier round is a team change under the rules in the plan-round
section, and a refused round saves nothing. `reviewers` on any other action refuses;
standalone review keeps its selection in `subsystem.reviewers`. No selection changes
`sf.toml`.

### Automatic specialist selection

Auto mode lets the coordinator choose specialists for a team; the CLI never
chooses. It lists candidates, validates the coordinator's choice and records it,
after which the team is an ordinary saved selection, frozen and checked for
freshness like any other.

Settings, all optional:

```toml
[build]
specialists = "auto"          # or "configured", the default; also in [plan] and [review]
max_auto_specialists = 2      # integer >= 1; caps the chosen candidates; omit for no cap

[build.reviewers.workflow]
prompt = "sf-reviewers/build/workflow.md"
required = true               # always on an auto-mode team

[build.reviewers.state-integrity]
prompt = "sf-reviewers/build/state-integrity.md"
select_when = "records, publication, ownership, storage format or recovery change"
```

In auto mode the team is general, every `required = true` specialist, any
specialists named with `--reviewers auto,id`, and the candidates the coordinator
chose, each with a one-line reason. Every other configured specialist is a
candidate, opt-in or not. `required` with `opt_in`, a wrong type, and the reviewer
IDs `auto` and `configured` (reserved in any case) refuse (exit 2), naming the
reviewer. A candidate needs a nonblank `select_when` only where auto mode applies:
an auto preview, a round or establishment that takes a choice, or recording one
refuses naming the candidate without one. Configured-mode projects need no texts.

Flags (previews; the skills pass the same forms): `--reviewers auto` or
`--reviewers auto,id,...` selects auto mode with those IDs named;
`--reviewers configured` selects configured mode and takes no other IDs.
`auto` and `configured` together, or either with `--general-only`, refuse (exit 2).
`--general-only` and `--reviewers id,id` without `auto` stay explicit selections
and bypass auto mode. In auto mode a preview's team holds general, required and
named specialists, and JSON `data.auto` adds `mode`, `required`, `named`,
`candidates` (each `id`, `select_when`, `opt_in` when set) and
`max_auto_specialists` when configured; the text form lists each candidate with
its text. Previews never choose.

Round input `selection` (on `round` and `plan-round`; standalone review gives it as
`subsystem.selection` to `establish` or `review-restart`) is
`{"mode":"auto"|"configured","named":[ids],"chosen":[{"id","reason"}]}`. `mode`
and `named` carry the invocation's flag and are omitted without one; `named`
needs `mode:"auto"`. `chosen` is the coordinator's choice: an empty array chooses
no candidate, which is valid, and an absent one is no choice. `selection` together
with `reviewers` refuses; on any other action it refuses.

The effective mode is the flag (`selection.mode`); otherwise the mode saved on the
plan review or build (at its first round or by a later team change); otherwise
`configured` when that review already opened a round without a saved mode (plan-review
rounds never count for the build, nor build rounds for plan review); otherwise the
workflow's `specialists` setting. A configuration edit never switches the mode of
work under review. Before any mutation, a choice must be in auto mode, name only
candidates (configured, not required, not named), each once with a nonblank
single-line reason, and stay within `max_auto_specialists`.

A round that forms an auto team needs `chosen`; without it the command refuses
(exit 2) with no mutation, never defaulting, and status `reason` (and plan review's
`review_reason`) names the review awaiting an auto choice. `team.pending_choice` is
set whenever the next round of that review will need a choice, also before it is
due (for example while a scope is still being implemented). Choices are taken:

- Plan review: at its first `plan-round`. Later rounds reuse the saved team; a
  choice there refuses.
- Standalone review: at `establish`, and again at an explicit `review-restart`
  of auto-mode work.
- Build: at the first round of each single or stage scope whose stage names no
  reviewers; later rounds of the scope, verification rounds included, reuse it,
  and a second choice refuses. A stage naming its reviewers gets them plus
  required and named specialists, and final review gets general plus required,
  named and the union of the specialists of the last full round of every closed
  stage scope; both refuse a choice. Each scope's team is saved when it first
  opens, so later edits to `required` or `select_when` never change an active
  team; prompt edits surface through the ordinary freshness checks.

In an auto-mode build, a new scope whose first round forms its intended team (a
recorded choice, a stage's named team or final review's union) needs no
`team-change` provenance even when that team differs from the closed scope's. A
flag that changes the saved mode or named IDs, or an explicit `reviewers` list in
an auto-mode build, is an owner team change: it needs `team-change` provenance
and a new full round, also when the roster stays the same. Switching to auto
needs a fresh choice for the active scope (plan review: replaces its auto record);
switching to configured removes the auto record and uses the explicit or default
selection exactly as configured builds do, and final review then uses the saved
build selection without the union. Closed scopes keep their saved teams.

Opening a round or establishing review-only work with a choice is one atomic
publication. An interruption before it commits records no choice; after it commits
a resent `round`/`plan-round` refuses as busy while the round is incomplete and a
resent `establish` refuses, and the recorded choice is unchanged. A resuming
coordinator reads the recorded choice from status instead of resending.

Status shows the team source as `team` (`source` `auto` or `configured`; in auto
mode `named` and each `chosen` candidate with its `reason`), and `plan_review.team`
for plan review. In both modes `saved` is true when the work has a saved team that
later rounds reuse, and `reviewers` lists its specialists; a saved empty team is the
general reviewer alone. In configured mode the saved team is the round's explicit
selection or the active stage's plan-named reviewers; without one, the next round
forms the default team. The text form prints a `Team:` line and a
`Plan-review team:` line, for example
`Team: configured selection; saved team: general + integrity` or
`configured selection; no saved team, the next round uses the default team`. Handoff and `findings` name auto-selected teams with each chosen candidate's
reason, closed build scopes included.

The configuration file can be committed alongside source; generated records remain
separately ignored. Changing `records` never migrates data or switches checkout
bindings. An active/existing binding still requires the documented explicit switch
procedure. If the configured location differs from an existing binding, workflow
inspection and mutations refuse with the previous location and recovery instructions. Restore
`records` in `sf.toml` to that location, inspect/release existing ownership, then
set the intended new location and explicitly switch the inactive binding. No data
is moved by this sequence. Plan-reviewer selection is configured as described
above; worker targets are [execution settings](#execution-settings).

## Status and gate

`status` and `gate --operation implement|fix|review|complete|resume` only read.
Git inspection runs with `--no-optional-locks`, so it never rewrites the index.
Both print the compact view by default and the full view with `--full`
(`sf status --project ROOT --work ID [--full]`); `--full` applies to no other
command. The views are projections of the same records; neither changes them.
Status also includes `guard`: `active`, the public `id` (not the private token),
`operation`, `scope` and an unfinished `takeover` marker. A guard read error is
reported in `guard.error`; it must not be interpreted as inactive ownership.
Both views include the current context identity, missing reports, outstanding
originals, accepted risks, a `state`, a descriptive `next` action and its
`reason`.

The compact view (`data` of `status --json` and `gate --json`) holds:

- the [mutation output](#mutation-output) fields `revision`, `state`, `next`,
  `reason`, `guard`, `scope`, `outstanding` and `missing_reports`;
- `context`, `mode`, `inputs`, `team`, `accepted_risks`, and when present
  `stages` (the ordered stages), `dispute_verifiers`, `integration` and
  `export_path`;
- `assignments`: pending assignments as `id`, `role` and `round`;
- `plan_review` (when a plan exists): the review `status` and, for requested
  review, `review_state`, `review_next`, `review_reason`, `outstanding`,
  `remaining_rounds`, `current_pass`, `completed_rounds`, `budget`,
  `missing_reports`, `team`, any `reassessments`, the full inspected
  `snapshot`, the saved `reviewers` selection when one exists, and the open
  round's `assignments` and any `reassessing` assignment as `id`, `role` and
  `round`;
- `execution`: the attempt summaries of the current build and plan-review
  rounds, every attempt prepared under the active guard and every non-terminal
  attempt, each with the public `guard` ID it was prepared under;
- `work`: `completed_rounds` and `budget` of the active scope, the saved build
  `reviewers` selection when one exists, `plan` with `path` and `identity`, and
  `plan_review` with `snapshot` and any saved `reviewers`.

The full view keeps the summary, `context`, `mode`, `inputs`, `team`,
`accepted_risks`, `dispute_verifiers`, `integration` and `export_path` fields
and differs elsewhere: `work` is the whole work record (revision, stages,
rounds, closed scopes, history and attempts); `execution` lists every attempt
summary, without `guard`; `assignments` and the `plan_review` open-round and
`reassessing` assignments are full frozen assignments; `plan_review` has no
`snapshot` or `reviewers` (see `work.plan_review`); and there is no top-level
`revision` or `stages`. It adds `configuration`, `scope_base`, `round_profiles`
and `kept_results`, the results kept through recovery (scope, round, assignment,
attempt, state, harness, profile). Use `--full` for recovery inspection and
audit; routine decisions read the compact view.

States are `ready-for-review` (no complete review of the current
snapshot, context or recorded responses, and a new round could verify every
outstanding original: each has a response on the current snapshot, and for
implementation work no required check failed on the current content; next
`review`), `changes-needed` (next `implement` when authorized implementation
work has no round and its snapshot is still the recorded baseline or a required
check failed on its current content; next `fix` when fixing is authorized and,
after a round, the reviewed snapshot has outstanding blockers, a required check
failed on the current content, or outstanding originals lack a current-snapshot
response, whichever the reason names), `in-review` (a round is open and
required reviewers have not all reported; next `await-reports`), `awaiting-checks`
(a review passed but no current passing required check is recorded; next
`check`), `awaiting-build` (work is otherwise ready but lacks the owner's build request
for the exact plan; next `owner-build`), `blocked` (a problem the workflow cannot pass on its own;
next `owner-decision` for an unanswered question, `close-interrupted` for an
interrupted round, `owner-extension` after budget exhaustion,
`owner-resolve-blockers` for blockers in review-only work, which has no authority
to fix them, `plan` when the plan or its external review evidence is missing,
`plan-review` when requested plan review has no current pass, or `detail` for an
outline-only stage), `stale` (next `inspect`, including changed binding inputs)
and `complete` (next `stop`). A failed required check never makes implementation work
`ready-for-review`, whether or not a round has reviewed that content. Review-only
work cannot change its content, so it starts `ready-for-review` and a failed
check alone does not change that. Implementation work whose snapshot differs
from the baseline starts `ready-for-review` when no required check failed on it.
Never treat status or an answer alone as an execution request. A build answer
explicitly directing continuation resumes the paused operation under its existing
build request, original command boundary and stage stop, after the normal
ownership and freshness checks. It does not accept a changed plan or authorize
integration, recovery or extra rounds. Gate failure is the
authoritative mechanical prerequisite diagnostic.

Mutations take `--compat 1 --input -|FILE`; record actions additionally require
`--session S --revision N`. There is no token flag.
See [durable coordinator credentials](#durable-coordinator-credentials). `--input -` reads the JSON object from stdin; use it
for requests the caller writes itself, so no file is left behind. A file must be
inside the work's inputs directory, `<records-root>/<work>/inputs/` (status field
`inputs`); any other path refuses, so input files never sit loose in the records
root or collide between works. Reviewer results use files there (see `round`).
Input is decoded strictly: unknown fields, field names that differ only in case,
duplicate field names, invalid UTF-8 and a second JSON value refuse. The same
rules apply to worker results, receipts, capability reports and `sf.lock`.
`--compat` versions the input, so inputs carry no `schema`.
The CLI stamps every provenance `date` with its RFC3339 recording time; an input
that supplies one refuses. Every accepted input is stored in the work's history.
Never commit credentials. Carry the returned revision into the next mutation.
The [JSON input schema](input-v1.schema.json) describes accepted
field shapes. Command-specific conditions below remain enforced by the CLI.
The complete machine field definitions are the exported JSON tags in
types.go (`internal/workflow/types.go` in the source repository); all actions use the one `Input` envelope,
with only their relevant fields supplied. Results are `ResultInput` nested in `result`.

## Mutation output

Successful work-record mutations return a compact `data` object with `revision`,
`state`, `next`, `reason`, the public `guard` summary, `scope`, `outstanding`
finding IDs and `missing_reports` for the active build or standalone scope.
For requested plan review, `plan_review` adds `review_state`, `review_next`,
`outstanding`, `remaining_rounds`, `current_pass` and the full inspected
`snapshot`. Use `data.revision` for the next work-record mutation.

| Command | Additional fields in `data` |
| --- | --- |
| `establish`, `plan`, `detail` | `work.plan` with `path` and `identity` when a plan exists. |
| `round`, `plan-round` | `assignments` with pending assignment `id`, `role` and `round`. |
| `plan-reassess-open` | `reassessing` with the new delta assignment's `id`, `role` and `round`. |
| `writer-publish`, `round-publish` | `published` in publication order. |
| `integrate-open`, `integrate-ready`, `integrate-record` | `integration` with the pinned target, path, latest automatic merge details and prepared candidate when available. |
| `review-export` | `export_path` for the exported Markdown. |
| `recover` | `recovery` with the recovery outcomes. If no work record exists, only `revision: 0` and `recovery` are returned. |

Use `sf status --full --json` for the full work record, configuration and
frozen assignments; compact `status` carries the check `context`. Status, handoff,
findings and gate retain their inspection output. Execution commands still return `data.execution` with their
own revision. `guard-acquire`, `guard-resume`, `guard-release` and
`guard-switch` return only the public ownership fields `id`, `operation`,
`scope`, `work` and `records` (empty `id`, `operation` and `scope` after a
release or switch); never the token, session or binding history.

## Build skill plan-file input

The conversational skill accepts
`sf-build [--backend ID] [--config FILE] run [--recover] [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only] [--one-stage] [plan.md]`.
This is skill syntax; the executable continues to use the structured operations
below. The optional path names one readable, nonempty regular Markdown file.
Relative paths resolve from the selected project root; absolute paths and quoted
paths containing spaces are supported. Missing, unreadable, nonregular or empty
files, extra positional paths and unknown options refuse before mutation.

Use `--recover` first when supplied. Put `--one-stage` after any reviewer
options and before the path. It is valid once and only on `run`. After the usual
startup and resume gates, the skill targets the active unfinished numbered stage,
or the next numbered stage when the active one already passed. Once the target
reports `stage-complete`, the invocation stops before `advance`, including
before opening `final` after the last numbered stage. If all numbered stages
already passed at startup, the invocation opens or resumes final review instead.
A single-scope plan runs normally. Ordinary checks, review and authority gates
apply. The target survives an explicit answer-and-resume of the same invocation
and is selected afresh on a new invocation.

A path matching the saved plan's canonical path selects that existing work,
including its configuration, review history and progress; current identity and
resume gates still apply. A different path cannot silently replace an existing
plan or bypass a checkout binding; the coordinator asks which work is intended.
Without saved work, establish the supplied external file directly using `plan`,
without rewriting it or requiring planning-skill adoption. Resolve relative binding
references from its directory into absolute source paths. Without a path, use the
saved current plan; if none exists, request a plan file.

The owner's invocation accepts the exact selected plan under the existing build
request rules. Requested incomplete or stale review still blocks implementation;
never-requested review remains visibly unreviewed. Other skill commands retain
their existing arguments and stopping boundaries. See the
portable workflow (`skills/build/shared/workflow.md` in the source repository).

## Concrete operations

1. `guard-acquire --session S`, input `{"operation":"record"}` durably saves a private
   credential and returns only the public ownership fields `id`, `operation`,
   `scope`, `work` and `records`, never the token or session. There is no
   timeout. Canonical checkout private Git metadata binds one work and records
   root, rejecting alternate names/roots. Other operation values are implement,
   fix and review; these check their gate before ownership. While the same
   `--session` holds a guard and every execution attempt under it is terminal
   (none prepared also counts), `guard-acquire` of the next operation switches
   ownership atomically without `guard-release`; the history records the
   transition. A live attempt, an abandoning guard, an implement or fix guard
   with no recorded writer attempt, a review guard whose open round has an
   unfinished assignment never dispatched through execution, unreadable work
   state (except for a record guard), or another session refuses.
2. `establish`, revision 0: outcome, full original baseline commit, plan path or `plan_content`,
   optional source paths, explicit external review status, required check commands,
   and optional authority. The baseline must be a 40-character hexadecimal ID of
   a commit object; letter case is accepted and the lowercase form Git prints is
   recorded. Abbreviations, names, revision expressions and tag objects refuse.
   Example:

   ```json
   {"outcome":"Implement the supplied receipt contract",
    "baseline":"FULL_COMMIT","plan":"fixture-plan.md",
    "review":{"status":"never-requested"},
    "required_checks":["go test -race -cover -run TestWriteReceipt ."]}
   ```

   A plan is established over the checkout as it is. An uncommitted brief named
   as a binding source (by an absolute or relative path) and unrelated work in
   progress do not refuse `establish`; the CLI records HEAD plus the exact
   content of dirty and untracked files, excluding the plan, its binding sources
   and the records root, as the inspected snapshot. Execution still needs a clean
   committed tree: commit the work, then adopt it with `snapshot` and `inspected:true`.

   Review-only input uses `review_only:true`, a clear outcome/baseline and no plan.
   It permits review but cannot authorize fixing. External plan status values are
   never-requested, incomplete, stale, current-pass. A current-pass needs portable
   attributable evidence, its exact plan blob in review.plan, exact input
   fingerprints in review.inputs, and no outstanding review obligations. It is an attested
   summary of existing review evidence; the CLI does not execute plan review.
3. `authority`, input `authority:[...]`: provenance objects have kind, target,
   scope `single`, recorder and concise actual owner request/reference; the CLI
   adds the recording date.
   The only kind is `build`: the owner's build request, targeting the exact
   `work.plan.identity` returned by status, which hashes plan and binding sources.
   It accepts that plan and authorizes implementing, fixing and committing selected
   snapshots; it never authorizes merging or infers a review pass. Any other kind
   refuses, here and in `establish`.
4. `plan` saves Markdown/bindings. `establish`, `plan` and `detail` accept
   `plan_content` as a nonempty Markdown string. The CLI publishes it at
   `<records-root>/plans/<work>.md` for a new plan; revisions retain the current
   destination. An explicit `plan` selects a destination instead (relative paths
   resolve under the project). The result's `work.plan.path` is the absolute destination
   and `work.plan.identity` identifies the exact content and bindings. For example:

   ```json
   {"plan_content":"# Receipt plan\n\nImplement receipt validation.\n",
    "sources":["brief.md"],"review":{"status":"never-requested"}}
   ```

   Use this input with `plan` for an existing work, or add outcome and baseline
   for `establish`. Publication requires a record guard. Omit `plan_content` to
   retain the existing external-plan contract: `plan` names a readable input file
   and the CLI records it without writing there. Content publication refuses
   symlinks, binding-source destinations, Git/work metadata and destinations
   inside records other than the work's default. Existing files may
   be replaced only when they match the current recorded plan at that path, or
   already contain the exact proposed bytes (safe retry). A changed or unrelated
   file refuses. Explicit destinations have a persistent `<path>.lock` sidecar;
   keep both outside source or ignore the designated outputs before execution.
   These sidecars are excluded from inspected plan-review snapshots.

   The file is published with an atomic rename; immutable versions and the state
   pointer preserve history. See [publication limits](state-format.md) for the
   interruption boundary between file export and record commit. Revised bindings need a new build request. After execution began, `plan` records a material plan
   revision under a `record` guard and never beneath an incomplete review round:
   the new identity invalidates the build request, the requested plan-review pass, checks,
   the reviewed round's conclusions and any recorded scope pass, so the scope
   reassesses. Rounds, responses, original blockers and history are kept, and stage
   order, names and goals stay frozen. Never overwrite history.
5. `guard-release` requires `--session S` and derives worker state from the
   recorded attempts. Any guard (record, implement, fix, review, plan-review) under
   whose public ID no execution attempt was prepared or started is released with
   `no_dispatch:true` plus concrete evidence; for a writer guard the evidence must
   also rule out a writer launched outside execution, which the CLI cannot see.
   A guard under which at least one attempt was prepared and every attempt is
   terminal is released with no attestation (`{}`); a review guard also needs
   every unfinished assignment of its round dispatched through execution, as the
   owning session's acquire transition does. A cancelled round has no remaining
   dispatch requirement. Only otherwise does release need
   workers_stopped:true plus actual native stop/completion evidence. The history
   entry of the first two forms holds no worker-stop claim. `no_dispatch` refuses
   together with workers_stopped or after an attempt was prepared, and a guard
   that recorded an abandonment refuses workers_stopped:true. Each refusal names
   the release that applies. Reacquire implement/fix/review ownership as needed.
   Writer/reviewer roles must not operate simultaneously.
6. Implement/check/commit selected source under the owner's build request yourself.
   `snapshot` records the clean current commit under an implement/fix guard.
   `check` takes `check:{command,result,tree,context,evidence}`. Result is passed,
   failed or skipped; evidence identifies actual output and relevant environment.
   Tree and context must match the current identities in status. Checks on an older
   commit can cover later commits only with identical source tree and context.
   `writer-publish --attempt <id>` (no `--input`), after the coordinator
   committed exactly the writer's tested tree, records `snapshot`, every reported
   check and each `change`/`dispute` response (`<kind>: <text>`) from the
   attempt's accepted `completed` writer result artifact (the bytes validated at
   `result-ready`, never the file as rewritten later), in that order through the
   same validation. An attempt without that accepted result, or one that is not
   the latest writer attempt under the current guard, refuses. A rerun skips the
   snapshot, identical checks and identical responses already recorded. A check naming another tree than HEAD's refuses before any write;
   a later refusal names what was already published. Questions are not recorded.
7. `round`, under a review guard, resolves and freezes the selected build team.
   A stage's `reviewers` (from its plan record) replace the saved selection for
   that stage, which then refuses an explicit round `reviewers`; final review uses
   `work.reviewers`. A new scope carries the closed
   scope's roster, so a changed team needs `team-change` provenance, unless the
   plan names either stage's team or an auto-mode build forms the scope's
   intended team (see [Automatic specialist selection](#automatic-specialist-selection)). After a complete round of the same context
   whose coverage chain reaches a full round of the unchanged team, the next build round is a verification round
   (`kind:"verify"`, `from` the covered snapshot): it assigns only the roles
   verifying uncleared primary blockers, each with `task.delta` `{from,to}`, or
   the general reviewer alone when none remain. A round that freezes
   [owner approval criteria](#owner-approval-criteria) also includes the
   general reviewer when blockers remain. A blocker verified at the covered
   snapshot carries through a complete verification round without a new response;
   with a changed plan context nothing is carried. A full round (such as a team
   change) reassigns carried blockers with `carried:true` in their
   `task.verification` entry and their verified response; the responsible role
   re-verifies each on the current snapshot without a new response. Any other
   assigned blocker whose latest response predates the snapshot refuses the
   round, naming it, until a current response is recorded. While a pending
   integration's latest merge lists conflicts and the snapshot is its resolved
   merge commit (parents: the merge base, then the pinned target; anything else
   refuses), the first such round of the unchanged team is a focused integration
   round (`kind:"integration"`, `from` the reviewed snapshot): every saved role
   reports, with `task.delta` and
   `task.integration` `{reviewed,target,base,tree,conflicts,candidate}`; carried
   verifications stay carried. It supplements, and does not replace, the reviewed
   snapshot's whole-feature coverage; later rounds are ordinary verification rounds.
   Completion needs the current complete round plus the chain of complete rounds
   its `from` reaches (through verification and integration rounds), ending at a
   full round. Plan review uses its own focused rounds (see [Plan review, stages
   and handoff](#plan-review-stages-and-handoff)); standalone review always uses full rounds.
   Each assignment carries the frozen protocol, selected prompt, task and exact
   snapshot, and names a `result_path`,
   `<records-root>/<work>/inputs/<scope>-<assignment>.json`; the CLI creates the
   inputs directory. Status exposes pending assignments for resumption. Subsequent
   team changes need owner provenance of
   kind team-change targeting the work. Outstanding findings survive team changes. An owner-agreed qualified
   replacement role names its original role ID through `replacements`. Assignments list
   outstanding verify IDs; replacement never clears an original by itself.
8. `result` accepts one terminal result per assignment. The reviewer writes
   `{"result":{assignment,context,outcome,report,findings,verifications}}` to the
   assignment's `result_path`, and the coordinator publishes it with
   `--input <result_path>` without copying the report. The CLI copies schema, work,
   scope, round, role and snapshot from the frozen assignment; `context` must match
   it. Outcome report/blocked/failed and substantive report text are required. Findings need unique IDs prefixed by their assignment ID plus `-`,
   blocking flag, location, problem, consequence and evidence. Duplicate_of groups
   originals without closing them. A build-review finding may set `pre_existing`
   when its cited code is unchanged since the assignment's `task.build_baseline`
   (the build's original baseline, also in later stages, where `task.baseline` is
   the previous stage's head). A blocking pre-existing finding needs `requirement`,
   the plan requirement that depends on the defect; `requirement` on any other
   finding, and either field in plan or standalone review, refuses. Pre-existing
   advice never blocks. `round-publish` (no `--input`) selects the open
   plan-review round with a plan-review guard and validates each file as
   `plan-result`, including focused-round verdict rules. Otherwise it uses the
   open build or standalone round and `result` validation. It publishes ready
   files in assignment order, one revision per result, and skips missing files.
   It stops at the first refusal, names the assignments already published and
   refuses when no file is ready. A refusal returns no revision. Use status to
   get the current revision before resuming a partial publication. Each file must be a regular file inside the inputs directory, at most
   1 MiB, holding one JSON object whose `result.assignment` is the assignment
   whose `result_path` it is; a symlink or FIFO refuses without blocking. Unknown/retired/mismatched/stale results refuse.
   Identical accepted replay returns the original accepted state without revision
   advancement, even after later snapshots; conflicting replay refuses.
9. `response` under a fix guard and `plan-response` under a plan-fix guard
   take a nonempty `responses` array. Each entry names the finding, `kind`
   (`change` for a fix or `dispute` with concrete evidence), text and the
   current scope snapshot. The CLI records the batch as one input in one
   revision. An invalid entry, duplicate finding or obsolete singular
   `response` field refuses the entire input. `writer-publish` records the fixer's kind and
   text unchanged and skips its `question` answers. The
   CLI computes the response blob, which identifies the exact response; an input
   that supplies `blob` refuses. Every original blocker
   needs a response or checkable dispute; a grouped duplicate shares its primary's.
   Before opening the next build round, the build review step dispatches one
   verifier for each current dispute on an open primary, including its grouped
   duplicates. The verifier examines the original reviewed Git snapshot.
   A matching accepted second opinion appears only on that finding's responsible
   assignment in `task.verification[].second_opinion`. If the verifier is
   unavailable, the reviewer still verifies normally. No review roster or
   budget changes, and the verifier cannot resolve a finding.
   The next round's `verifications` name finding, response blob, verified/unresolved
   outcome and evidence. Only a role that reported the primary (or its owner-agreed
   replacement) can verify it, at the current response/snapshot (or, for a
   `carried` entry, the response its assignment names); a grouped
   duplicate is never verified directly. A full
   report or fixer response alone cannot close an obligation.
10. `disposition` preserves explicit withdrawal by original role or risk-acceptance
    with owner provenance targeting that individual finding and its consequence.
    Writer guards refuse disposition publication. In plan and standalone
    review a `duplicate` disposition never closes an original and takes no `of`.
    In build review a `duplicate` disposition, attributed to the duplicate's
    role, names its primary in `of`: another
    original of the scope that is not itself grouped, blocking when the duplicate
    blocks; a finding that is already a primary cannot be grouped. The duplicate
    then follows its primary (grouping refuses while a round awaits reports, since
    it may already assign the finding): one response, one verification by any reporting
    role, or the primary's withdrawal or accepted risk closes both, while the
    duplicate's own withdrawal or accepted risk closes only itself. These are coordinator-attested facts, not authenticated
    proof of who typed them. A coordinator must validate native reviewer origin
    and actual owner permission before recording them.
11. `decision` first records id/question, then the same id/question and owner answer
    with kind decision targeting the decision ID. A recorded answer is immutable.
    Unanswered material questions block applicable gates. `extension` takes
    extra_rounds and owner provenance kind round-extension targeting the work.
    The budget is `build.review_rounds` completed substantive rounds (default
    three; see [project configuration](#project-configuration)). Failed/blocked/pending
    attempts do not consume it; a pass in the last allowed round completes normally.
12. `interrupt` with evidence permanently invalidates the current round after
    observed source interference. Restoring source does not rehabilitate it.
    `close-interrupted` requires workers_stopped, inspected and evidence, allowing
    a new round without counting the incomplete one. `retire` an interrupted pending or
    blocked/failed assignment only with inspected worker-stop evidence; it creates
    a new linked assignment with its own ID and result path, preserving frozen role
    and original result. Where execution attempts are recorded, the CLI-computed
    fact that every attempt is terminal (including `abandoned`) replaces
    workers_stopped: for `retire`/`plan-retire` every attempt of the assignment,
    for `close-interrupted`/`plan-close-interrupted` every attempt of the round,
    with every active assignment of the round that has no result dispatched
    through an execution attempt (inspected and evidence still required; the
    interruption is never rehabilitated; a partially grouped round keeps
    workers_stopped). The alternative needs at least one recorded attempt in its
    unit; with none, workers_stopped is required. A result for an assignment with
    recorded attempts publishes from a `completed` attempt prepared under the
    current guard, or is kept (below) from a keeping candidate; other results of
    abandoned, revoked or retired attempts refuse.
    Progression (`advance`, `plan-advance`, the completion gate) refuses while an
    attempt of the scope is non-terminal.

    Use `cancel-round` for an incomplete build or standalone review round, and
    `plan-cancel-round` for an incomplete plan-review round. Under a record or
    matching review guard, supply `evidence` and owner provenance with kind
    `round-cancel`, targeting the work with its `single` or `staged` scope.
    Every recorded attempt of the round must be terminal, including attempts of
    replaced assignments. Unprepared assignments are eligible for cancellation.
    Omit `workers_stopped`. The refusal for a non-terminal attempt names the
    applicable skill's recovery action.

    Cancellation closes the round without consuming budget or allowing it to
    pass. Accepted results and responses stay in history. Identical retries
    acknowledge accepted results without advancing the revision. Findings remain
    open under the ordinary obligation rules, and the next responsible reviewer must
    verify any response whose only verification came from the cancelled round.
    The matching review guard can release or transition without dispatching the
    cancelled assignments. Use `round` or `plan-round` to open another review under the applicable
    source, team and finding gates. For an observed source interruption use
    `close-interrupted` or `plan-close-interrupted`.
13. `recover` (`sf recover --project ROOT --work ID --compat 1 --session S
    --revision N --input -`) is the owner's explicit one-step recovery of any
    work, whatever the guard's operation or scope, and also with no active guard.
    S is the recovering coordinator session `<harness>:<session>`; the CLI uses
    the bridge session after the harness prefix to judge native handles and reads
    no credential. N is the inspected work revision (0 when the work has no
    records). Input takes only the inspected public `guard_id` (empty when no
    guard is active), inspected:true, source/commit/publication/result-file
    evidence and owner provenance of kind recovery targeting the work with its
    `single` or `staged` scope. workers_stopped, no_dispatch, tokens and every
    other field refuse. It runs in phases, because the checkout lock is
    non-blocking and the checks may contact a runtime:

    - **Fence**, under the lock: compare the guard ID and revision, then replace
      the active guard with a takeover-only record guard, recording the request
      in binding history. The old coordinator can publish or prepare nothing more.
    - **Check**, outside the lock: apply the abandonment criteria of
      [execution recovery](#execution-recovery) to every non-terminal attempt.
    - **Publish**, under the lock and the takeover guard: revalidate each
      candidate, including late receipts written meanwhile; abandon the
      qualifying attempts with recovery provenance; keep valid reviewer results;
      replace with linked replacements each unfinished assignment that has an
      abandoned attempt without a kept result; publish one generation.
    - **Release** the takeover guard.

    The output is status plus `recovery`: `abandoned` and `remaining` attempts
    with criteria or reasons, `kept` results (scope, round, assignment, attempt,
    state, harness, profile), `replaced` assignments, `not_kept` result files with
    the refusal, `stale` rounds with their next action, and a warning
    that abandoned workers may still run. Remaining attempts keep their
    assignments and are settled later through observe and stop. Assignments with
    no recorded attempt, including earlier recovery replacements, are left as they
    are, so repeated recovery never builds a chain.

    Changed review inputs (the whole-work freshness check) keep no result and
    replace no assignment in the open round; an interrupted round likewise. The
    guard is still revoked. If an attempt remains non-terminal, `stale.next` names
    `execution-observe` and the diagnostic names the closure step after settlement.
    Otherwise recovery names `cancel-round` or, for an interrupted round,
    `close-interrupted` with its usual evidence requirements.

    A changed guard or revision refuses before fencing (busy or stale); ambiguous
    work, corrupt records, conflicting bindings and installation drift refuse as
    for other commands. A failure after fencing leaves the takeover guard, which
    refuses ordinary work and acquisition. Refresh status and retry the same request
    with both the takeover `guard.id` and the current work revision from that
    response. A retry after publication adds no replacements and keeps no result twice.
    Recovery does not stop old agents or protect against direct filesystem writes;
    it preserves findings, responses, budgets and authority and does not
    rehabilitate interrupted reviews. No automatic recovery, source replay, PID or
    expiry takeover is introduced.

    **Result keeping.** A review or reassessment attempt is a keeping candidate
    when it was abandoned, or completed under a guard that is no longer current,
    and no result of it was accepted or rejected. A review attempt's frozen
    `result_path` file is kept when it passes the `result` validation against the
    frozen assignment and context, the work is fresh, and the round is open and not
    interrupted. Keeping follows the assignment's linked replacements: it requires
    that no replacement after it has a recorded attempt or result, so at most one
    result fills a slot. Only retirement by recovery is undone: an assignment, or a
    replacement in its chain, retired through `retire` or `plan-retire` stays
    retired, and a retired assignment is kept only from an abandoned attempt, so
    its file refuses. It
    reactivates the original assignment, retires its unprepared replacements,
    records the result with `kept` (attempt, state, profile, harness and the guard
    that recorded it) and marks the attempt's result accepted; finding IDs keep the
    original's prefix. Keeping runs during `recover` and later when the
    coordinator publishes the file with `result`, `plan-result` or `round-publish`
    under the matching review guard. A kept result must match the report at the
    attempt's frozen path, including when publication takes JSON from stdin.
    Cross-guard observation of an eligible completed attempt reports
    `result-ready`. Once a replacement is prepared, the original's file refuses,
    naming it. A format-rejected or accepted attempt is never a candidate.
    The report of the open reassessment of a complete plan-review round is kept
    from its latest attempt when that attempt is a candidate and the report passes
    the `plan-reassess` checks: the carry records `kept`, and the attempt's result
    is accepted. This runs during `recover` and later through `plan-reassess`
    under a record guard. Writer results are never kept. A kept result or carry
    counts like any other; status `--full` (`kept_results`), the plan handoff, `sf
    findings` and the review export mark it as kept through recovery and name the
    attempt and its harness.

Before dispatch/publication/progression/resume, capture clean HEAD/index/worktree
and nonignored untracked source, excluding only records. Missing input differs
from changed input. Sampling cannot detect every transient edit. No prompt or
source check establishes filesystem isolation. Only a current complete team,
required passing checks and each original blocker explicitly discharged can pass.
Accepted risks stay visible. Review-only completion concerns its assigned scope,
never unspecified implementation. No native support is claimed by mocked tests.

`guard-switch` explicitly rebinds an inactive checkout to another work/records root.
Supply inspected:true, workers_stopped:true, concrete evidence and owner provenance
kind binding-switch targeting the old work. Without workers_stopped, the CLI reads
the old work's records read-only and accepts when it has at least one recorded
execution attempt, every attempt is terminal, including `abandoned`, and every
active assignment without a result in the current scope round and the current
plan-review round was dispatched through an execution attempt; the binding
history entry then holds no worker-stop claim. Unreadable records, a live or
unknown attempt, no recorded attempt, or an unfinished pre-change assignment
without an execution attempt refuse that form. This includes a replacement
assignment created by `retire`, `plan-retire` or `recover` that was never
dispatched: until it has an execution attempt, worker-stop evidence is required
(retiring it again only creates another undispatched replacement). Active or uncertain ownership refuses;
this operation preserves old records and never creates a checkout or replays work.

Review inspection may examine a snapshot with failed or absent checks; completion
still requires every current required check passing. Automated run stops on failed
required checks. An explicitly requested individual review can inspect broken
existing changes without converting failed evidence to a pass.

After confirmed worker stop and inspected recovery/release, explicit
`guard-acquire` for implement/fix may include inspected:true and concrete evidence
of the actual partial source/commit outcomes. The stop evidence is the latest
binding history entry's workers_stopped (a `no_dispatch` release is never stop
evidence) or, for implement/fix, the CLI-recorded fact that every writer attempt
of the work is terminal, including `abandoned`, with at least one recorded. It permits continuing known partial
edits under unchanged authority; pending reviews, changed bindings, questions and
exhausted budget still refuse. It never replays source actions. A recording guard
may adopt an inspected clean selected commit through snapshot with inspected:true
and evidence, preserving baseline/history and requiring fresh review/checks.

## Execution commands

`execution-prepare`, `execution-start`, `execution-observe`, `execution-reply`,
`execution-stop` and `execution-release` record worker
execution transport; [execution recovery](#execution-recovery) belongs to `recover`. They take the usual mutation flags (`--compat 1 --session S
--revision --input -|FILE`; `execution-prepare` also takes
[`--backend ID`](#per-command-backend)) and a single JSON object of at most 256 KiB,
including whitespace. Oversized input and trailing JSON are refused. The input
contains an `execution` object
([input schema](input-v1.schema.json) `$defs/execution`); every other
command refuses `execution`, and only `guard-release` takes `no_dispatch`. Each
refuses a guard with an empty public ID (release or recover it and acquire a new
one) and answers `data.execution` with `revision`, the `attempt` summary and at
most one `action` from the closed union in the
[execution schema](execution-v1.schema.json): `native-call`
(`purpose`, `tool`, `variant`, exact `arguments`), `wait` (`via` `tool`,
`notification`, `foreground` or `observe`), `question`, `result-ready`
(`assignment`, `result_path`), `blocked` (`category`, `reason`, optional `next`)
or `settled` (`state`, `release`, optional `reason` for an unavailable second opinion). No command launches anything on its own initiative or infers a stop from silence.
External observation may replay an exact accepted runtime request, as described
below; it never creates a replacement worker. Status shows the work's
attempts under `execution` without backend handle data (compact status lists only
the current-round, active-guard and non-terminal attempts). For each prepared attempt
on a current assignment, status and `execution-prepare`'s `attempts` list return
the same `launch_header` for its `group` and its own `launch_announcement` block.
Both are multi-line. The header's first line names the workflow scope (including
the stage ID or `final` for a staged build) and the review round, dispute
verification or writer operation; indented `backend` and `coordinator` lines
follow with the backend and its source and the coordinator harness
(`coordinator  unknown` when unset). The block starts with the worker name and a
colon, then indented `harness`, `model` and `effort` lines, each with its frozen
value and source. An unset setting reads `harness default (unset)`. Post
the header once per group followed by one block per worker in a `text` fence
immediately before starting the group, including on resume or replacement.
After start, report only runtime-reported mismatches and refusals, one line
each. The attempt summary includes `effective`
only when reported, and `launch_refused: true` when failure was recorded with
no launch effects. The `work` view (in `status --full` and `gate --full`; mutations return compact output) omits each attempt's recorded
`handle`, keeping only the portable `summary`; handoff lists pending and
abandoned attempts and never transfers a runtime handle.

A `batch` runs one start or observe per item in order, each at the revision the
previous one published, and replaces `attempt`/`receipt` in that input. A refused
first item is an ordinary refusal. A later refusal stops the batch with `ok`
true: `batch` holds the published items' outcomes, `failed` names the refused
`item`, `attempt`, `category` and `error`, and `revision` is the one to resume
from with the remaining items. Start items carry only `attempt`. An empty batch,
or a batch on any other execution command, refuses.

| Command | Guard | `execution` input |
| --- | --- | --- |
| `execution-prepare` | `review`/`plan-review` (review groups), `review` (dispute), `record` (reassess), `implement`/`fix` (writer) | `group` (`kind` review, reassess, writer or dispute; `scope`, `round`, `assignments`, writer `operation`, optional `invocation`), `capability`, `session` |
| `execution-start` | the attempt's own guard | `attempt` or `batch` (`[{"attempt"}]`), optional native `capability` and `session` |
| `execution-observe` | own guard, or cross-guard (below) | `attempt` and native `receipt`, or `batch` (`[{"attempt","receipt"}]`), `session` |
| `execution-reply` | own guard | `attempt`, `reply` (`question`, `text` at most 4 KiB) |
| `execution-stop`, `execution-release` | own guard, or cross-guard | `attempt` |

`execution-prepare` checks backend and harness registration, resolves each worker
(see [Execution settings](#execution-settings)), runs the backend's bounded
read-only check before taking the lock (native needs the coordinator
`capability`), derives the group again under the lock and refuses drift. It
freezes a profile `P-<12 hex>` (blob and effective hash), a group (`G-...`, the
preparing guard's public ID, the round's assignments, or a writer assignment) and
one `prepared` attempt (`X-...`) per assignment. The profile is frozen per group
and per invocation, not per round: a later group of the same round, such as a
linked replacement after a handover, may use another harness, model or effort.
Team content (roster, prompts, protocol, reviewed snapshot and assignments) stays
frozen per round, so a changed frozen prompt still refuses start. Review groups bind the
open round's unfinished active assignments (or the listed ones); a reassess group
binds the open delta assignment. An assignment that already has an attempt refuses
unless every earlier attempt was a no-effects refusal; any other redispatch is
`retire` and the linked replacement. A writer group needs authority and no pending
review round, and freezes a writer assignment `W<n>` (operation, checkout and
branch, plan identity and sources, stage, starting snapshot, unrelated edits,
any in-progress merge as `merge` (`commit` from `MERGE_HEAD`, pending integration
target `into`, the uncommitted `paths` the merged side changed plus every
unmerged path, and the unmerged `conflicted` paths; merge paths are never
unrelated edits), required checks, protocol and prompt bytes and hashes, every outstanding blocker
with its reporting assignment's `reviewed_snapshot` and recorded responses, and the
selected advice; never a guard token) with result path
`<records-root>/<work>/inputs/<scope>-W<n>.json`. A new writer after one without
an accepted `completed` result gets the next ID and path, names it as `previous`
and retires it. No writer is
prepared while any attempt is non-terminal, and no reviewer while a writer attempt
is, whichever guard path acquired the guard. A prepare `session` names the
native coordinator session: it is frozen with the capability evidence (refused
`invalid` without a `capability` or when it contradicts the capability's
`session`).

For build review, status exposes `dispute_verifiers` when an open primary has a
current dispute. Each row names its assignment, finding and state, and any
existing attempt and result status. A `dispute` group under the build review
guard accepts optional `scope` and `assignments` (default all new current
disputes). Preparation checks only those slots using the selected backend and
shared execution defaults. It freezes the original finding, grouped duplicates,
reviewed snapshot and exact response with the bundled instructions and a result
path under the work's inputs directory. The assignment ID binds those inputs to
the scope. The worker has read-only instructions for source. SF checks source
integrity through the execution lifecycle, with filesystem access governed by
the harness.

The worker writes one JSON object with `assignment`, `attempt`, `verdict` and
nonblank `evidence`. The verdict is `confirmed`, `disproved` or `inconclusive`
about whether the defect existed at the reviewed snapshot. Observation accepts
the exact bytes only after observed completion and validation. Resume uses any
matching accepted result and reconciles an existing attempt without starting it
again. A changed response has a different assignment and retains the earlier
history. A known capability refusal or a settled attempt without a valid result
leaves the opinion unavailable. An unsettled attempt, or observed source
interference requiring recovery, prevents round opening. A fresh review with no
eligible dispute needs no verifier preparation or capability check.

Preparation returns `group.invocation`. Retain this identity and pass it as
`execution.group.invocation` for every subsequent group of the same explicit
owner invocation, across rounds, stages and writer operations, for native and
external backends. A newly explicit invocation starts a new identity for new
groups; pending groups keep their saved identity and profile.

A plan review or build preparation freezes general and every configured specialist
of that workflow, as `execution-preview` lists them, and, for build invocations, both
writer roles, whatever the mode or the invocation's reviewer flag, since a round opened
later in the invocation may form any team. A subsystem review freezes its selected team.
Later subsets and linked replacements of the same invocation share that profile;
changing a frozen worker's execution values within the invocation still refuses,
while a new invocation's group freezes its own profile. Only the slots being
prepared undergo runtime preflight.

Before start or reply, both backends validate frozen source and binding inputs.
Writer start also requires its original dirty content, branch and HEAD; later
writer edits are expected but plan/binding inputs, branch and HEAD stay fixed.
Reviewers retain their reviewed source; reassessment uses the open delta target.
Native observations retain launch/terminal receipts before returning a stale
block instead of result readiness. Stop and release settlement remain available.
A stale `prepared` attempt never started, so its block names no `next` and
directs retirement into a linked replacement (reviewers) or settlement through
an explicit owner recover before a new writer group (writers).

Lifecycle: `prepared -> start-pending -> running -> completed | failed | stopped`,
with `unknown` for transport uncertainty after a possible launch and `abandoned`
only through `recover`; nothing returns to `prepared`.
An inspected `workers_stopped:true` retirement, interrupted-round closure or
standalone restart settles its covered nonterminal attempts as `stopped`, including
`prepared` and `start-pending`, with the attestation evidence in their history.
It records no launch and does not change terminal attempts or accepted results.
The all-terminal alternative preserves `abandoned` as unknown termination. `release`
(`none`, `pending`, `released`, `unknown`, `unsupported`) and `result` (`pending`,
`accepted`, `rejected`; an accepted writer result adds `writer_status`) are
separate fields, and every transition appends
`{state, at, guard, evidence, call}` to the attempt history.

`execution-start` persists the request identity, start intent and the attempt's
`assignment_blob` first; the worker prompt carries only the
[launch pointer](#native-calls). Native returns one `native-call` start; external performs the call after releasing the
lock, then records the receipt: a launch is `running`, a known refusal `failed`
with `effects: none`, and a timeout, EOF or malformed output `unknown`. A repeated
start returns `blocked` with `next: execution-observe`, never a second launch.
A native receipt for a `prepared` attempt refuses `invalid`: the start intent must
be persisted before making the tool call. A native stop receipt reporting
`stopped`, `completed` or `failed` settles the attempt with that terminal status,
including from `start-pending`. An external receipt naming another backend is
retained as evidence without adopting its handle or terminal observation; an
active launch becomes `unknown` and needs a valid observation or recovery.
A `capability` supplied at start must equal the evidence frozen when the attempt
was prepared (`stale` otherwise; retire and prepare a linked replacement; a
report without `session` takes the frozen one). A start `session` other than the
session frozen at preparation refuses `invalid`; with none frozen, the start
`session` is recorded as the session that received the start action. Both apply
only to native attempts.
`execution-observe` takes the coordinator's native receipt (`attempt`, `purpose`,
`tool`, `handle`, `status` `launched`, `completed`, `failed`, `stopped`, `refused`
or `unknown`, `effective`, bounded `evidence`; once a worker handle is
recorded, a receipt naming another agent, or a `completed`, `failed` or
`stopped` receipt naming none, refuses `invalid`; the handle records the session
that received the start action, and a launch receipt whose observe `session`
differs from it refuses `invalid`; a receipt that would record a
worker handle while no coordinator session is known from observe `session`, the
start or prepare `session` or the capability also refuses `invalid`, so every
native handle names its session), or inspects an external
worker for one wait of at most 30 seconds (by the persisted request identity when no handle
was recorded). A `completed` reviewer attempt under its own guard returns
`result-ready` after validation for JSON reviews, or after the usual freshness
check for Markdown reassessment. Publish with `result`, `plan-result`,
`round-publish` or `reassess` as appropriate. Publication
requires that evidence: `result`, `plan-result`, `reassess` and `plan-reassess`
refuse (`missing`) for an assignment without an execution attempt, naming the way
forward (dispatch it; for an assignment created before execution records, `retire`
and a linked replacement, or finish with the pinned older installation), and
refuse an attempt that is not `completed` under the presenting guard unless it is
a keeping candidate (see result keeping under `recover`), whose result is then
recorded as kept. `result` publishes only a review attempt under its review guard
and `reassess` only a reassessment attempt under its record guard. A completed attempt whose frozen inputs changed before its
result was taken blocks `stale` with no next step, since stop does not apply:
retire a reviewer's assignment into a linked replacement, or prepare a new
writer group. Results accepted earlier stay accepted and replay as before. A writer receives only the launch pointer
`{"attempt":"X-...","assignment_file":"...","result_check":"..."}`: its attempt ID,
the frozen assignment blob and the exact `writer-result-check` command (the
checkout's `.sf/.bin/sf` when `sf.lock` exists there, otherwise `sf`). The
assignment file holds the envelope `{"attempt":...,"result_check":...,"check_context":...,"assignment":{...}}`:
the current check context its checks record and the frozen writer assignment,
which carries the plan's portable review status, answered decisions
and accepted risks. Full handoff evidence stays in records. Writer groups accept
`advice: {"reason":"relevance to this operation","items":[{"origin":"single","id":"R1-A1-F3"}]}`.
When saved structured advisories exist this explicit selection is required; an
empty `items` assigns none. A selection always needs a nonblank reason. Review
and reassess groups reject `advice`. The CLI freezes the selected subset as writer
`advice` and its `advice_reason`, never inferring relevance. Origins are the
active or closed code-review scope, `plan-review`, or `handoff`. Handoff items
also require `excerpt`, an exact quote from `review.evidence` containing the ID
and its attribution; this becomes the assigned item's `excerpt` (its `finding`
contains only the ID). Unknown IDs, blockers, invalid excerpts and duplicate
origin/ID pairs refuse. Selection never mutates review history or blocker gates.
A writer result accounts for every selected advisory exactly once, with no
unassigned entries; equal IDs from different origins remain distinct.

#### Writer plan reading

The writer verifies the exact plan and every frozen binding path and version
before editing. In a staged assignment, the writer matches the supplied stage
to the exact plan. If the active stage, shared sections and applicable
requirements can be located reliably, the writer reads those ranges and
follows dependencies, sequencing, constraints and findings into other
sections as needed. This applies to `assignment.plan.path` even when it also
appears in `assignment.plan.sources`. Read every separate binding document in
full, including the original of an adopted plan at a separate binding path.

Without an active stage, or when boundaries or requirement scope are unclear
or findings or dependencies require it, the writer reads the entire exact
plan. The writer consults applicable owner decisions and approval entries
before editing, and blocks on missing or mismatched inputs or unresolved
authority. Plans use free-form Markdown. The CLI does not infer stage
records from headings. Reviewers retain access to the complete plan and
final review covers the whole feature.

#### Worker checks and result validation

Writer `checks` and reviewer `task.checks` contain the latest saved record per
command matching the examined tree and context, including failures and skips.
A newer failure supersedes an older pass. Dirty writer inputs carry no
committed-tree checks. Writers use the narrowest affected automated check while
iterating, then run every required check on the final tree and context unless
passing evidence matches identical content and context. Rerun checks affected
by later edits. Reviewers independently assess code, coverage
and evidence in their remit, including the whole feature for final review.
Additional or repeated checks need a concrete concern, gap or insufficient
evidence. Workers show failures and summaries while preserving actual exit status
and the diagnostics needed to understand a failure. Writer evidence includes the
decisive output and reports failed and skipped checks as such.

`sf reviewer-result-check --project ROOT --work ID --attempt ATTEMPT [--json]`
reads the JSON review attempt's frozen `result_path` and returns `valid`,
`attempt` and `outcome` on success. The worker receives this command as
`result_check` and runs it before finishing. It refuses `--input`, `--session`,
`--revision`, `--compat` and `--operation`. The check records nothing and accepts only files that are
regular and at most 1 MiB. It validates shape, frozen assignment and context,
findings, and verification evidence using the publication rules, including
earlier response blobs explicitly carried into the current round. Observation
and publication validate the file again. A valid `blocked` or `failed` report
can be recorded as evidence and does not complete the round.

If a completed review has malformed JSON or report shape, observation records
the refusal and returns `blocked` with category `review-result-format`. If the
assignment chain has not used its format replacement, `next` is `retire`
(`plan-retire` for planning) and the action names the assignment. Retiring it
with inspected evidence creates the usual linked assignment in the same round.
The coordinator dispatches it within the active invocation, with the same
frozen context and a format diagnostic. A second format refusal in the chain
returns the diagnostic with no next action, and retirement refuses another
format replacement. Accepted peer reports remain recorded. Stale context,
attribution errors, unsafe or missing files and substantive blockers follow
their ordinary stop rules.

A completed writer's
`{"writer_result":{...}}` file ([input schema](input-v1.schema.json)
`$defs/writer_result`), read only as a regular file of at most 256 KiB, is
validated against the frozen assignment and attempt. `remaining` and `questions`
are arrays of nonblank strings; a blocked or failed writer lists at least one entry:
`accepted` returns `result-ready`, otherwise the result is `rejected`; a writer
result never clears a finding. Unknown fields and wrong types refuse with the
field to correct (for example `checks.evidence must be a JSON string, not array`);
for a type mismatch the diagnostics `error_template` names that field and JSON
kind, and no field value is recorded.

`sf writer-result-check --project ROOT --work ID --attempt ATTEMPT [--json]` is a
read-only inspection a running writer uses before finishing. It applies the same
file checks and validation against the attempt's frozen assignment that
observation applies, and reports `valid`, `attempt` and the writer `status`, or
refuses with the same message. For a `completed` result it also refuses any check
whose `tree` is not the checkout's candidate tree or whose `context` is not the
current check context, naming both expected values. The candidate tree is HEAD
plus every current non-ignored change outside the records root and the
assignment's `unrelated_edits`, computed in a temporary index; `writer-publish`
later requires each check to name the committed tree. Like
`reviewer-result-check`, it refuses `--input`, `--session`, `--revision`,
`--compat` and `--operation`, and records nothing, so observation still
validates the final file. `--attempt` is required here and refused on every other command. Under an `implement` or `fix` guard (outside plan
review), `snapshot` refuses while any writer attempt is non-terminal and needs an
accepted writer result prepared under that guard, unless it is an `inspected`
adoption with evidence; `response` needs an accepted fixer result under that
guard. The latest writer attempt of the scope under that guard decides, and only
a result whose writer `status` is `completed` counts: the attempt records it as
`writer_status` and stores the exact validated bytes as the attempt’s immutable
`writer_result` blob before acceptance. Loading validates that reference; retries
and stage archival retain it even if the scratch result changes or disappears. A valid `blocked` or `failed` result, or a writer stopped
without an accepted result, is kept as evidence without unlocking progress and
supersedes earlier completed results under the guard. A `record` guard's `inspected` snapshot also
refuses while any writer attempt is non-terminal. Effective settings that differ from an explicit
request block result acceptance and ask for `execution-stop`. `execution-reply`
keeps the reply intent, so a reply whose delivery is uncertain can only be sent
again with the same text; an external attempt with no recorded worker handle
returns `blocked` `no-handle` with `next: execution-observe` and keeps no
intent. A stop request leaves the attempt `running` until a stop
is confirmed. `execution-release` applies only to terminal attempts and never
cleans up worktrees, branches or records.

Lock contention after an external call while the same guard still owns the work
is waited out for up to the call timeout; if the records stay locked, the command
refuses `busy`, publishes nothing, writes no late receipt and `execution-observe`
reconciles the attempt later.
If guard ownership changes during an external call, the result is not published:
the old owner writes it once to `<records-root>/<work>/receipts/<attempt>/<call>.json`
(temporary file, then a link that never replaces an existing file). Observe, stop,
release and recovery read every such file first and adopt its runtime identity,
recording the call ID so nothing is adopted twice. A receipt reconciled after
another call already settled the attempt is kept with a `<purpose>-after-terminal`
history note; terminal states never move. Entries that are not regular
`C-<random>.json` files naming that attempt and call refuse with a diagnostic
naming the path. Observe, stop and release also accept an attempt prepared under
another (necessarily revoked or released) guard, under a `record` guard or the
attempt kind's own guard: such calls are transport-only, never return
`question` and return `result-ready` only for a completed reviewer whose result
can still be kept (see `recover`), leave the attempt's `guard` unchanged and do
not block that guard's `no_dispatch` release. Start and reply refuse them.

### Execution recovery

`recover` (item 13 of the workflow rules) settles, after fencing ownership,
every non-terminal attempt of the work that qualifies. An
attempt qualifies when it has no recorded worker handle (after late receipts and,
for an external backend, inspection by request identity), its native handle
was recorded with a session other than the recovering coordinator's bridge
session (a handle without a recorded session never qualifies), its backend
is not registered, or a bounded read-only preflight and inspection of its external
backend reports the runtime unavailable (a timeout or failure to reach it counts),
the caller or workspace mismatched, or the worker missing. The inspection runs
outside the checkout lock, writes no
transport checkpoint, consumes or acknowledges no message, replays no launch and
stops nothing. A refusal from a reachable runtime (identity, contract or coverage)
does not qualify, nor does a reachable worker the backend reports `unknown`; only
an explicit `missing` establishes absence. Late receipts are read again before
publication; one that brings a worker handle withdraws a `no-handle`
qualification, and an attempt that changed meanwhile is not abandoned. A reachable
worker, and a native worker of the recovering session, is listed in `remaining`.
Each abandonment records the criterion, evidence, owner provenance, the inspected
source snapshot and the status of the attempt's result path; the `warning` names
every abandoned attempt, which may still be running.

### Native calls

The native backend never launches anything: start, stop, reply and a
tool-mode wait return the exact call built by the harness's encoder from frozen
records (the assignment, resolved target, capability evidence, recorded handle
and retained reply text). Arguments are at most 512 KiB and carry only the
selected role and its launch pointer, never the assignment itself, the
configuration, other prompts, peers' reports or a guard token. An encoder
refusal returns `blocked` (`unsupported`) and changes nothing. Known environment
overrides are read again at each call, so `CLAUDE_CODE_SUBAGENT_MODEL_FORCE=1`
or `CLAUDE_CODE_EFFORT_LEVEL` appearing after preparation and defeating an
explicit setting refuses the start.

Every worker, native or external, receives a launch pointer instead of its
assignment:
`{"attempt":"X-...","assignment_file":"<absolute blob path>","result_check":"<command or empty>"}`.
At the first start, SF stores the frozen assignment (the reviewer, reassessment
or dispute assignment record, or the writer's
`{"attempt","result_check","check_context","assignment"}` envelope) as a
content-addressed blob under the records root and records its hash as the
attempt's `assignment_blob`; any later launch of the same attempt names the
same blob. `result_check` repeats the assignment's own command and is empty for
dispute verifiers and reassessments. The worker reads `assignment_file` first and
treats its content as its assignment. Loading the work hash-checks the blob like
every other recorded blob, so a missing or altered assignment file refuses every
command of the work, like other corruption (exit 7), without repair. Preserve
and inspect the damaged file; only the exact original bytes, whose SHA-256 is
the file name, restore the work. The coordinator relays the pointer exactly and
never opens the file.

| Harness, `variant` | Start | Wait (`tools.wait`) | Stop | Reply |
| --- | --- | --- | --- | --- |
| Claude Code `claude-code-agent-1` (tool `Agent`) | `description` (worker label), `prompt`, `subagent_type`, `model` and `effort` only when explicit, `run_in_background` (`true` for `notification`, `false` for `foreground`) when reported | `foreground`, or `notification` only when `run_in_background` is reported; mode `tool` is refused | `TaskStop` `{"task_id":<handle>}` | `SendMessage` `{"to":<handle>,"message":<text>}` |
| Codex `codex-multi-agent-2` (tool `spawn_agent`) | `task_name` (worker label encoded as lowercase words joined by underscores and followed by the attempt's first 16 hex digits), `message`, `agent_type`, `fork_turns:"none"`, `model` and `reasoning_effort` only when explicit | `wait_agent` `{"timeout_ms":30000}`, or `notification` | `interrupt_agent` `{"target":<handle>}` | `send_message` `{"target":<handle>,"message":<text>}` |

SF derives the worker label from the assignment. It includes the workflow and
role or reviewer ID, plus the round and stage or final scope when applicable.
For example, `Build review · security · R1 · Stage 2` becomes
`build_review_security_r1_stage_2_<attempt prefix>` in Codex.

Start needs `fresh_context:true` and the tool's required parameters
(`description`, `prompt`, `subagent_type`; `task_name`, `message`, `fork_turns`
and, for fixed roles, `agent_type`). Claude Code takes only the model aliases
`sonnet`, `opus`, `haiku` and `fable`; a full model ID refuses (an Orca top-level
launch can take a runtime model ID). An explicit model or effort whose parameter
is not reported refuses; unset values are omitted, so Claude Code applies its own
default chain and Codex inherits the coordinator's settings. Codex variant
`codex-multi-agent-1` refuses: its spawn fields and fresh-context control are not
pinned. Neither variant has a native release tool, so `tools.release` is refused
and `execution-release` settles `unsupported`. Stop and reply need the recorded
worker handle (`blocked` before the launch receipt) and a reported tool with
`loaded:true`; load a deferred tool before preparing. The capability is frozen
at preparation, so for an attempt prepared without the loaded tool that action
is `blocked` `unsupported`; only later preparations can report it. A stop call is only a
request: the attempt stays `running` until a `stopped` receipt.

Workers use the fixed role agent type of their logical role
(`sf-plan-general`, `sf-plan-specialist`, `sf-code-general`,
`sf-code-specialist`, `sf-code-implementer`, `sf-code-fixer`,
`sf-code-dispute-verifier`,
`sf-review-general`, `sf-review-specialist`; `sf_*` for Codex). With
`fixed_roles:false` the call instead names the general-purpose agent
(`general-purpose`; Codex omits `agent_type`) and its prompt is the exact
bundled role body of this harness's definition (Markdown after the front matter,
or `developer_instructions`), the logical role ID with a sentence telling the
worker to read `assignment_file` first, then the launch pointer, with the same
settings and fresh context. This local-development path is not a
fallback: preparing it for a worker whose logical role already had a native
attempt in the scope refused under the fixed roles refuses `conflict`, whatever
its round or assignment, including a retired assignment's linked replacement.

## Plan review, stages and handoff

Plan review reuses the rounds, results, responses, dispositions, verification and
budget of the scope model; it adds no second state engine. Establish with
`review.status` `requested` to create persistent plan-review records. Review can
also be requested later on the same work: under a `record` guard, call `plan` with
`review:{"status":"requested"}`, the saved `plan` path, all existing binding
`sources` and unchanged `stages`. Omit `plan_content` to read the saved plan.
Unchanged plan bytes, bindings and stages preserve its identity and any build request;
requested review now gates implementation until a current pass. From a record
guard with no prepared attempts, use one `guard-acquire` for `plan-review` with
the same session. Repeating the request preserves existing review records and budget;
requested review cannot return to `never-requested`. Their
actions are `plan-round`, `plan-result`, `plan-response`, `plan-disposition`,
`plan-extension`, `plan-interrupt`, `plan-close-interrupted`, `plan-cancel-round`,
`plan-retire`, `plan-snapshot`, `plan-reassess-open` and `plan-reassess`, run under
guards acquired with operation `plan-review` (rounds and results) or `plan-fix`
(responses). `plan-reassess-open` and `plan-reassess` run under a `record` guard.
`plan-cancel-round` also accepts a `record` guard. They need no
implementation authority.

`plan-round` resolves the selected team itself (see Plan reviewers and Reviewer selection) and validates every
prompt before it publishes anything; a failure records no round, assignment or
artifact. Both review types reject the obsolete `roles` input. The compact
response lists pending assignments in `data.assignments`. Each frozen assignment
(shown under `data.plan_review.assignments` in `status --full`) separates the mandatory protocol
(`role.protocol`), the selected assessment prompt (`role.instructions`), the origin
and `role.source_dir` for relative links, and the task context (`task`: plan path
and identity, binding sources). The protocol and bundled defaults are written from
the executable's embedded bytes, and repository prompts from the bytes read, as
immutable artifacts under the records root; `role.source` and `role.source_dir`
name the repository file and its directory for relative links. Each file is read
once for validation, hashing and retention. Only the prompt and the protocol are
frozen; no other linked document is crawled or frozen. Each plan-review round freezes this selection (IDs,
kinds, origins, sources, content hashes and each repository prompt's `source_dir`) with the exact plan identity and an inspected snapshot: HEAD plus the exact content of
uncommitted and untracked files, excluding the plan, its binding sources, the selected configuration file,
the reviewer prompt files (and the in-project files their symlinks resolve to) and the records root. Changed inspected code refuses `plan-advance` until `plan-snapshot`
and a new round, or until `plan-reassess`; it does not revoke a build request for an unchanged plan.
A commit that changes only the plan file, its `.lock` sidecar, binding sources
or approvals files changes no inspected code and leaves the snapshot current,
for example committing an unchanged brief after review. Binding sources and the
plan must still match the plan identity's fingerprints, so committing an edited
brief refuses through the plan identity instead. A commit that also changes any
other file is stale.

A change to the selection (a changed `[plan.general].prompt` file or path, an edited
frozen prompt, a prompt symlink retargeted to another directory (its relative links
then resolve elsewhere, even for identical bytes; this covers every reviewer in
the round's full selection, including one a narrowed build verification round did
not assign), a specialist added, removed or
pointed at another file, or a different
bundled default after an executable upgrade) makes the open round stale: results,
`plan-advance` and `plan-reassess-open` refuse it. Comments, `review_rounds` and
unrelated configuration are not part of the comparison. The selected configuration and reviewer
prompt files are excluded from the inspected snapshot, so such an edit is never a
code change and can never be carried by a reassessment. Once the round is complete, a
`plan-review` guard can still be acquired, and the next `plan-round` resolves the
team again; because the roster differs it needs owner provenance of kind
`team-change`, and the active roster is never changed automatically. The same
applies to implementation review rounds, including transitions between stages. Build
prompts and configuration are source: changes also require a clean current snapshot
and applicable current checks.

After a completed plan round, `plan-fix` ownership and `plan-response` do not
require the previous team's configuration to remain current: findings remain
attributed to that frozen team, and opening the next changed team still requires
owner agreement. Code and binding-source freshness remain required. There is no
need to move or restore configuration files to record these responses.
A round that is still waiting for results
stays blocked until the original selection is restored. A removed specialist's
outstanding blocker still needs its responsible role: the owner-agreed replacement is
named in `round` or `plan-round` input `replacements:{"<new role>":"<removed role>"}` (only with
`team-change` provenance, only for a role of the resolved team replacing a removed
one), or the owner accepts the risk. The CLI carries a recorded replacement into
later rounds while the replacing role stays in the team, so those rounds need no
`replacements` and no new owner agreement. Budgets and exact-plan authority are
unchanged.

Reassessment avoids a full new round when code moved (for example, unrelated work
merged or a reviewed change was committed) after a complete round with no unresolved
blocking finding. Fixed findings with responsible-role verification qualify, as do
withdrawn or explicitly risk-accepted findings. A response alone does not qualify.
The coordinator runs `plan-reassess-open` before dispatching the
reassessing reviewer. It requires an unchanged plan context and binding inputs,
no unresolved blockers, and a complete round whose frozen
selection still equals the repository's current selection and whose inspected code
changed. It returns a delta assignment summary (`R<n>-D<k>`) as
`data.reassessing`. The frozen assignment, under `data.plan_review.reassessing`
in `status --full`, includes the protocol, selected general prompt and the task with the `from` and `to` snapshots and references to earlier verified
findings in `delta.verified`, the source directory and a `result_path`. Each
reference carries `finding` (`id`, `location`, `problem`), `role`, `assignment`,
`response` (`blob`, `path`) and `verification` (`outcome`, `evidence`). When a
delta might affect a resolution, read the response JSON at `response.path` for
its text. The reviewer writes a plain Markdown report there; the coordinator
passes `reassessment:{"assignment":<id>}` to `plan-reassess`, so it never assembles
the reassessment prompt. The CLI takes the reviewer from the assignment, hashes the
report and records a carry on the round (`from`, `to`, assignment, reviewer, report
blob) only if the frozen report is a bounded regular file in the work's inputs
directory and begins with the verdict marker `Unaffected:` (after leading
whitespace; a bare leading word such as `Unaffected files` does not count), the inspected code
still equals the assignment's `to`, and the selection and frozen content are
unchanged. The round then counts as current for the new snapshot, preserves original verified resolutions
without rewriting responses or reports, spends no budget, and a later change
needs another carry chained from the last. A new `plan-reassess-open`,
`plan-snapshot` or `plan-round` supersedes an open assignment, and its report is
refused as stale. `plan-reassess` also refuses an incomplete or closed round, a round
with an unresolved blocking finding, changed plan context or binding inputs,
an unknown or foreign assignment, and a guard other than
`record`. Recovery carries an `Unaffected:` report under the same checks
and preserves other reports at the frozen path for coordinator inspection. When
a remaining reassessment completes across guards, observe reports `result-ready`
with that assignment and path. Inspect it before opening another reassessment.
When the reviewer finds the plan conclusions or earlier verifications affected, use
`plan-snapshot` and a new complete round. The general reviewer assesses the delta's
impact on the supplied verification evidence; it does not replace the responsible
roles' verification. Status offers reassessment only when the same mechanical
eligibility check succeeds.
A revision of the Markdown can use a focused round when the latest complete
round has full-team coverage and the same binding inputs, plan path, inspected
snapshot, frozen reviewer selection and outline-only stages. Other stage changes
(a split, merge, addition, reorder or new goal) may differ: reviewers see stages
only through the Markdown, so the general reviewer judges them from the Markdown
difference. Detailing an outline stage, or a stage change with unchanged
Markdown, gets a full round. The CLI assigns the
general reviewer and the responsible roles for unresolved blockers. Their
`task.plan_delta.previous_plan` points to the previous reviewed Markdown in the
artifact store. The general assignment also receives `task.plan_delta.verified`
with references in the same shape as `delta.verified`. The finding ID selects the
previously verified blocker and the response hash identifies the exact response
a carry can preserve. See the [upgrade note](state-format.md#upgrading-saved-re-check-entries)
for saved work with older entries. Only the general reviewer's substantive result must supply
`result.plan_delta`: `carry` extends coverage of the prior round to the revised
plan, or `full` requires a full-team review. The latter preserves findings and
verifications recorded for the revised plan and consumes no review-round budget.
The general reviewer requests `full` when a shared requirement or assumption
changed, earlier coverage may be affected, or the diff's impact is uncertain.
Changed binding inputs, code, outline-only stages or reviewer selection require a
full round. A focused pass still applies to the exact revised identity and
requires all original blockers to be resolved.

A `plan-snapshot` with no plan revision after a recorded pass also revokes the
currency of the requested pass when an earlier round had a blocker that was
answered: the answer was given on the previous snapshot, so the original needs a
fresh response and a new complete round that verifies it. The pass history is kept
and the state is recoverable; it fails closed rather than judging whether the code
change matters.

Before `plan-round` publishes assignments or artifacts, every blocking primary
assigned for verification must have a response on the current inspected snapshot.
A missing or stale response refuses with the affected finding IDs; refresh it
before dispatch. After a code change or commit, use `plan-snapshot` under a
`record` guard, then `plan-response` under `plan-fix` ownership before opening the
round. Copy the complete snapshot from the mutation's `data.plan_review.snapshot`
or status's `data.work.plan_review.snapshot`, including any `dirty` and
`policy` fingerprints.
These checks retain findings, reports and completed-round budget on refusal.

The budget is `plan.review_rounds` completed rounds (default three), persisted through plan revisions and stage
detailing; `plan-extension` needs owner provenance.

14. `plan-advance`, under a `record` guard, records a current pass for the exact plan
    identity only when the plan-review team round is complete and current and every
    original blocker has a verified response, withdrawal or owner risk acceptance.
    Requested review is a gate for implement and fix: it requires a pass for the
    current identity, not just a build request. The pass counts only while it is the
    latest recorded pass and no original plan-review blocker is outstanding, so
    reverting a revised plan to earlier bytes does not revive an older pass. Revising
    the plan (`plan`, or `detail` after a stage passes) changes the identity and
    invalidates the pass. Never-requested review stays visibly unreviewed and
    revising it does not request review. A round that passes but is not yet recorded
    reports `plan-review-passed` with next `plan-advance`, in single and staged work.
    Plan-review status prefixes its states with `plan-` (for example
    `plan-in-review`) and names plan commands: `plan-review`, `plan-fix`,
    `plan-close-interrupted` and `owner-plan-extension`.
15. `establish`/`plan`/`detail` accept `stages`: ordered `{name, goal, detail}`, plus
    optional `reviewers` (configured build specialist IDs, frozen once the stage
    passes; revising the active stage's `reviewers` discards an auto-mode scope's
    saved team, so its next round forms the revised team as a team change), with
    detail `outline` or `detailed`. Scopes are `stage-01`, `stage-02`, ... and `final`.
    Size each stage for one focused implementation pass and independent review.
    Use a flat ordered list and detail predictable stages up front. Outline stages
    whose detail depends on earlier results. Owner provenance for staged work has
    scope `staged`. The stage list is part of the plan identity. An outline stage
    cannot be implemented, fixed or advanced into.
    After execution begins the stage count, order, names and goals are frozen and a
    detailed stage cannot return to outline.
16. `advance`, under a `record` guard, closes the passed active scope into `closed`
    (rounds, responses, dispositions, checks and the built plan identity) and opens
    the next detailed stage covered by the current build request with fresh rounds, checks and budget,
    comparing from the closed scope's head; after the last stage it opens `final`,
    which compares from the original baseline. The refused cases keep state unchanged.
    A passing stage reports state `stage-complete` (next `advance`); only a passing
    single or final scope reports `complete`.
17. `detail` revises the plan to detail later stages once the active scope has passed.
    It records that pass so the new plan hash does not make the stage's evidence look
    stale, and needs (if requested) a current plan-review pass and a new build request
    before `advance`. The recorded pass holds while the stage's code is unchanged and
    no round was opened after it, so `detail` can be repeated while plan review of the
    revision iterates. A round opened after the pass reviews the revised plan and must
    pass the ordinary completion gate, so its blockers are never dropped by `advance`.
18. `handoff` (read-only) returns `markdown` and `plan_review` with `--json`, and prints
    the Markdown alone as text. `plan_review` (null without a plan) holds the review
    `status` and, for requested review, `review_state`, `review_next`,
    `review_reason`, `outstanding`, `remaining_rounds`, `current_pass`,
    `completed_rounds`, `budget`, `missing_reports`, `team`, any `reassessments`,
    and the open round's `assignments` and any `reassessing` assignment as `id`,
    `role` and `round` only. The Markdown holds exact plan and binding
    fingerprints, stage detail, owner provenance, review status, outstanding
    blockers with attribution and responses, structured plan advisories, missing reports, accepted risks and the
    remaining budget. Each accepted risk shows its scope, the original finding's role,
    location, problem and consequence, and the owner provenance (kind, target, scope,
    recorder, date, request); answered decisions show the same provenance. A receiving coordinator maps it to an attested status at
    `establish`; it cannot claim a pass the handoff does not show. The advisory section
    retains each non-blocking finding's ID, reviewer, assignment, round, original plan
    identity, review context, location, problem, consequence, evidence and any response.
    Earlier, retired and interrupted review advice remains labelled with its original
    context, not asserted applicable to the current plan. Advisories do not affect
    pass gates. Suggestions only in report prose are not extracted automatically;
    reviewers must record actionable suggestions as structured non-blocking findings.
    When establishing from a portable handoff, retain advisory text and attribution in
    `review.evidence`, not `review.outstanding` (which lists blocking obligations).
    The build skill assigns only relevant advisories to writers, retaining full
    evidence here. Accepted writer results retain addressed/deferred/declined
    dispositions; normal reports show changed/relevant advice and link to history.
    These dispositions are not blocker closures or a new gate.
    Its Execution section lists each plan-review and build stage round's groups
    (`Round execution profiles`): group, profile ID, backend, harness and each
    assignment's requested model and effort, marking a round with more than one
    harness `mixed harness`. `status --full` carries the same view as `round_profiles`.
19. `findings [--open | --finding ID|SCOPE/ID ...]` (read-only; no guard, compat or writes)
    lists every review finding of the work and prints its Markdown alone as text;
    `--json` returns `markdown`, `sections` and `advice`. The default stays the
    complete list. `--open` keeps only the live sections and, in them, blocking
    findings whose status is not `withdrawn`, `risk accepted`, `verified` or
    `verified; carried by the next verification round`, plus reviewers with a
    missing or unfinished report; each kept finding has the same fields as in the
    complete list, and `advice` is empty. `--finding ID` (repeatable) keeps exactly
    those findings in the live sections, and `--finding SCOPE/ID` (for example
    `stage-01/R1-A1-F1`, with `plan-review`, `single`, a stage, `final` or
    `review` as the section's `scope`) keeps that finding in exactly that
    section, live or history. Finding IDs restart in every scope, so an
    unqualified ID never reaches history. Each kept finding gains `consequence`
    and `evidence`, the Markdown prints the full latest response, and `advice`
    is limited to the dispositions of the kept findings by origin and ID. Both selections omit section `profiles` and
    `kept`, and the Markdown names the selection. A selector that matches no finding
    (including an unqualified ID found only in history) refuses with exit 2 and
    names it, as does a malformed selector; `--open` with `--finding`, or either on another command, refuses
    with exit 2. `advice` lists the latest accepted writer
    disposition per origin/ID with its reason, assignment, attempt and immutable
    result `blob`; earlier dispositions remain in those saved result blobs. A
    later explicit assignment may reconsider a deferred/declined advisory. Missing
    result artifacts fail inspection rather than silently losing dispositions.
    The Markdown remains the complete finding list; its advisory response status
    describes review responses, not these writer dispositions. Sections, in order: `plan-review` (absent for standalone
    review; `never-requested` or `attested` with the external status when it has no
    records), each `closed` scope in record order, then the active scope (`review` for
    standalone work). A section with no round is `not-started` ("review not started");
    an open incomplete latest round sets `in_progress`, an interrupted one
    `interrupted`. Within a section, reviewers appear by role ID, general first, then in
    first-appearance order; each lists its findings across all rounds in round order.
    A reviewer whose active latest-round assignment has no result shows "report
    missing (round N)", a blocked or failed one "report blocked|failed (round N)", and
    one that reported without findings "no findings". Each finding is one line: ID,
    `advisory` label, round, retired-attempt and interrupted-round labels, `duplicate
    of` its original, location, problem, status and the first sentence of the latest
    response (up to sentence-ending punctuation followed by whitespace, or the first
    line; whitespace collapsed; at most 160 characters with an ellipsis).

    Live sections are the active scope and plan review without a current pass; closed
    scopes and passed plan review are history. Markdown headings label history
    `(history)` and live plan review `(under review)`; the active scope's heading ends
    in `, current` and, like standalone review, carries no label, since either may
    already have passed and the list never decides a pass. A blocking status uses only its own
    section's rounds, responses and dispositions, in this precedence: `withdrawn` or
    `risk accepted`; `verified` (live: the completion gate's verification rule,
    including the current round's context unless the scope passed before a plan
    revision detailed a later stage; history: a verification of the latest response);
    `verified; carried by the next verification round` (live: a build blocker
    verified at the snapshot the latest complete coverage reached, which the next
    verification round carries without reassigning it);
    `verified earlier, needs re-verification` (live: a verification of the latest
    response the gate no longer counts after a new snapshot or plan revision);
    `awaiting owner decision` (live only: the finding's `decision` text has no answered
    decision of exactly that question, or an unanswered decision's question names the
    ID on identifier boundaries); `unresolved` (the latest verification of the latest
    response); `awaiting verification` (a response, no verification); `open`. Decisions
    carry no scope: when a question names an ID open in two live sections, both show
    `awaiting owner decision` with a `note` that it may refer to the other section.
    Advisories show `response recorded` or `no response`. Markdown tags pre-existing
    findings `pre-existing` and appends a pre-existing blocker's requirement. JSON findings carry `id`,
    `blocking`, `location`, `problem`, `duplicate_of`, `decision`, `pre_existing`,
    `requirement`, `round`,
    `assignment`, `role_kind`, `retired`, `interrupted`, `status`, `note`, `summary`,
    the full `response` (text, snapshot and blob) and, with `--finding`,
    `consequence` and `evidence`; reviewers carry `role`, `kind`,
    `reported`, `missing_round`, `unfinished` and `unfinished_round`. Statuses are
    descriptive; the gates stay authoritative and the list grants no pass.
    Each section with execution records carries `profiles`, the round groups of
    its scope as in `status --full` `round_profiles`, and the Markdown prints one
    `Execution:` line per round, marking a `mixed harness` round.
20. `reviewer-stats --project ROOT [--config FILE]` (read-only; no guard, compat,
    `--work` or writes) reads every work under the records root and counts reviewer
    findings by workflow (`plan`, `build`, `review`), role and exact instructions
    version (`prompt`, the role's instructions blob). It covers the plan review,
    closed stage scopes and the current scope. Each row reports `works`, `reports`
    (published results), `verification_assignments`, `blocking`, `advice`,
    `pre_existing` and `duplicates` (grouped under another primary), and the
    `outcomes` of the remaining blockers: `fixed` or `disputed` (the reporting role
    verified a `change` or `dispute` response), `withdrawn`, `risk_accepted`,
    `unknown_kind` (verified after a response saved without a kind) and `open`.
    Cancelled rounds contribute their accepted reports and findings. Their
    verifications do not count toward blocker outcomes.
    `harnesses` attributes each report, with its `blocking` and `advice` counts,
    to the harness of the attempt whose result was accepted (`unknown` when no
    attempt records one), so a mixed round splits across entries.
    Directories without work records are ignored; unreadable work is listed in
    `skipped` with a reason. Counts describe saved records and grant nothing.

## Skill recovery commands

`sf-plan recover`, `sf-build recover` and `sf-review recover <work>` treat the
invocation itself as explicit authority to inspect and immediately release
ownership, without a worker-stop confirmation prompt (the
owner-authorized contract (`docs/plan-review-recovery.md` in the source repository)). Each makes one
`sf recover` call (workflow rule 13), for every scope and guard operation and
also with no active guard; it keeps finished reviewer reports, replaces unfinished
slots, and reports remaining attempts for later observe and stop. Ambiguous work,
corrupt state and conflicting bindings still refuse. Unknown worker termination
and dirty source do not block recovery. All stop without dispatch, source replay,
plan acceptance or a fabricated pass. See [shared recovery](../shared/recover.md).

## Local integration bookkeeping

The skill entry point is `sf-build integrate --into <local-branch>`. CLI commands
below only record and verify facts; they never merge, switch checkouts, execute
checks, dispatch reviewers or infer permission from a pass. Each mutation uses
compatibility 1, a record guard, expected revision and stdin JSON as usual.

- `integrate-open`: `{"into":"main","expected_target":"<full inspected target commit>","owner":{"kind":"merge","target":"refs/heads/main","scope":"single","recorder":"coordinator","request":"owner's explicit integrate invocation"}}`.
  Requires a current plan-backed whole-feature pass and build request. Binds the
  request to the current named source branch, exact plan and local target. For
  staged work owner scope is `staged`. Pins `expected_target` (it must equal the
  target now) as `target_head` and retains the passed snapshot as `reviewed`. When
  the target is not an ancestor of the source, appends to `merges` Git's automatic
  merge from `git merge-tree --write-tree`: `base` (the source head), `target`,
  `tree` and sorted `conflicts` (empty when clean). Exit status other than clean
  or conflicted, an unsupported Git or malformed output refuses; an inspection
  failure is never a clean merge. Same pending target with no, the same, or the
  prepared candidate's `expected_target` reuses its preparation; a different one
  is the owner's new request after target movement and pins anew, building on a
  committed clean merge without a reset. Another target refuses. A new plan needs
  its own build request, whole-feature pass and explicit integration request
  before replacing old-plan permission. A completed same-candidate retry retains
  its receipt. Recording dates are CLI-derived.
- `integrate-ready`: `{"expected_target":"<pinned target commit>"}`.
  Requires the target to equal both the supplied and pinned commit (a moved target
  needs another explicit `integrate-open`) and to be included in the candidate,
  plus unchanged plan, bindings, role instructions and source branch, a clean
  source and no unfinished Git operation. The candidate is either the recorded
  snapshot with its ordinary current whole-feature checks, reports and cleared
  blockers, or a clean candidate: a chain of merge commits whose parents are
  exactly each merge's `base` then `target` and whose trees equal the computed
  `tree`, starting at `reviewed` while the recorded snapshot is still `reviewed`.
  A clean candidate reuses the reviewed pass; the original checks and reports stay
  attributed to the tree they examined and no evidence is created for the merged
  tree. Freezes `candidate` and `approval`: `reused`; `conflict-review` when the
  new snapshot's coverage chain includes the focused `integration` round from
  `reviewed`; or `re-review` when only ordinary review covers changes since
  `reviewed`. Never adds a review round or resets findings/budget. When the source
  moved past an unprepared pin's `base` by ordinary commits without containing its
  target, preparation refuses and a repeated `integrate-open` for the same target
  re-pins it from the current passed snapshot instead of retrying the stale pin. A candidate already published must be recorded, not
  re-prepared.
- `gate --operation integrate --json`: read-only prepublication check of prepared
  candidate, current full-team pass (or its clean reuse), build and merge
  authority, exact target, and existing target worktree safety. Rejects
  staged or modified tracked files, untracked file collisions, locked or active
  target checkouts, and unfinished Git operations. Symbolic local targets are
  unsupported. Ordinary gates (`complete`, `fix`, `review`)
  still match the recorded snapshot, so a clean merge commit is not a reviewed
  snapshot for them; `fix` refuses with exhausted budget while a conflicted merge
  awaits resolution.
- `integrate-record`: `{}`. Confirms target equals the exact prepared candidate
  while the source/plan/pass still match, then sets `integrated`. Repeat recording
  is harmless and does not move refs. A moved source or target refuses; this is
  never permission to merge later changes. If Git succeeded but publication of
  this record failed, retry only records the saved result.

Status exposes `integration` (`path` `included`, `clean` or `conflict`,
`reviewed`, `pinned_target`, `merge_tree`, `conflicts`, `candidate`, `approval`,
`integrated`). A clean candidate reports state `complete` with next `integrate`
(then `stop` once recorded) and says no new checks or reviews ran; a passed
reviewed snapshot with a pending clean merge reports next `integrate` naming the
tree to commit; a pending conflict reports `fix` (or `owner-extension` when the
budget is exhausted); a passed snapshot that moved past a stale pin reports next
`integrate` to re-pin. Round opening makes a focused integration round only for
the exact resolution merge commit of the pending pin (parents its base then the
pinned target, recorded directly after the reviewed snapshot). Until that round
covers it, round opening refuses any other recorded snapshot that contains the
pinned target, such as a resolution merge followed by another commit; a recorded
snapshot without the target gets ordinary (verification) review, as do later
edits after the focused round. A focused round counts only for snapshots that
contain the resolution it reviewed: after backing a resolution out to the
reviewed snapshot, a different resolution gets its own focused round, and
`integrate-ready` reports `conflict-review` only on that basis. The plan handoff
has an Integration section.

The skill fast-forwards an inactive existing target worktree with a clean index
and tracked files, or uses compare-and-swap `update-ref` when the target is not
checked out. The CLI compares the candidate's changed paths with untracked paths
during preparation and again in the publication gate. The skill passes
`--no-overwrite-ignore` at publication so Git also refuses conflicts with ignored
files. Unrelated untracked files remain in place. Inventory and ownership
inspection detect interference but do not lock out arbitrary external
Git commands. Automatic target update/review/fix reasoning remains in the lazily
loaded integration procedure, not in the CLI. Accepted risks and advisory reports
remain part of the existing work record and final owner-facing report.

## Standalone review

`sf review-reviewers --project ROOT [--reviewers id,id | --reviewers auto[,id,...] | --reviewers configured | --general-only]`
inspects the independent team. The default is general plus every specialist in
`[review.reviewers.<id>]` without `opt_in = true`. Set `[review.general].prompt`
to replace the bundled general prompt. Selection is transient. The subsystem input to `establish`
records a description, paths, context, exclusions and optional reviewers (an
empty array means general only) or, in auto mode, `selection` with the
coordinator's choice (see [Automatic specialist selection](#automatic-specialist-selection)). Optional `prior_plan_review` preserves supplied
plan-review status and evidence without asserting that it applies to the generated
document. It requires `review_only: true` and captures
HEAD and working-tree content, including uncommitted files. `review-export`
publishes a content-addressed Markdown report under the configured records root.
The output records findings, coverage, decisions and the round's execution groups
(profile, harness and assignments, marking a `mixed harness` round). Accepted
reports and findings from cancelled rounds appear as attributed history, and
their outstanding findings and decisions remain visible after a new round.
A finding decision requires an answered recorded decision with exactly the same
question text, and any unanswered recorded decision prevents a ready handoff.
Duplicate references resolve against every exported finding. The export refuses
a current-round reference that is missing or self-referential; such a reference
in a cancelled round is marked unresolved, and its finding stays its own
original obligation. Coverage comes from the current assessment. The export grants no build or merge
authority. `findings` lists rounds by reviewer with their statuses. Inspect
current source when consuming the document as an external plan. This action
leaves independent review of that remediation plan unrequested.

`review-restart`, under a record guard with inspected:true, evidence and a valid
`subsystem`, records a new standalone assessment after a changed identity: it
captures the current source, scope and team, closes the old round and requires a
new full selected-team round, preserving findings, reports, responses and budget.
It needs workers_stopped or, when execution attempts are recorded, the
CLI-computed fact that every attempt of the work is terminal, including
`abandoned` (at least one recorded), and every unfinished assignment in the current round has an execution attempt; a live, unknown, or ungrouped unfinished assignment requires worker-stop evidence.
After owner cancellation of the current round, the CLI only needs to confirm
that every recorded attempt of the work is terminal. This includes an empty
attempt list, and undispatched assignments in the cancelled round can stay
undispatched.

### Local Orca transport

The registered `orca` backend supports local CLI/runtime **1.4.258 exactly**,
with the inspected retained-history contract. Other versions refuse before
launch. It needs a recognized live caller in the exact canonical current
workspace; it never opens/restarts Orca, pairs a server, creates a worktree or
replaces the coordinator. `claude-code` maps to Orca's `claude` internally;
`codex` stays `codex`. Explicit effort requires an explicit model. Each assignment
gets a fresh supervised worker whose prompt is the target harness's embedded
role body followed by the [launch pointer](#native-calls), as on the
general-purpose path; Orca workers run on the same machine and read the
assignment blob, like reviewer protocol and prompt blobs, by its absolute path
under the records root. Actual model/effort remain unknown unless the runtime reports
them. Discovery and fixture tests do not prove prompt obedience or live execution.
Preview and preparation cannot detect an unavailable harness in Orca. A start
refusal leaves the attempt `unknown`. When start or observation of an
interrupted launch without a worker handle reports an unknown outcome on a
backend that declares `uncertain_start` (Orca), the blocked reason names the
skill's recover command. Recovery can settle the
attempt if Orca reports no request or request-not-found. Otherwise, resolve the
request in Orca and observe it before retrying. See [execution
recovery](#execution-recovery).

Preparation returns `group.invocation`; pass it as `execution.group.invocation`
for subsequent groups in that explicitly requested invocation (maximum 96
characters, no whitespace or path separators). The service generates it when
omitted and freezes one profile for that identity. One Orca Run belongs to that
invocation, one Task to each assignment and one Dispatch to each attempt.
Task creation uses the assignment ID as `--task-title` and sends the same
worker label as `--display-name` for Orca's dispatched worker rows.

Orca calls are bounded to eight seconds and 60 KiB per captured stream, within
the service operation deadline. Run/Task/start/reply/stop/release intents,
receipts and printed replay IDs use `execution.transport` blob references in the
existing guarded generation store. A lost start is never repeated as a new
launch. Only an exact saved request with a runtime-issued replay ID and a
`pending`/`completed` request inspection may replay. Unknown/absent replay state
blocks for inspection. No SF attempt ID is a runtime idempotency key. Lock
contention on a checkpoint is retried while the same guard owns the work; a
checkpoint that cannot be published (revoked guard or records still locked) is
kept as late evidence, and one refused by a source-boundary check is still saved
before progression is refused, so a returned Dispatch or replay ID is not lost.
The executable resolved at launch is kept with the attempt; a different
resolution refuses.

`check` auto-acknowledges mail. SF first saves a consume intent, then recovers and
persists full Run history and every mixed question/completion batch before
exposing any event. Before every delivery (also after restart or uncertainty),
non-consuming `inbox --terminal run:<run> --full --limit <n>` proves coverage by
increasing 32, 64, 128, 256 until the response contains fewer rows than its limit.
The full durable inbox is limited to 48 KiB. Messages are deduplicated by
Run/message ID; answered questions remain anchors. The Run's original consumer
generation and every saved anchor must remain present. Saturation, truncation,
reset/deletion, changed anchors, unsupported shapes, unavailable history or
unknown retention blocks with the attempt/intents preserved. No exactly-once
claim or legacy acknowledgment fallback applies.

A completion must match the exact Task/Dispatch and expected regular artifact,
with runtime settlement and the normal source/publication gates. Replaced or
revoked attempts cannot provide current results. Only the coordinator answers
questions; replies retain their exact intent across uncertainty. A matching
failed completion settles `failed` even without its artifact. Stop/release
act on the exact Dispatch only and check caller, workspace and executable, not
checkout HEAD, so release works after the coordinator commits; a stop request is
separate from observed termination. Stop is sent once: after a `pending` or
`stop_unknown` verdict a later `execution-stop` observes the Dispatch with
`worker-show`, and pending release remains inspectable the same way.
Recovery's check inspects only with `worker-show` (or `request-show` for a
launch without a Dispatch): a pending or completed request stays in `remaining`
for `execution-observe` after resumption. Only explicit `dispatch_not_found` /
`request_not_found` responses or an absent Dispatch/request result count as
missing. Other reachable refusals remain unclassified and in `remaining`; an
explicit list containing one refuses atomically. The adapter never closes
unrelated terminals or deletes worktrees. See the pinned transport and retention
contract (`docs/orca-contract.md` in the source repository).

### Durable coordinator credentials

`guard-acquire` requires `--session S`, a stable conversation identity (1–256
printable ASCII characters without spaces), reported by the coordinator. Skill
coordinators use exactly `<harness>:<session>` from their Execution bridge
values, `claude-code:$CLAUDE_CODE_SESSION_ID` or `codex:$CODEX_THREAD_ID`; the
CLI compares S as an exact string, so any other spelling cannot resume. The CLI saves a private credential before publishing ownership and
returning success. Credential-save failure leaves ownership inactive. No separate
agent save step or temporary file is needed. The authoritative binding remains
in checkout-private Git metadata.

Credentials live under the **resolved configured records root**, default `.sf`,
at `.credentials/<sha256(checkout, work, session)>/<guard-id>.json`. They bind the
canonical checkout, work, records root, selected config, session, operation, scope,
guard ID and token. The CLI creates private directories and 0600 files and a
local `.gitignore` excluding their contents. No command prints the token. Never
commit, expose or pass credential files to workers; a session ID is coordinator-reported, not authenticated isolation
against another process running as the same user.

Guarded mutations and `guard-release` require `--session S`; there is no
`--token` flag. The CLI reads the saved credential, validates all bindings
against current ownership, then applies the normal token, revision and workflow
gates under the checkout lock.

`guard-resume --project ROOT --work ID --compat 1 --session S` validates the
existing guard without acquiring, rotating or changing it and returns the same
public ownership fields as acquisition. It takes no `--input` or `--revision`
and records nothing; supplying either refuses as invalid. Use only during explicitly requested continuation, after inspecting actual
source, commits, publication and worker state. It starts no worker and proves no
worker stopped or uncertain write completed. Status remains read-only and never
loads or reveals credentials. A new conversation cannot inherit ownership by
choosing a different session. Missing, corrupt, unsafe or mismatched credentials
refuse and require explicit inspected recovery. Never borrow the saved session ID
to claim another conversation's ownership.

Release and `recover` fence the old token before attempting
credential removal; cleanup failure or restored old files cannot resurrect
ownership. `recover` takes `--session S` only to judge native handles and reads
no credential; `guard-switch` takes no `--session`. A crash before
ownership publication may leave an inert credential. Under the checkout lock,
after publishing or fencing the binding, acquisition removes that session key's
other credential files and release or recovery removes them all with the empty
key directory; cleanup failure never blocks the operation. Files and new directory
entries are synced before binding publication; this covers ordinary process exit
and reboot subject to the filesystem's durability guarantees, not disk failure.
Shutdown can still interrupt source writes or lose live worker handles: normal
inspection and recovery rules remain in force.
