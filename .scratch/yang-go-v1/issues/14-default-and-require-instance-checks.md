# 14: Default and require-instance checks

**Spec:** [yang-go v1](../spec.md)

**What to build:** A model author learns at compile time about any default that is not valid for its type.

**Blocked by:** 07 (Patterns), 08 (Identities), 13 (Leafrefs)

**Status:** ready-for-agent

- [ ] Defaults on typedefs, leaves and leaf-lists are checked against the full Effective Type, including through leafrefs
- [ ] A default that is not valid for its kind reports `InvalidDefault` under both policies
- [ ] A default that breaks a range, length or pattern reports `DefaultViolatesRestriction`: an error under `Strict`, a warning under `Tolerant`; inactive patterns are skipped
- [ ] A union default is valid if any member accepts it
- [ ] An identityref default must be derived from all bases, and a base itself is rejected
- [ ] An inherited default that a narrower derived type makes invalid is reported
- [ ] Fixtures cover `InvalidRequireInstance`, `KeyLeafHasDefault` and `RequireInstanceOnDerivedType` under both policies
