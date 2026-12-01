---
name: sf-plan
description: Create a plan from a Markdown brief or adopt an existing plan, then review, revise and hand it off with the sf CLI.
---

Strip optional leading `--backend ID` and `--config FILE` (either order), then
recognize help. Non-help configuration rules are in the shared workflow.

If the request is `help`, `--help`, `-h`, empty, `help <command>` or
`<command> help`, reply with the matching fenced block from
[help](shared/help.md) verbatim, keeping its ```text fence lines, and stop;
do nothing else.

Read the [portable planning workflow](shared/workflow.md). For continue or run,
load the linked continue/run procedure. For explicit recover, load the linked
recovery procedure.
To set up or change this project's reviewers, read [reviewer setup](reference/configuring.md) and follow it.
Load linked writing guidance only for creation, revision or stage detailing, and examples only
when useful. Fresh plan reviewers are `sf-plan-general`
(definition (agent file `sf-plan-general.md`, installed in the harness's agents directory)) and `sf-plan-specialist`
(definition (agent file `sf-plan-specialist.md`, installed in the harness's agents directory)); these plan roles are separate from
the code-review roles. Status never dispatches and a new session or an answer
alone never resumes work. Planning never starts implementation.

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
