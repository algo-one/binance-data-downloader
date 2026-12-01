# Advisory selection for writers

Load before preparing a build writer. Inspect saved findings, plan handoff evidence
and the latest writer dispositions (`sf findings --json`, `advice`); prior result
blobs retain history. Read the active scope and affected paths, then select only
advisories relevant to this operation. Keep deferred/declined advice out unless
the work now affects it; select it again to reconsider its disposition. Do not
filter blockers, accepted risks or material owner decisions.

Pass `execution.group.advice`, for example:

```json
{"reason":"this fix changes error handling","items":[{"origin":"single","id":"R1-A1-F3"}]}
```
 Use the actual scope as
origin, `plan-review` for saved plan-review advice, or `handoff` for portable
text evidence. For `handoff`, also supply `excerpt`: an exact quote from saved
`review.evidence` containing that ID and its attribution. Never reconstruct a
finding from a paraphrase. An empty `items` deliberately assigns none. Selection
and its relevance reason are frozen in the writer assignment; unknown IDs,
blockers and duplicate origin/ID pairs refuse. The CLI does not infer relevance.

The writer receives only selected advice and accounts for each origin/ID once as
addressed (with change/check evidence), deferred (reason and remaining work), or
declined (reason). Only assigned advice may appear in its result. Full portable
review evidence stays in records, not the writer prompt; selected handoff excerpts
carry the needed text. Selection never clears findings or edits original reports.
Accepted writer results preserve dispositions; normal reports show changes and
relevant outstanding advice, linking to saved results for the complete history.
