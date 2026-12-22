# 12: RPCs, actions and notifications

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can reach and use the full content of RPCs, actions and notifications, which stay out of the Data View.

**Blocked by:** 10 (Augments)

**Status:** ready-for-agent

**See also:** [Known model faults](../local-models.md#known-model-faults): duplicate names in and among Juniper RPCs

- [ ] RPCs and top-level notifications are listed on their module; actions and nested notifications on their parent node
- [ ] Input and output nodes always exist, even when not written
- [ ] Groupings and augments work inside them, including an augment into an input or output
- [ ] They can be found by schema path and never appear in data lookups
- [ ] RFC limits on where actions and notifications may appear are enforced
