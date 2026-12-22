# 09: Groupings

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller sees `uses` fully expanded, with refinements and nested augments applied, and can tell which grouping a node came from.

**Blocked by:** 02 (All data nodes and navigation), 06 (Types and typedefs)

**Status:** resolved

**See also:** [Known model faults](../local-models.md#known-model-faults): Arista groupings with a key that names a missing leaf

- [x] Groupings expand across modules, submodules and nested groupings; circular groupings are errors
- [x] All `refine` properties are applied; an invalid target is an error
- [x] One or more augments inside a `uses` are applied
- [x] Types and groupings named inside a grouping resolve where it is defined, proven by a fixture where the using module has a different typedef with the same name
- [x] Expanded nodes take the namespace of the using module
- [x] Refining one use never changes another, including list size limits
- [x] Nodes report their grouping and chain of `uses` sites, and so do diagnostics inside a grouping

## Comments

- `refine` statements with `must` and `if-feature` are accepted, checked against the kind of their target and recorded in `nodeRecords.added`. Nodes do not expose them until tickets 15 and 16 compile these statements.
- Conditions on a `uses` or on an `augment` inside it (`when`, `if-feature`) are not recorded; tickets 15 and 16 do that.
- On local models without top-level augments and deviations, the nodes with their properties were the same as those of pyang 2.6.1: SR Linux, its OpenConfig set, Arista EOS 4.31.1F and the IETF RFC modules, about 28,000 nodes.
