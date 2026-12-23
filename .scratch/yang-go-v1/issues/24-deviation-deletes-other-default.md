# 24: A deviation that deletes a default written differently

**Spec:** [yang-go v1](../spec.md)

**What to build:** A decision whether `Tolerant` accepts a `deviate delete` whose `default` is not written like that of its target.

**Blocked by:** None (can start immediately)

**Status:** needs-triage

`openconfig-srl-deviations` of SR Linux v24.10.4 to v26.7.2 (15 releases) deletes `default oc-acl:LOG_NONE` from two leaves `log-action` of `openconfig-acl`, whose default is `LOG_NONE`. RFC 7950 §7.20.3.2 requires equal arguments. The deviation module does not declare the prefix `oc-acl`, so the two names cannot be compared by their meaning either. The result is a `SyntaxError` under both policies, and these releases give no schema unless the module is left out. v26.10.1 no longer has the fault.

pyang 2.6.1 does not compare the arguments of `default` and `units`; it deletes the first one that the node has.

## Options

1. Under `Tolerant`, a `delete` of `default` or `units` on a node with exactly one removes it, whatever its argument, with a warning and a code of its own. (Suggested)
2. Keep the error. Callers leave the module out and lose its other deviations.
