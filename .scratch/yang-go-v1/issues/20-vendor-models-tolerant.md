# 20: Vendor models under Tolerant

**Spec:** [yang-go v1](../spec.md)

**What to build:** Pinned SR Linux, SR OS, Juniper and Arista EOS models compile under `Tolerant`, with every tolerated quirk visible.

**Blocked by:** 11 (Deviations), 12 (RPCs, actions and notifications), 14 (Default and require-instance checks), 16 (`when` and `must` expressions), 17 (Extensions and source statements), 18 (First SR Linux run)

**Status:** resolved

**See also:** [Known model faults](../local-models.md#known-model-faults): Juniper and Arista faults that are errors under both policies

- [x] One release per vendor is pinned; for Juniper, one release and platform (copies on this machine: [local models](../local-models.md))
- [x] Each set returns a schema under `Tolerant`
- [x] Golden files record diagnostics and the structural fingerprint, using the same tooling as the standard models or tooling both can share
- [x] `Strict` failures are recorded but do not fail the run
- [x] Any new tolerance has a code, an RFC reference, a documented recovery and a fixture, and has been approved by a human

## Comments

- The pinned releases are SR Linux v24.3.1, SR OS 25.7.R1, Juniper 24.2R1.17 (`junos`) and Arista EOS 4.31.1F. All four give a schema under `Tolerant`. What is left out, and why, is in `internal/conformance/sets_test.go` and in architecture §7.
- Errors under `Strict`: none in SR Linux, 1 in SR OS and 17 in Arista are leafrefs whose target a deviation removes; the others are 92 empty lists in Juniper and 8 empty augments in Arista.
- No tolerance was added for these models. `LeafrefToStateData` and `UnknownExtension` came with tickets 14 and 17, where they were approved.
