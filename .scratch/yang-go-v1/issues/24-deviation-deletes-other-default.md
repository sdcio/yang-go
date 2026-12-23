# 24: A deviation that deletes a default written differently

**Spec:** [yang-go v1](../spec.md)

**What to build:** `Tolerant` accepts a `deviate delete` whose `default` or `units` is not written like that of its target.

**Blocked by:** None (can start immediately)

**Status:** resolved

- [x] A `delete` of `default` or `units` on a node with exactly one removes it whatever its argument, as `DeviateDeleteMismatch`: an error under `Strict`, a warning under `Tolerant`
- [x] If the node has none, or a leaf-list has several defaults and none is equal, it stays a `SyntaxError`; so does a `must`, `unique` or `type` that does not match
- [x] The code has an RFC reference, a documented recovery and fixtures
- [x] The SR Linux v25.10.3 set has all its modules

## Background

`openconfig-srl-deviations` of SR Linux v24.10.4 to v26.7.2 (15 releases) deletes `default oc-acl:LOG_NONE` from two leaves `log-action` of `openconfig-acl`, whose default is `LOG_NONE`. RFC 7950 §7.20.3.2 requires equal arguments. The deviation module does not declare the prefix `oc-acl`, so the two names cannot be compared by their meaning either. The result was a `SyntaxError` under both policies, and these releases gave no schema unless the module was left out. v26.10.1 no longer has the fault.

pyang 2.6.1 does not compare the arguments of `default` and `units`; it deletes the first one that the node has.

**Decided on 2026-12-23:** tolerate it. The alternative was to keep the error, so that callers leave the module out and lose its other deviations.
