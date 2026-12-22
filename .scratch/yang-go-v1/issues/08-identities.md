# 08: Identities

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can read the bases of an identity or identityref, including across modules, and check whether one identity is derived from another.

**Blocked by:** 06 (Types and typedefs)

**Status:** ready-for-agent

- [ ] Single bases in YANG 1.0 and multiple bases in 1.1 are resolved across modules and submodules
- [ ] `IsDerivedFrom` is transitive and excludes self; `IsDerivedFromOrSelf` includes it
- [ ] An identityref exposes all its bases
- [ ] Identities in Import-Only Modules can be used as bases
- [ ] Fixtures cover `UnknownIdentity` and `IdentityCycle`
