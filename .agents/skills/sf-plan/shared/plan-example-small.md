# Small change: protect an existing export

Fictional paths, source versions and commands illustrate plan detail; they are
not verified for the current project or evidence of authorization. Adapt the
substance; this is not a required template.

```markdown
# Refuse export overwrite

Source: docs/features/export.md at commit <brief revision>.
Outcome: exporting to an existing path fails without changing its contents.
Scope: the export command and shared file writer; output format is unchanged.

Current behavior: app/export.py:write_export opens the destination for replacement.
app/cli.py:export reports writer errors. tests/test_export.py covers a successful
export but has no existing-destination case.

Change the shared writer to create the destination exclusively, and expose a
clear collision error through the existing CLI error path. Update the command's
documented overwrite behavior in docs/export.md. The brief requires refusal;
the implementer can choose the internal error representation.

Acceptance and validation:
- Given an existing file with known bytes, export fails and leaves those bytes
  unchanged. Cover the writer and CLI error result in tests/test_export.py.
- Given an absent destination, export still writes the expected complete output.
- Run python -m unittest tests.test_export (existing command from CONTRIBUTING.md).

Open question: the brief does not define symbolic-link destinations. Ask the
owner before claiming this case ready; do not silently choose to follow the link.
The non-overwrite implementation approach can be planned while this is pending.
```

This gives the implementer starting points, the changed contract and observable
checks without fixing function signatures. The material question remains explicit;
the example is incomplete until answered.

Weak step: "Implement safe export and add tests."
Improved step: "Change `app/export.py:write_export` to refuse an existing
destination; assert the original bytes survive and check the CLI's error result
in `tests/test_export.py`."
