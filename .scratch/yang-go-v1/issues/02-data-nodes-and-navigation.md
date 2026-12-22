# 02: All data nodes and navigation

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can compile a module using every data node kind and move through it in the Schema View or the Data View. Lookup is exact by namespace and local name, or returns all candidates by local name.

**Blocked by:** 01 (First module, end to end)

**Status:** ready-for-agent

- [ ] Container, list, leaf-list, choice, case, anydata and anyxml are supported with their typed properties, including presence, keys, unique, ordering, size limits, mandatory, config and status
- [ ] The Data View skips `choice` and `case`, including a choice directly inside a choice; the Schema View keeps them
- [ ] Shorthand cases appear as implicit case nodes
- [ ] Children are returned in declaration order
- [ ] Data and schema paths produced by a node find that same node again
- [ ] An ambiguous unqualified root segment returns the typed ambiguity error with all candidates (use two modules without imports)
- [ ] Two children with the same namespace and local name report `DuplicateChildName` under both policies; the same local name in different namespaces is silent
