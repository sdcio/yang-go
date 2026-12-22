# 03: Multi-module Schema Sets

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can compile a set of modules that import each other, include submodules and mix YANG versions, with each module tagged implemented or import-only.

**Blocked by:** 01 (First module, end to end)

**Status:** ready-for-agent

- [x] Imports, includes and `belongs-to` are linked; prefixes resolve per module
- [x] Submodules are found through the set without being listed as entries
- [x] An import without a revision uses the newest revision in the set; an import with a revision uses that one
- [x] Import-Only Modules add no nodes to the tree
- [x] The directory helper builds a Schema Set and recognises submodules
- [x] RFC 7950 §12 cross-version import and include limits are enforced
- [x] Fixtures under both policies cover `DuplicateImplementedRevision`, `SubmoduleCircularInclude`, `OrphanSubmodule`, `DuplicateModuleNamespace` and `MissingImport`
- [x] One SR Linux, SR OS, Juniper and Arista EOS release is each compiled once as a full set under both policies, without a panic; each kind of failure is classed as unfinished work, a bug in this library, or a real model quirk (paths: [local models](../local-models.md))
