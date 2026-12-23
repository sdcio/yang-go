# Implement modules that implemented ones refer to

Status: resolved
Blocked by: 01

## What

RFC 7950 section 5.6.5: if an implemented module uses a node of an imported module in an `augment` or a `path`, the imported one must be implemented. Do this for modules found through search paths, and also for targets of a deviation. Repeat until nothing changes, since a promoted module can refer to others. Modules that the caller lists as import-only are not promoted.

## Done when

- In Arista 4.31.1F, `ietf-netconf` is promoted because `arista-rpc-netconf` augments it.
- In the OpenConfig models of SR Linux 24.3.1, `ietf-interfaces` stays import-only.
- `Module.Conformance()` returns the result.

## Comments

- The rules are in architecture §2, the reasons in ADR 0005.
- A leaf with a typedef of the imported module that has a path into that module, such as `if:interface-ref`, promotes it too. Its path would have no target otherwise. OpenConfig in SR Linux v24.3.1 uses only `identityref` with a base in `ietf-interfaces`, so that stays import-only.
- Arista 4.31.1F ships `ietf-netconf` in the directory `YangModels`, which the conformance test uses as a search path.
- After a review: the newest revision referred to is chosen over all rounds, not only within one.
