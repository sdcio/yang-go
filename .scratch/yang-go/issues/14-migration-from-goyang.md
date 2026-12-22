Type: grilling
Status: resolved
Blocked by: 03, 07

## Question

What is the migration path from `goyang` to `yang-go`, and how much of `schema-server`'s glue goes away? Decide: which `schema-server/pkg/schema` workarounds are deleted because `yang-go` provides them natively (reverse leafrefs, `__root__` synthetic root, `normalizePath`, `getChildren`/`getParent` choice/case walks, `Extra` scraping for `must`/`if-feature`/`presence`, `FindModuleByPrefix`/`RootNode` prefix resolution); which stay as `schema-server` adapters (protobuf `SchemaElem` conversion, `ExpandPath`/`BuildPath` gNMI key expansion, file discovery/OS-path expansion); compile invocation (input set + `Tolerant` policy + diagnostic logging); and sequencing (dual-run diff vs hard cutover).

## Answer

Decided by the user:

- **Glue deleted outright (Q1):** delete every `goyang` workaround that `yang-go` provides natively — synthetic `__root__` (replaced by `*Schema`, ticket 07), `buildReferencesAnnotation`/`REF_*` annotations (replaced by `ReferencedBy()`, ticket 07), `normalizePath` leafref re-resolution (replaced by `LeafrefPath.Target`, tickets 08/11), `getChildren`/`getParent`/`findChoiceCase` choice/case walks (replaced by data-view `DataChildren`/data-parent, ticket 07), `.Extra` scraping for `must`/`if-feature`/`presence` (replaced by typed AST/accessors, tickets 06–08), and `FindModuleByPrefix`/`RootNode` prefix gymnastics (replaced by `Module.ResolvePrefix` + `QualifiedName()`, tickets 07/10). Nothing is ported for compatibility.
- **What stays as `schema-server` adapters (Q2):** protobuf conversion (`SchemaElemFromYEntry` and friends, rewritten over `Node`), gNMI `ExpandPath`/`BuildPath`/key population (reimplemented over `FindDataPath`), schema config/reload identity (`UniqueName`, `Vendor`, `Version`, `Reload`), and file discovery (`helpers.go`, feeding the explicit schema set from ticket 05).
- **Compile invocation (Q3):** `NewSchema`/`Reload` build the explicit schema set (implemented vs import-only tagging, ticket 05) over `fs.FS`, compile with the `Tolerant` preset (ticket 09), and log the returned diagnostics through `schema-server`'s existing `logr` logger (the library logs nothing, ticket 06). A `nil` schema on remaining errors preserves fail-the-load behavior.
- **Rollout sequencing (Q4):** rewrite `pkg/schema` on `yang-go` in one branch, validate against the existing test suite plus a Tier 3 structural-fingerprint diff (ticket 12) of protobuf output vs the `goyang` build on the SR Linux corpus, then cut over and remove the `goyang` dependency in the same release. No long-lived dual-runtime path and no `goyang`-compatible shim.
- **External contract freeze (Q5):** internal engine swap only; the external protobuf schema API (`sdcpb.SchemaElem` and related messages) is unchanged by the migration. Any protobuf API evolution is a separate follow-up.
