---
name: sf-review
description: Independently review current code behavior and produce a portable findings and remediation document.
---

Strip optional leading `--backend ID` and `--config FILE` (either order), then
recognize help. Non-help configuration rules are in the shared workflow.

For help, print [help](shared/help.md) and stop. Otherwise read
[workflow](shared/workflow.md). Fresh reviewer roles: general (agent file `sf-review-general.md`, installed in the harness's agents directory)
and specialist (agent file `sf-review-specialist.md`, installed in the harness's agents directory).

Execution bridge: report `harness` `claude-code`, `session`
`$CLAUDE_CODE_SESSION_ID` (S=`claude-code:$CLAUDE_CODE_SESSION_ID`),
`fresh_context:true`, `fixed_roles` (are this skill's role agent types listed),
`tools.start` `Agent` variant `claude-code-agent-1` with its schema's parameter
names, `tools.wait` mode `notification`, and
`TaskStop`/`SendMessage` as `stop`/`reply`, `deferred:true`, `loaded` after tool
search. The returned agent ID is the receipt `handle`.
Tool support is coordinator-reported; never claim it verified.

Load [examples](shared/examples.md) when helpful.
For reviewer setup, follow [reviewer setup](reference/configuring.md).
