# 09: Groupings

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller sees `uses` fully expanded, with refinements and nested augments applied, and can tell which grouping a node came from.

**Blocked by:** 02 (All data nodes and navigation), 06 (Types and typedefs)

**Status:** ready-for-agent

**See also:** [Known model faults](../local-models.md#known-model-faults): Arista groupings with a key that names a missing leaf

- [ ] Groupings expand across modules, submodules and nested groupings; circular groupings are errors
- [ ] All `refine` properties are applied; an invalid target is an error
- [ ] One or more augments inside a `uses` are applied
- [ ] Types and groupings named inside a grouping resolve where it is defined, proven by a fixture where the using module has a different typedef with the same name
- [ ] Expanded nodes take the namespace of the using module
- [ ] Refining one use never changes another, including list size limits
- [ ] Nodes report their grouping and chain of `uses` sites, and so do diagnostics inside a grouping
