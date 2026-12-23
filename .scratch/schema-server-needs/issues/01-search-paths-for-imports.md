# Resolve imports from search paths

Status: resolved
Blocked by: none

## What

The caller of `Compile` must list every imported module today. Listing whole directories does not work, because the SR Linux, SR OS, Juniper and IETF RFC directories have files with imports that are not there.

`SchemaSet` gets optional search paths within its FS. An import that no listed module satisfies is looked up there, with the rules for file names, revisions and content that includes have, and is added as an Import-Only Module, transitively. Without search paths nothing changes. The architecture says "An import never adds a module that is not listed", which needs an update.

## Done when

- SR Linux native models compile with only `srl_nokia/models` listed and the `ietf` and `openconfig` directories as search paths.
- A broken file in a search path that nothing imports is not reported.
- An import that is found nowhere is still `MissingImport`.
- The result does not depend on the order of the files.

## Comments

- The API is `SchemaSet.SearchPaths`. The rules are in architecture §2, the reasons in ADR 0005.
- SR Linux v24.3.1 lists 270 native modules and finds 4 more: `ietf-yang-metadata`, `ietf-yang-types`, `openconfig-extensions` and `openconfig-metadata`. It compiles without errors under both policies in about 115 ms.
- An `import` by revision stays strict: another revision is `MissingImport`, as decided in ticket 22 of `yang-go-v1`. An `include` can use another one.
- After a review: a submodule beside its module comes before newer ones elsewhere, a file that cannot be parsed no longer hides one with another name, and an augment into an import-only module that has augments of its own is reported. All of this holds only with search paths or files that are never implemented.
- Open: without them, such an augment is still left out in silence. Reporting it makes the `ietf` set fail under `Strict`, because `ietf-igmp-mld-snooping` augments `ieee802-dot1q-bridge`, which is import-only there.
