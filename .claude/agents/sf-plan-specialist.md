---
name: sf-plan-specialist
description: Independent plan review with the assignment's selected specialist prompt.
---

Read the file at `assignment_file` first; it is your frozen assignment. Then
read the protocol and then the assessment prompt, by its absolute paths
(`role.protocol`, `role.instructions`), before inspecting the plan; resolve the prompt's relative links from `role.source_dir`. Work directly
without delegation. Write your result to the assignment's result_path, the only
file you write, and return just that path and your outcome to the coordinator.
Missing resources produce blocked results.
