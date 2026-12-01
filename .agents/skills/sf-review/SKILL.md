---
name: sf-review
description: Independently review current code behavior and produce a portable findings and remediation document.
---

Strip optional leading `--backend ID` and `--config FILE` (either order), then
recognize help. Non-help configuration rules are in the shared workflow.

For help, print [help](shared/help.md) and stop. Otherwise read
[workflow](shared/workflow.md). Fresh reviewer roles: general (agent file `sf-review-general.toml`, installed in the harness's agents directory)
and specialist (agent file `sf-review-specialist.toml`, installed in the harness's agents directory).

Execution bridge: report `harness` `codex`, `session` `$CODEX_THREAD_ID`
(S=`codex:$CODEX_THREAD_ID`),
`fresh_context` (does `spawn_agent` take `fork_turns`), `fixed_roles` (are this
skill's role agent types registered), `tools.start` `spawn_agent` variant
`codex-multi-agent-2` (`-1` without `task_name`) with its parameter names,
`tools.wait` mode `tool` named `wait_agent` if exposed, else `notification`, and
`interrupt_agent`/`send_message` as `stop`/`reply`, `loaded` only if exposed.
The returned agent ID is the receipt `handle`.
Tool support is coordinator-reported; never claim it verified.

Load [examples](shared/examples.md) when helpful.
For reviewer setup, follow [reviewer setup](reference/configuring.md).
