# 10: Augments

**Spec:** [yang-go v1](../spec.md)

**What to build:** Top-level augments from Implemented Modules are applied to their targets, whichever order the modules are supplied in.

**Blocked by:** 09 (Groupings)

**Status:** resolved

- [x] An augment can target a node added by another augment, with the same result for any module order
- [x] Added nodes have the augmenting module's namespace and report that module
- [x] Augmenting a choice with cases or shorthand nodes works
- [x] Augments in Import-Only Modules are ignored
- [x] Fixtures under both policies cover `UnappliedAugment` and `AugmentMandatoryCrossModule`

## Comments

- `compiler.augments` keeps each top-level augment with its statement, target and the nodes it added. The `when` and `if-feature` statements of an augment, also of one inside a `uses`, are not compiled yet; tickets 15 and 16 can attach them in `compiler.augment`, where the new nodes are known.
- A target inside an RPC, action or notification is neither found nor reported until ticket 12 compiles their content.
- `AugmentMandatoryCrossModule` is checked after `finish`, so it will see what deviations change (ticket 11).
- On local models, no error is new compared to ticket 09: SR Linux, SR OS 25.7.R1 and Arista EOS 4.31.1F under `Tolerant`. `Strict` reports no augment of these or of the IETF, IANA and IEEE modules, except the 8 known empty ones of Arista.
- With all top-level augments, and without `deviation` and `if-feature` statements, the nodes with their kinds and `config` were the same as those of pyang 2.6.1: 24,362 in SR Linux and 15,184 in Arista EOS 4.31.1F. Neither set changes if its modules are listed in reverse order.
