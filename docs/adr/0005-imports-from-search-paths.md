# Imports from search paths

A caller had to list every imported module, and we said that an import never adds one that is not listed. That is not practical for callers who know only which modules a device has. They cannot list a whole directory of other modules instead, because the SR Linux, SR OS, Juniper and IETF directories have files whose own imports are missing. So `SchemaSet.SearchPaths` names directories in which the compiler looks up what is imported and not listed. It is opt-in: without search paths the listed modules are still all there is.

A module found this way is import-only until an implemented module refers to its nodes in an `augment`, a leafref `path` or a `deviation`. Then it is implemented as well, as RFC 7950 §5.6.5 demands, because the caller did not say anything about it and the model is incomplete without it.

A caller can also keep files out of the model with `SchemaSet.NeverImplemented`. They are used only if an import or include has nothing else, and never promoted. What refers to their nodes is an error under `Strict` and is left out with a warning under `Tolerant`.

## Considered Options

- **Leave it to the caller**: every caller would have to parse the files to find names, revisions and imports, and would do it by rules that differ from those for includes.
- **A list of files that are used only if needed**: the caller would have to walk the directories first, and we would need the same rules to choose among the files.
- **Leave promotion to the caller**: it would have to compile, look for `UnappliedAugment` and `UnresolvedLeafref`, and compile again, several times if modules depend on each other.
- **Implement everything that is found**: OpenConfig models import `ietf-interfaces` only for an identity. Its nodes would appear beside those of OpenConfig, although no device has them.
- **List excluded files as import-only modules**: they would be compiled even if nothing needs them, and their errors and deviations would prevent a schema.
- **Search the whole file system, as for submodules**: it can be the root of a machine, and an existing caller would get modules that it did not ask for instead of `MissingImport`.

## Consequences

- A listed module always comes first, even if a search path has a newer revision. Adding a search path cannot change an import that worked without it.
- This also holds if an import gives a revision that is not there. `Tolerant` then uses the newest listed revision, or else the newest one in the search paths, with a warning.
- What a caller lists is never promoted. A caller that wants a module to stay import-only lists it as such.
- The order of the search paths has no meaning, unlike in other tools. The newest revision is used, so that the result does not depend on how directories are listed.
- With search paths, submodules are not looked up in the whole file system either, but in the search paths and beside the listed files.
