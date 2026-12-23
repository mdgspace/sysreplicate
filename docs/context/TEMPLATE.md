# <Feature name>

<!--
How to use this template:
1. Copy it to docs/context/<feature>.md, using kebab-case (for example gpg-export.md).
2. Fill in every section. Write "None" when a section does not apply; do not delete sections.
3. Delete these HTML comments when you are done.
4. Update this file in every PR that changes the feature (see AGENTS.md §6.3).

The reader is a future agent or contributor who has the code but not your conversation.
Explain *why*, not just *what*. The code already shows what.
-->

| Field | Value |
|---|---|
| Feature IDs | <!-- From docs/vision/VISION.md, for example SEC-02, ARC-05. "None" if the feature is not in the catalogue yet. --> |
| Status | <!-- Shipped / Partial / In progress --> |
| Code | <!-- Main files and functions, for example internal/core/backup/gpg.go: ExportKeys --> |
| Introduced in | <!-- PR link or number --> |
| Last updated | <!-- YYYY-MM-DD --> |

## Summary

<!-- Two to four sentences: what the feature does for the user, and when it runs. -->

## Scope

**In scope**
- <!-- What this feature covers. -->

**Out of scope**
- <!-- What it deliberately does not cover, and which feature or VISION ID does (if any). -->

## How it works

<!--
The flow from start to finish: entry point, main functions in order, files read and written,
commands run, data formats produced. Name real functions and paths.
Add a short mermaid diagram if the flow has branches.
-->

1. <!-- Step -->

## Design decisions

<!--
One entry per decision that someone might later question.
Include the alternatives you rejected, so nobody re-litigates them without new information.
-->

### D1. <!-- Decision in one line -->

- **Decision:** <!-- What we chose. -->
- **Why:** <!-- The reason: constraint, evidence, user need. -->
- **Alternatives considered:** <!-- Each option and why it lost. -->

## Trade-offs

<!-- What we gave up to get the decisions above: speed, coverage, simplicity, compatibility. -->

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| <!-- --> | <!-- --> | <!-- --> |

## Intentional limitations (not bugs)

<!--
Behaviour that looks wrong or incomplete but is deliberate.
Future sessions must not "fix" these without a task that asks for it.
-->

- <!-- Limitation, and why it is deliberate. -->

## Left for later

<!--
Planned follow-ups. Each item: what, why it isn't done now, and where it would go.
Link VISION IDs so the work can be found and isn't mistaken for an unfinished job.
-->

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| <!-- --> | <!-- --> | <!-- --> |

## Known issues

<!--
Real bugs that are not fixed yet. Keep these separate from the deliberate limitations above.
Remove an entry when it is fixed and record the fix in the changelog.
-->

- <!-- Issue, where it is, how to reproduce. "None" if there are none. -->

## Edge cases handled

<!-- Empty input, missing files or commands, permissions, partial failure, unusual distros, and so on. -->

- <!-- Case and what the code does. -->

## Data format and compatibility

<!--
Anything written to disk or into the archive: layout, field names, versions.
Say whether older archives still work and what breaks if this changes. "None" if the feature stores nothing.
-->

## Security and privacy

<!-- Secrets handled, encryption, privileges needed, what could leak. "None" if not relevant. -->

## Testing

<!--
Automated tests (file names), fixtures in testdata/, and how to try the feature by hand safely
(VM or container, never your own home folder for restore tests).
-->

## Changelog

| Date | PR | Change |
|---|---|---|
| <!-- YYYY-MM-DD --> | <!-- #123 --> | <!-- What changed in the feature or this file. --> |
