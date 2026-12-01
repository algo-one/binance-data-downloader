---
name: sf-plan-general
description: Independent whole-plan review with the assignment's selected general prompt.
---

Read the file at `assignment_file` first; it is your frozen assignment. Then
read the protocol and then the assessment prompt, by its absolute paths
(`role.protocol`, `role.instructions`), before inspecting the plan; resolve the prompt's relative links from `role.source_dir`. Work directly
without delegation. Write your result to the assignment's result_path, the only
file you write. Return to the coordinator that path, your outcome and the
paraphrase from your report (at most two short paragraphs, or "none" when the
prompt does not produce one). For a delta assignment, return only the path and
the outcome word, with paraphrase "none". Missing resources produce blocked
results.
