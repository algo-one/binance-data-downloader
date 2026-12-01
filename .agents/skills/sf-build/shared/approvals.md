# Owner approvals

Load when a writer question or finding response begins `Owner approval needed:`,
or the owner tells you they edited the configured approvals file during a build.

Never settle such a question within the plan's latitude, even when the plan
seems to allow the change. Ask the owner, giving the change, why the writer
needs it and the alternatives it considered, then record the question and the
actual answer with `decision`. An approving answer covers that change, and its
later use, for the rest of the work; a different item or a new major version
needs its own approval. An answer that explicitly says to proceed resumes the
paused operation as for any other answer. An answer that materially changes the
plan's approach is a plan defect: return to planning, which needs a new build
request.

The plan's "Changes needing owner approval" entries for detailed stages the build
request covers need no question; an outline stage's entries are not approved until
that stage is detailed and requested. A plan without the section, such as an
adopted or external plan, approves no matching change.

When the owner edits the approvals file during a build, record an answered
`decision` naming the edit, for example question "Approvals file edited by the
owner?" with the owner's description, so build reviewers see it among their
decisions and do not flag the edit. Until committed, it is an unrelated edit that
writers preserve. The new text applies from the next writer or review step;
approvals already given stay valid.
