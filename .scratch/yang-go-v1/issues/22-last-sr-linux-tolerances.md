# 22: Tolerances for SR Linux as shipped

**Spec:** [yang-go v1](../spec.md)

**What to build:** `Tolerant` accepts the two faults of SR Linux models that ticket 18 left for a human to decide.

**Blocked by:** 20 (Vendor models under Tolerant)

**Status:** resolved

- [x] An `include` by revision whose submodule is there only in other revisions, or without one, is `IncludeRevisionMismatch`: an error under `Strict`, a warning under `Tolerant`
- [x] It then counts as an `include` without a revision, and the message names both revisions
- [x] Two includes that ask for different revisions stay an error if the set has both
- [x] An `import` by revision is not relaxed
- [x] Whitespace at the start or end of an `if-feature` argument is `IfFeatureWhitespace`, in both YANG versions: an error under `Strict`, a warning under `Tolerant`
- [x] Both codes have an RFC reference, a documented recovery and fixtures
- [x] `ietf-snmp` is part of the SR Linux v24.3.1 set, and v25.10.3 is pinned from `nokia-steward`

**Decided:**

- Any other revision is accepted, not only one that lists the wanted one in its history: the name and `belongs-to` identify the submodule.
- Imports are left out because no known model needs it, and another revision of a module could change types without notice.
- Faults that stay errors under both policies: duplicate names in RPCs of Juniper 17.x to 22.x, and keys that name a missing leaf in Arista. A recovery would have to guess what is meant. Callers can leave the files out.
- Extensions in substatements such as `range` or `pattern` stay in the retained source only. This is final for v1; an accessor can be added later.

## Comments

- All 53 releases from v21.3.1 to v26.10.1 were compiled as shipped under `Tolerant`, with every file implemented. 36 give a schema. v21.3.1 and v21.3.2 name a feature that is not defined. The 15 releases from v24.10.4 to v26.7.2, v25.10.3 among them, fail because of [ticket 24](24-deviation-deletes-other-default.md) alone. The v25.10.3 set therefore leaves out `openconfig-srl-deviations`.
