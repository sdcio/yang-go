# 10: Augments

**Spec:** [yang-go v1](../spec.md)

**What to build:** Top-level augments from Implemented Modules are applied to their targets, whichever order the modules are supplied in.

**Blocked by:** 09 (Groupings)

**Status:** ready-for-agent

- [ ] An augment can target a node added by another augment, with the same result for any module order
- [ ] Added nodes have the augmenting module's namespace and report that module
- [ ] Augmenting a choice with cases or shorthand nodes works
- [ ] Augments in Import-Only Modules are ignored
- [ ] Fixtures under both policies cover `UnappliedAugment` and `AugmentMandatoryCrossModule`
