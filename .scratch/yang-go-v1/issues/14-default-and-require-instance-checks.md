# 14: Default and require-instance checks

**Spec:** [yang-go v1](../spec.md)

**What to build:** A model author learns at compile time about any default that is not valid for its type, and about list keys, defaults and conditions that the RFCs do not allow together.

**Blocked by:** 07 (Patterns), 08 (Identities), 13 (Leafrefs)

**Status:** resolved

- [x] Defaults on typedefs, leaves and leaf-lists are checked against the full Effective Type, including through leafrefs
- [x] A default that is not valid for its kind reports `InvalidDefault` under both policies
- [x] A default that breaks a range, length or pattern reports `DefaultViolatesRestriction`: an error under `Strict`, a warning under `Tolerant`; inactive patterns are skipped
- [x] A union default is valid if any member accepts it
- [x] An identityref default must be derived from all bases, and a base itself is rejected
- [x] An inherited default that a narrower derived type makes invalid is reported
- [x] Fixtures cover `InvalidRequireInstance`, `KeyLeafHasDefault` and `RequireInstanceOnDerivedType` under both policies
- [x] A list that represents configuration and has no `key` is an error; a state data list may have none (RFC 6020 §7.8.2, RFC 7950 §7.8.2)
- [x] A key leaf whose `config` differs from that of its list is an error, whether the value is written or inherited (RFC 6020 §7.8.2, RFC 7950 §7.8.2)
- [x] In YANG 1.0, a key leaf of type `empty`, directly or through typedefs, is an error (RFC 6020 §7.8.2); YANG 1.1 allows it (RFC 7950 §7.8.2)
- [x] A `default` on a leaf or choice with `mandatory true` is an error (RFC 6020 §7.6.4, §7.9.3; RFC 7950 §7.6.4, §7.9.3); a default that a mandatory leaf would only inherit from its typedef is not, and the leaf then has no default (RFC 6020 §7.6.1, RFC 7950 §7.6.1)
- [x] In YANG 1.1, a `default` on a leaf-list with `min-elements` of 1 or more is an error (RFC 7950 §7.7.4); a default that such a leaf-list would only inherit from its typedef is not, and the leaf-list then has no default (RFC 7950 §7.7.2)
- [x] In YANG 1.1, a `when` or `if-feature` on a key leaf is an error, and so is a `when` on a `uses` that supplies a key leaf (RFC 7950 §7.20.2, §7.21.5); RFC 6020 has no such rule, so YANG 1.0 gets no diagnostic
- [x] `min-elements` above `max-elements` is a warning under both policies: neither RFC forbids it, although no number of entries satisfies both (RFC 6020 §7.7.3, §7.7.4; RFC 7950 §7.7.5, §7.7.6)
- [x] These rules hold for the nodes as they are after `uses`, `refine`, augments and deviations, with a fixture for a grouping that is valid in one place and not in another; rules that depend on `config` are not checked in an unused grouping
- [x] In RPC, action and notification content, where `config` is ignored, the two rules on `config` do not apply and the others do (RFC 6020 §7.13.2, §7.13.3, §7.14; RFC 7950 §7.14.2, §7.14.3, §7.15, §7.16)
- [x] A `default` that names an enum or bit with an `if-feature` is `InvalidDefault` in YANG 1.1 (RFC 7950 §7.6.4, §7.7.4)
- [x] A leafref that represents configuration and refers to state data reports `LeafrefToStateData` and keeps its target: always in YANG 1.0 (RFC 6020 §9.9), in YANG 1.1 only if `require-instance` is true (RFC 7950 §9.9)

**Decided:**

- The errors on lists, keys and `mandatory` or `min-elements` with a default are `SyntaxError`, an error under both policies. No scanned vendor model breaks these rules; if one does, that rule can get a code of its own.
- `LeafrefToStateData` is an error under `Strict` and a warning under `Tolerant`, because Arista models have such leafrefs, as in `openconfig-lldp` of 4.22.0F. The one in `openconfig-terminal-device` of SR OS is on a node that a deviation marks as not supported.
- `min-elements` above `max-elements` is `MinElementsAboveMax`, always a warning.
- A key leaf may have both `default` and `mandatory true`, since both are ignored on a key leaf (RFC 6020 §7.8.2, RFC 7950 §7.8.2). It only gets `KeyLeafHasDefault`.
- A default written on a leaf is checked even if it has no effect, as on a key leaf. A default that would only be inherited from a typedef and has no effect is not reported at the leaf. A typedef's default is always checked at the typedef, also an inherited one that the typedef makes invalid.

RPC, action and notification content comes with ticket 12 and deviations with ticket 11. If one of them is done after this ticket, it applies these rules to its nodes.

## Comments

- The checks are in `yang/checks.go` (structure, leafrefs to state data), `yang/defaults.go` (which default holds, where it is reported) and `yang/default_value.go` (whether a type has a value).
- `compiler.defaults` has the default statements of a leaf-list after refines and deviations, because `refined` keeps only the last one.
- SR Linux has no new finding under either policy. RFC 8639 (`ietf-subscribed-notifications`) has one `RequireInstanceOnDerivedType`, which is a warning under both policies (decided in ticket 19).
