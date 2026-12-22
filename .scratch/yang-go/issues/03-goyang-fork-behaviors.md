Type: research
Status: resolved
Blocked by:

## Question

Which compile behaviors does `schema-server` depend on from the `sdcio/goyang v1.6.2-2` fork, and where does upstream `openconfig/goyang` differ? Cover `uses`/`refine` (including refined defaults, mandatory, presence, min/max-elements), `augment` on `uses`, multiple augments, YANG 1.1 choice nesting, early return from `Process()` on error, and the choice/case fixups. Also list the known open issues in `openconfig/goyang` and the workarounds `schema-server` carries (`references.go`, `object.go`, `expand.go`). Use local paths `/home/mava/projects/schema-server` and `/home/mava/projects/goyang`, plus the `sdcio/goyang` source.

## Answer

Full findings, the behavior table, and the upstream issue list are in [research/03-goyang-fork-behaviors.md](../research/03-goyang-fork-behaviors.md).

- `schema-server` depends on seven fork additions that upstream `openconfig/goyang` v1.6.0 lacks. Upstream ignores `refine` and `uses` `augment` entirely.
- The fork has bugs the new compiler must not copy: `refine.Reference` is checked where `refine.Config` was meant, `ListAttr` is shared across `uses` instances, and `augment` on a nil target panics.
- The fork eagerly wraps YANG 1.1 shorthand `choice` children in implicit `case`. It also reverted the post-augment error check in `Process()`, so a loading error can pass silently.
- Relevant open upstream issues include #51, #75, #79, #87, #146, #190, #226, #271, #284, #307, and #309. There are 24 in total.
- `schema-server` carries workarounds for leafref resolution, `REF_` back-references, multi-module lookup, and choice and case flattening in `references.go`, `object.go`, and `expand.go`.
