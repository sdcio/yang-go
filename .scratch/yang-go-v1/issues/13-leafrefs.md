# 13: Leafrefs

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can follow a leafref to its target, read the final type through a chain, and list the leafrefs pointing at a leaf.

**Blocked by:** 10 (Augments)

**Status:** ready-for-agent

- [ ] Absolute and relative paths resolve, including from typedefs, groupings and augments and through `choice`/`case`
- [ ] Unprefixed path names use the context of the referencing leaf, not the scope where the typedef or grouping is defined
- [ ] The parsed path keeps the original text and key predicates; predicate keys are checked to exist on the list
- [ ] The Effective Type follows chains to the final type, including leafrefs inside unions
- [ ] Reverse Leafrefs are complete, including those from unions
- [ ] Fixtures cover `LeafrefCycle` and, under both policies, `UnresolvedLeafref` and `LeafrefDerefInPath`
- [ ] The `schema-server` scenarios for bad leafrefs and leafrefs under a choice are covered
