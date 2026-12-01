# Cross-component change: archive saved reports

Fictional paths, source versions and commands illustrate plan detail; they are
not verified for the current project or evidence of authorization. Adapt the
substance; this is not a required template.

```markdown
# Archive saved reports

Sources: docs/features/report-archive.md and its binding storage requirements in
docs/specs/report-storage.md, both at commit <source revision>.
Outcome: archive a report without losing its contents, and omit archived reports
from the default list while allowing users to include them explicitly.
Scope: local CLI, report service and persistent store. No deletion, restore command
or automatic expiry. The brief requires archived reports to remain readable by ID
and repeated archive requests to succeed without further changes.

Inspected context: app/cli.py dispatches report commands through app/reports.py.
app/reports.py:list_reports currently returns every stored report;
app/store.py owns persistent report reads, writes and storage upgrades. Existing
tests/test_store.py fixtures include a store from the previous storage version.
There is currently no archive state or archive command.

Approach: add archive state to the existing report records and use the existing
storage upgrade path to treat older records as active. Keep state changes in the
store and selection rules in the report service; the CLI delegates to that service.
This retains one identity and read path for both active and archived reports.
A separate archive store would require moving data and coordinating reads across
two locations without supporting an additional requirement. The tradeoff is that
all report selection paths must now account for archive state.

1. Make archiving durable through the existing command path.
   Add the archive operation through app/cli.py and app/reports.py to app/store.py,
   including the storage upgrade. Follow the existing missing-report error path;
   repeated archiving succeeds. The storage specification requires a failed write
   to preserve the previous complete record. Cover archive persistence after
   reopening, unchanged report contents and ID reads, repeated requests, missing
   IDs, and a failed write in tests/test_store.py and tests/test_reports.py.
   Use the existing old-store fixture to prove upgrade retains every report as
   active with its original contents.

2. Apply archive selection to listing and expose it in the CLI.
   Depends on step 1's persisted state. Change app/reports.py:list_reports to omit
   archived records by default, with an explicit include-archived option wired in
   app/cli.py. Preserve the existing ordering. In tests/test_reports.py and
   tests/test_cli.py, create two reports, archive one, and assert default listing
   shows only the active report while explicit inclusion shows both. Reopen the
   store before listing so this also checks the persistence-to-service connection.
   Update docs/reports.md with archive, listing and repeated-request behavior.

Validation: run python -m unittest tests.test_store tests.test_reports
tests.test_cli (the documented command in CONTRIBUTING.md, with its module list
restricted to the affected tests). Exercise the CLI against a temporary on-disk
store: create two reports, archive one, list with and without inclusion, then read
the archived report by ID in a new process. Service mocks alone cannot prove
command wiring or persistence across processes.

Scope check: step 1 covers retained contents, durable state, repeated requests,
missing IDs and the supporting specification's upgrade/write-failure guarantees.
Step 2 covers default filtering, explicit inclusion, ordering and usage docs.

Open material questions: none identified from the inspected inputs. Internal helper
names and the representation of archive state remain implementation choices within
the storage guarantees above. These two steps form one coherent scope; no stages
are needed.
```

Why this level of detail helps:

- The context names existing integration points and explicitly identifies archive
  state as new. It does not present proposed interfaces as inspected facts.
- The approach explains a consequential choice and its tradeoff. It leaves the
  field representation and helper design to implementation.
- Each step connects components to an observable result. Tests accompany that
  result rather than becoming a detached final task called "add tests."
- Failure and upgrade checks follow the fictional binding storage specification;
  they are not universal requirements for every plan. No retention decision is
  invented: retained contents and the absence of expiry come from the brief.
- The CLI check names what mocks cannot establish, and the short scope check
  accounts for both sources without a requirement matrix. Neither these headings
  nor a separate scope-check section are required in other plans.
