# Import of a revision that is not there

Status: ready-for-agent
Blocked by: 01

## What

An `import` with a `revision-date` needs exactly that revision today, otherwise it is `MissingImport` and there is no schema. `goyang` uses the revision that it has, so configurations that load today would fail.

Under `Tolerant`, use the referenced revision if it is available, otherwise the newest one that is, and report a warning that names both. The result can be a listed module or one from a search path.

## Done when

- The referenced revision is used if it is available, in both policies, even if a newer one is there.
- Without it, `Tolerant` uses the newest one and reports a warning at the import.
- `Strict` still gives `MissingImport`, and so does `Tolerant` if there is no revision at all.
- Promotion works with the revision that is used.
