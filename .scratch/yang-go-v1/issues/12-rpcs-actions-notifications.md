# 12: RPCs, actions and notifications

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can reach and use the full content of RPCs, actions and notifications, which stay out of the Data View.

**Blocked by:** 10 (Augments)

**Status:** resolved

**See also:** [Known model faults](../local-models.md#known-model-faults): duplicate names in and among Juniper RPCs

- [x] RPCs and top-level notifications are listed on their module; actions and nested notifications on their parent node
- [x] Input and output nodes always exist, even when not written
- [x] Groupings and augments work inside them, including an augment into an input or output
- [x] They can be found by schema path and never appear in data lookups
- [x] RFC limits on where actions and notifications may appear are enforced

## Comments

- The placement rules are checked in `compiler.checkPlacement` while nodes are built. A misplaced action or notification stays in the tree during compilation, so augments into it are not reported as well.
- `branchOf` gives the children of any node during compilation, for an RPC or action its input and output. `BranchNode` does not cover those two kinds.
- `DataParent` of a node directly in the input of an action is the container or list with the action. Leafref resolution (ticket 13) needs the action as a step in between: from there, `..` leads to the action and `../..` to that container or list (RFC 7950 §6.4.1).
- `if-feature` on these statements (ticket 15) and `must` in an input, output or notification (ticket 16) are only checked by the grammar. An `*Input` or `*Output` has an entry in `compiler.origins` only if it is written.
- `Config()` is false in here, but these nodes are not state data either. Checks of configuration only, such as that a list has a key (ticket 14), can rely on it.
- On local models under `Tolerant`, the only new errors compared to ticket 10 are the 8 known duplicate names in Juniper 17.3R1 `junos-es`. SR Linux, SR OS 25.7.R1, Arista EOS 4.31.1F and Juniper 24.2R1.17 `junos` have none. Nor have the IETF RFC and IANA modules under `Strict`.
