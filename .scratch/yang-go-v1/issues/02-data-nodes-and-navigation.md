# 02: All data nodes and navigation

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can compile a module using every data node kind and move through it in the Schema View or the Data View. Lookup is exact by namespace and local name, or returns all candidates by local name.

**Blocked by:** 01 (First module, end to end)

**Status:** ready-for-agent

- [x] Container, list, leaf-list, choice, case, anydata and anyxml are supported with their typed properties, including presence, keys, unique, ordering, size limits, mandatory, config and status
- [x] The Data View skips `choice` and `case`, including a choice directly inside a choice; the Schema View keeps them
- [x] Shorthand cases appear as implicit case nodes
- [x] Children are returned in declaration order
- [x] Data and schema paths produced by a node find that same node again
- [x] An ambiguous unqualified root segment returns the typed ambiguity error with all candidates (use two modules without imports)
- [x] Two children with the same namespace and local name report `DuplicateChildName` under both policies; the same local name in different namespaces is silent
- [x] A `key`, `unique` or `default` case that names a node that does not exist reports its own diagnostic code instead of `SyntaxError`, as an error under both policies, with fixtures; the code is added to the architecture and API documents
