# 03: Multi-module Schema Sets

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can compile a set of modules that import each other, include submodules and mix YANG versions, with each module tagged implemented or import-only.

**Blocked by:** 01 (First module, end to end)

**Status:** ready-for-agent

- [ ] Imports, includes and `belongs-to` are linked; prefixes resolve per module
- [ ] Submodules are found through the set without being listed as entries
- [ ] An import without a revision uses the newest revision in the set; an import with a revision uses that one
- [ ] Import-Only Modules add no nodes to the tree
- [ ] The directory helper builds a Schema Set and recognises submodules
- [ ] RFC 7950 §12 cross-version import and include limits are enforced
- [ ] Fixtures under both policies cover `DuplicateImplementedRevision`, `SubmoduleCircularInclude`, `OrphanSubmodule`, `DuplicateModuleNamespace` and `MissingImport`
