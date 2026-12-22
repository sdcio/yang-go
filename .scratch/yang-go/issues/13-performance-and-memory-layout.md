Type: grilling
Status: resolved
Blocked by: 06, 07

## Question

What are the performance budgets and memory layout of the Compiled Schema Tree? Decide: target compile time and live heap budget on large vendor schemas (e.g. SR Linux, Juniper, OpenConfig); string/type/condition interning and sharing across `uses` expansions; AST retention and GC after freeze; child-index representation on branch nodes; and benchmark suite + regression gating.

## Answer

Decided by the user:

- **Budgets (Q1):** on the SR Linux corpus (~380–470 `.yang` files, ~5 MB source), target `< 1s` wall-clock compile time on a modern multi-core CPU and `< 100 MB` live retained heap after `Compile()` returns and GC runs. Juniper and OpenConfig corpora are tracked alongside in benchmarks.
- **Interning and sharing (Q2):** intern namespace URIs, `*Type` chains (ticket 11), compiled `*Pattern` (`*regexp.Regexp`) instances, and `if-feature` conditions (ticket 06) per `*Schema`. Each expanded `Node` stays distinct (own parent, path, `refine`/`augment`/`deviation` state) while immutable metadata pointers (`*Type`, `*Pattern`, descriptions, `uses` provenance) are shared across expansions.
- **AST lifecycle (Q3):** in the default mode (raw AST retention off, ticket 06), Pass 9 (freeze) drops all references to the raw statement AST, temporary symbol tables, and unexpanded grouping trees. Zero post-freeze AST/scratch retention is a spec requirement.
- **Child index (Q4):** branch nodes store children in a deterministic slice (declaration/augment order) for zero-alloc `iter.Seq[Node]` iteration. Small branches (`<= 16` children) use linear scan for lookup with zero map overhead; larger branches build a read-only lookup index at freeze time (Pass 9).
- **Benchmarks (Q5):** `go test -bench` benchmarks measure full `Compile()` wall time, allocs/op, `B/op`, post-GC live heap (`HeapAlloc`) on the SR Linux corpus, and hot-path `FindDataPath` / `DataChild` / `View.DataChildren` lookup. Regressions tracked with `benchstat`; no hard wall-clock CI gate.
