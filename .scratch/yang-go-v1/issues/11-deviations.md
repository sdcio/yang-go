# 11: Deviations

**Spec:** [yang-go v1](../spec.md)

**What to build:** Deviations from Implemented Modules change the tree to match the device, and each changed node shows what was applied.

**Blocked by:** 10 (Augments)

**Status:** ready-for-agent

- [ ] `add`, `replace` and `delete` work for every property the RFC allows; invalid combinations are errors
- [ ] `Strict` removes a `not-supported` node and its subtree with no diagnostic
- [ ] `Tolerant` keeps that node, marks it, and reports `DeviateNotSupportedRetained` as a warning
- [ ] Deviations can target nodes added by augments
- [ ] A deviation in one expansion of a grouping does not affect another
- [ ] A deviation module tagged import-only is reported
- [ ] Nodes list the deviations applied to them
- [ ] A substatement reported as `MisplacedDeviateSubstatement` has no effect on the target; the others in the same `deviate` still apply
