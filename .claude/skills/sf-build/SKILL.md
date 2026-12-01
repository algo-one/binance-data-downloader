---
name: sf-build
description: Build a plan (implement, review, fix), review existing changes, explicitly integrate into a local branch, inspect or explicitly resume or recover scoped or staged work with the sf CLI.
---

Strip optional leading `--backend ID` and `--config FILE` (either order), then
recognize help. Non-help configuration rules are in the shared workflow.

If the request is `help`, `--help`, `-h`, empty, `help <command>` or
`<command> help`, reply with the matching fenced block from
[help](shared/help.md) verbatim, keeping its ```text fence lines, and stop;
do nothing else.

`run` accepts an optional Markdown plan path after reviewer options; use the
shared workflow's plan-file selection rules before establishing or resuming work.

Read the [portable workflow](shared/workflow.md). The coordinator orchestrates
only; never implement or fix source itself. Its fresh workers are
`sf-code-implementer` (definition (agent file `sf-code-implementer.md`, installed in the harness's agents directory)),
`sf-code-fixer` (definition (agent file `sf-code-fixer.md`, installed in the harness's agents directory)),
`sf-code-general` (definition (agent file `sf-code-general.md`, installed in the harness's agents directory)) and
`sf-code-specialist` (definition (agent file `sf-code-specialist.md`, installed in the harness's agents directory)). Disputes use
`sf-code-dispute-verifier` (definition (agent file `sf-code-dispute-verifier.md`, installed in the harness's agents directory)).
For explicit recover, load the linked recovery procedure.
To set up or change this project's reviewers, read [reviewer setup](reference/configuring.md) and follow it.
For explicit integrate, load only then [integration procedure](shared/integrate.md).
Status never dispatches; continue stops after one operation; only explicit run or
integrate chains its authorized operations.

Include the verifier in `fixed_roles` only for disputes.

Execution bridge: report `harness` `claude-code`, `session`
`$CLAUDE_CODE_SESSION_ID` (S=`claude-code:$CLAUDE_CODE_SESSION_ID`),
`fresh_context:true`, `fixed_roles` (are this skill's role agent types listed),
`tools.start` `Agent` variant `claude-code-agent-1` with its schema's parameter
names, `tools.wait` mode `notification`, and
`TaskStop`/`SendMessage` as `stop`/`reply`, `deferred:true`, `loaded` after tool
search. The returned agent ID is the receipt `handle`.
Tool support is coordinator-reported; never claim SF or automated checks verified it.

Apply the workflow's owner-facing communication rule to every non-help command,
including refusals and interrupted work. Help uses the owner-facing blocks above.

For user-facing usage examples, see [workflow examples](shared/examples.md).
