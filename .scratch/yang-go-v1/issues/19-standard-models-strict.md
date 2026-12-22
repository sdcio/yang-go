# 19: Standard models under Strict

**Spec:** [yang-go v1](../spec.md)

**What to build:** Pinned IETF, OpenConfig and RFC 9911 models compile under `Strict` with no errors, and any later change in results is caught.

**Blocked by:** 11 (Deviations), 12 (RPCs, actions and notifications), 14 (Default and require-instance checks), 16 (`when` and `must` expressions), 17 (Extensions and source statements), 18 (First SR Linux run)

**Status:** ready-for-human

- [x] The model sets are fetched at pinned revisions
- [x] The IETF set leaves out drafts and the `ietf-template` module, which are not finished standards; the exclusions are listed with their reasons. IEEE models are not part of this ticket
- [ ] Each set compiles under `Strict` with no error diagnostics; a genuine model error is raised for a human decision and not hidden
- [x] Golden files record diagnostic codes per module and the structural fingerprint
- [x] Any added or removed diagnostic or node fails the run, and there is a documented way to update golden files
- [x] An opt-in comparison with `pyang` checks path, node kind and builtin type; each difference is fixed or explained

## Comments

- **To decide:** `ietf-subscribed-notifications` (RFC 8639, line 592) has a `require-instance` on a type derived from `leafref`. That is `RequireInstanceOnDerivedType`, an error under `Strict`. RFC 7950 §9.9.3 does not allow it, but erratum 6031 proposes to, and its verifier advises tools to warn and accept it. The run lowers this one code to a warning for the IETF set, so the finding is in the golden file. Either the code becomes a warning under both policies, or it stays an error and the IETF set keeps the exception. Everything else in the three sets compiles without an error.
- The path, kind and builtin type of all nodes are the same as with pyang 2.6.1: 26,800 nodes in the IETF set and 15,822 in OpenConfig. The RFC 9911 modules have no nodes.
