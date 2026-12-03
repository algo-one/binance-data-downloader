# Durable coordinator ownership

Load before acquiring a guard, explicitly resuming work or recovering it.
Status and help never load or use credentials.

Coordinator session S is exactly `<harness>:<session>`: the `harness` and
`session` values your skill's Execution bridge line reports, joined by one colon
with no spaces (that line names S for your harness). It is the harness's stable
conversation identity; the bridge `session` (for example `execution.session`)
is S without its `<harness>:` prefix. Derive S the same way every time,
including after shutdown or compaction; do not generate an ID per process or
boot. Never copy another session's identity from the binding or credentials. If
the bridge session value is empty, stop before acquisition and report that
limitation. The CLI treats identity as coordinator-reported; it does not
authenticate the harness.

Acquire with `sf guard-acquire --project ROOT --work ID --compat 1 --session S
--input -`, supplying the chosen operation and any required inspected evidence.
The CLI saves the private credential under the configured records root before
publishing ownership or returning success, and never prints its token. Never
read, print, commit or pass credential files to the owner or workers.

Use `--session S` on guarded mutations and release; there is no token flag.
Retain the normal expected revision, input and compatibility flags. `sf recover`
takes `--session S` to judge native handles but reads no credential; binding
switch takes none. No credential file edits, manual lock removal, timeout or
PID-only takeover.

On an explicit resume, inspect status, actual source, commits, publication and
execution attempts first. When ownership is active, check it with
`sf guard-resume --project ROOT --work ID --compat 1 --session S` (no input;
it records nothing). Success for the inspected guard retains it; do not acquire
another. Credential validation proves neither worker stop nor a completed write
and gives no permission to replay.
Apply the normal resume gate and inspect uncertain actions before proceeding;
worker handles may need explicit recovery even though the credential survived.
An unavailable or invalid credential for your session needs the owner's explicit
recovery request. Never scan for another session's credential.
An inactive guard needs ordinary acquisition for the authorized operation.

## Takeover on explicit continuation

Only an explicit owner `continue` or `run` for saved work (or standalone
`resume <work>`) can take over another session's active guard. Status, help,
and answers, including an answer directing build resumption, never take over.
An internal step of another command is also ineligible.

For the same work and binding, the `guard-resume` refusal "no matching
coordinator ownership" with an unchanged active guard identifies different
ownership. Stop on other refusals or a changed guard. A guard marked
`takeover` needs an explicit recovery retry.

For a writing guard (`implement`, `fix` or `plan-fix`, shown as `fix` in
`plan-review` scope), inspect the `execution` entries of JSON status; it lists
every attempt of the active guard, each with its `guard`. Take
over only when at least one writer attempt is recorded under that guard and
every attempt with its public guard ID is terminal (`completed`, `failed`,
`stopped` or `abandoned`). With no recorded writer attempt or any non-terminal
attempt, ask for explicit recovery: `sf-build run --recover` or
`sf-build continue --recover`, `sf-plan recover`, or `sf-review recover <work>`
as applicable.

Carry the guard.id and work revision from the same status response used to
assess takeover eligibility into the shared [Recovery call](recover.md#recovery-call).
Cite the explicit continuation request. Keep the calling command's arguments and boundary. Once
recovery succeeds, tell the owner in one line that ownership moved from the old
session to this one. Report remaining attempts and the warning about abandoned
workers. Continue through ordinary acquisition and resume gates using refreshed
status. Settle remaining workers through observation or stop before dependent
work. If recovery reports stale evidence or an interrupted round, apply the
calling skill's reconciliation procedure before dispatch.

Release at the calling workflow's operation boundary after workers have stopped
and results are recorded. A question alone never acquires ownership or resumes
execution. The CLI computes worker state from its records; never attest what it
knows. With no attempt prepared under the guard, release with `no_dispatch` and
concrete evidence that no worker was launched outside execution. Once at least one
attempt was prepared and every one is terminal, release with no attestation. A review guard also
needs every unfinished assignment dispatched, except after the round is cancelled. Only
otherwise give actual worker-stop evidence (`workers_stopped`). Do not release while workers
might still run. Release and explicit recovery invalidate ownership before
credential cleanup; an old file left after interrupted cleanup cannot restore ownership.
