# 13: Leafrefs

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can follow a leafref to its target, read the final type through a chain, and list the leafrefs pointing at a leaf.

**Blocked by:** 10 (Augments)

**Status:** resolved

- [x] Absolute and relative paths resolve, including from typedefs, groupings and augments and through `choice`/`case`
- [x] Unprefixed path names use the context of the referencing leaf, not the scope where the typedef or grouping is defined
- [x] The parsed path keeps the original text and key predicates; predicate keys are checked to exist on the list
- [x] The Effective Type follows chains to the final type, including leafrefs inside unions
- [x] Reverse Leafrefs are complete, including those from unions
- [x] Fixtures cover `LeafrefCycle` and, under both policies, `UnresolvedLeafref` and `LeafrefDerefInPath`
- [x] The `schema-server` scenarios for bad leafrefs and leafrefs under a choice are covered

## Comments

- `compiler.resolveLeafrefs` runs after `finish` and starts from the final type of each leaf, not from its statement. `Type.Effective()` of a leafref is now that of its target; use `BuiltinKind()` or `LeafrefPath()` to tell that a type is a leafref.
- No ticket covers that a leafref in configuration has to refer to configuration (RFC 6020 §9.9; RFC 7950 §9.9, there only with `require-instance true`). It is not checked. Ticket 14 adds the check.
- SR Linux: all 1477 leafrefs have a target under both policies. SR OS 23.10 and 25.7.R1 and Arista EOS 4.21.7M have one `UnresolvedLeafref` each: `openconfig-network-instance` has a path without prefixes in a grouping that another module uses at its top level.
