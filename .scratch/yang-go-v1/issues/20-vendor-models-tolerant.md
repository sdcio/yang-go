# 20: Vendor models under Tolerant

**Spec:** [yang-go v1](../spec.md)

**What to build:** Pinned SR Linux, SR OS, Juniper and Arista EOS models compile under `Tolerant`, with every tolerated quirk visible.

**Blocked by:** 11 (Deviations), 12 (RPCs, actions and notifications), 14 (Default and require-instance checks), 16 (`when` and `must` expressions), 17 (Extensions and source statements), 18 (First SR Linux run)

**Status:** ready-for-agent

**See also:** [Known model faults](../local-models.md#known-model-faults): Juniper and Arista faults that are errors under both policies

- [ ] One release per vendor is pinned; for Juniper, one release and platform (copies on this machine: [local models](../local-models.md))
- [ ] Each set returns a schema under `Tolerant`
- [ ] Golden files record diagnostics and the structural fingerprint, using the same tooling as the standard models or tooling both can share
- [ ] `Strict` failures are recorded but do not fail the run
- [ ] Any new tolerance has a code, an RFC reference, a documented recovery and a fixture, and has been approved by a human
