# Imports from search paths

A caller had to list every imported module, and we said that an import never adds one that is not listed. That is not practical for callers who know only which modules a device has. They cannot list a whole directory of other modules instead, because the SR Linux, SR OS, Juniper and IETF directories have files whose own imports are missing. So `SchemaSet.SearchPaths` names directories in which the compiler looks up what is imported and not listed. It is opt-in: without search paths the listed modules are still all there is.

## Considered Options

- **Leave it to the caller**: every caller would have to parse the files to find names, revisions and imports, and would do it by rules that differ from those for includes.
- **A list of files that are used only if needed**: the caller would have to walk the directories first, and we would need the same rules to choose among the files.
- **Search the whole file system, as for submodules**: it can be the root of a machine, and an existing caller would get modules that it did not ask for instead of `MissingImport`.

## Consequences

- A listed module always comes first, even if a search path has a newer revision. Adding a search path cannot change an import that worked without it.
- The order of the search paths has no meaning, unlike in other tools. The newest revision is used, so that the result does not depend on how directories are listed.
- With search paths, submodules are not looked up in the whole file system either, but in the search paths and beside the listed files.
