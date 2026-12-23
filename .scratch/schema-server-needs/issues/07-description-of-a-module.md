# Description of a module

Status: resolved
Blocked by: none

## What

schema-server returns the description of a module. There is no function for it, so the caller must set `RetainAST` and read the statements. For the SR Linux test models that takes 27 MB instead of 14 MB.

Add `Module.Description()`, which works like `Node.Description()`.

## Done when

- It returns the description of the module itself, also for an import-only module, and not that of a submodule or revision.
- It works without `RetainAST`.
- It is empty if the module has none.

## Comments

- No option decides whether descriptions are kept. Those of nodes, types, identities and features always are, so this one is too.
- `reference`, `organization` and `contact` of a module are still only in the statements. They were not asked for.
