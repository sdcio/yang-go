# Wayfinder map: yang-go

## Destination

A `GLOSSARY.md`, architecture, and public Go API specification for `yang-go`: a pure-Go compiler for RFC 6020 (YANG 1.0) and RFC 7950 (YANG 1.1) schemas, primarily for `sdcio/schema-server`. The spec is ready to hand off to implementation. No implementation happens inside this map.

## Notes

- **Domain:** YANG schema compilation (statement AST to resolved, navigable Compiled Schema Tree). Runtime instance-data validation and XPath execution are out of scope.
- **Standing constraints for every decision:**
  - RFC 6020 / 7950 semantic correctness (uses/refine, augment, deviation, if-feature, leafref, choice/case).
  - Low memory and fast compile on large vendor schemas (SR Linux, Juniper, Arista, OpenConfig).
  - Strongly typed, prefix-aware navigation API that removes the workarounds in `schema-server`.
  - Structured diagnostics with file:line:col spans and error recovery.
  - Immutable, concurrency-safe Compiled Schema Tree.
  - Pure Go, no CGO, minimal dependencies.
  - Strict RFC compliance by default, with explicit opt-in lenient flags for vendor quirks.
- **Reference material:** local `/home/mava/projects/schema-server` (current `goyang` fork usage, `sdcio/goyang v1.6.2-2`), `goyang`, `yang-parser`, `newschemaserver`, `libyang-rust`, `libyang-python`, `YangModels`; RFC 6020, RFC 7950 and its errata; RFC 8525; RFC 7951 §4; RFC 9911 (conformance baseline for common types); and public prior art on the internet.
- **Skills every session should consult:** `grilling`, `domain-modeling` (`GLOSSARY.md` at repo root, created lazily when the first term is resolved), `research`.
- **Tracker:** local markdown. Tickets are `issues/NN-<slug>.md`. Research findings go in `research/NN-<slug>.md`.

## Decisions so far

<!-- one line per closed ticket: gist plus link -->

- [RFC errata and YANG 1.0 vs 1.1](issues/01-rfc-errata-and-yang10-vs-11.md): 1.1 changes lexical rules, `if-feature`, `identity`, `union`, and leaf-list defaults. Six verified errata affect compilation. Detail in [research/01](research/01-rfc-errata-and-yang10-vs-11.md).
- [XSD regex vs RE2](issues/02-xsd-regex-vs-re2.md): every XSD 1.0 pattern is translatable to RE2 except counted repeats over RE2's limits. Recommend a pure-Go `xsd2re2` translator. Detail in [research/02](research/02-xsd-regex-vs-re2.md).
- [goyang fork behaviors](issues/03-goyang-fork-behaviors.md): `schema-server` depends on fork `refine`, `uses`-`augment`, and YANG 1.1 choice behavior, and the fork has bugs not to copy. Detail in [research/03](research/03-goyang-fork-behaviors.md).
- [Prior art for compiled-tree APIs](issues/04-prior-art-compiled-tree-apis.md): keep the AST separate from an immutable compiled schema, key nodes by namespace and name, keep choice and case, and return structured diagnostics. Detail in [research/04](research/04-prior-art-compiled-tree-apis.md).
- [Input model and module selection](issues/05-input-model-and-module-selection.md): the compiler takes an explicit schema set per load, with each module tagged implemented or import-only. Feature selection moved to views of the compiled schema (amended by ticket 06). One implemented revision per module, and one YANG version per module. Import without revision uses the newest revision. Deviation modules must be implemented, and import-only modules contribute no data nodes or augments.
- [Compile pipeline and semantic model](issues/06-compile-pipeline-and-semantic-model.md): ordered passes over the whole schema set. `if-feature` never prunes; callers filter through feature views, unfiltered by default. Typedefs, identities and leafrefs resolve eagerly with originals and provenance kept. Any error-severity diagnostic yields a `nil` schema, and a tolerance policy decides what counts as an error. The library returns diagnostics and does not log.
- [Public Go API shape](issues/07-public-go-api-shape.md): typed concrete structs behind a sealed `Node` interface (no untyped `Extra` maps); `*Schema` root and separate `*Module` (neither a `Node`). Authoritative `(namespace, local)` lookup plus candidate-returning `ByName` lookup and RFC 7951 `FindDataPath`/`FindSchemaPath`. `Choice`/`Case` preserved in schema view and transparent in data view; first-class `RPC`/`Action`/`Notification` with materialised `*Input`/`*Output` nodes; lightweight `*View` for `if-feature` filtering; native `ReferencedBy()` reverse leafrefs; deeply immutable with Go 1.23+ `iter.Seq[T]` collections.
- [Expression and pattern handling](issues/08-expression-and-pattern-handling.md): `when`/`must` are parsed into an immutable, namespace-bound XPath 1.0 AST in an `xpath` subpackage (function names validated, no static step validation, never evaluated), with `if-feature` exposed as a boolean AST. Unprefixed names inherit the context node's namespace per RFC 7950 §6.4.1/§7.21.5, with a warned fallback where the context node is the root. `leafref` paths get a dedicated `LeafrefPath` with resolved target. Patterns compile eagerly via an internal pure-Go `xsd2re2` translator to RE2.
- [Diagnostics and vendor leniency](issues/09-diagnostics-and-vendor-leniency.md): structured `Diagnostic` values (severity, typed code, file/line/column, optional byte span, `uses` chain) collected across the whole set in one run; warnings and info never block, any remaining error yields a `nil` schema and no partial tree. Children are keyed by `(namespace, local name)`, so same-name nodes in different namespaces are valid and silent. Tolerance is a `CompilePolicy` (`Strict` default, `Tolerant` preset, per-code overrides) with an explicit rule table; pattern leniency is one `Tolerant`-enabled rule, not separate flags. Detail in [research/09](research/09-diagnostics-and-vendor-leniency.md).
- [Extensions and ecosystem RFCs](issues/10-extensions-and-ecosystem-rfcs.md): generic immutable `*ExtensionInstance` (resolved `*ExtensionDef`, argument, raw substatements, location) on nodes/modules/types/identities/features; no plugin hooks in v1; RFC 8791 `sx:structure`, RFC 8040 `rc:yang-data`, and RFC 7952 `md:annotation` stay generic; RFC 7951 §4 `QualifiedName()`/`DataPath()`/`SchemaPath()` with minimal qualification round-tripping ticket 07 lookup.
- [Typedef, identity, and leafref resolution](issues/11-typedef-identity-leafref-resolution.md): RFC lexical scoping (names inside a grouping resolve where the grouping is defined, RFC 7950 §7.12); per-level interned `*Type` chain with provenance plus freeze-time effective restrictions; `identityref`/`*Identity` resolved `Bases()` with `IsDerivedFrom` (excludes self) plus `IsDerivedFromOrSelf`; `leafref` absolute-from-root vs relative-from-data-parent in data view, key-existence-only predicate checks, immediate `Target` plus chain-following effective type; `default` values checked against the full effective type (restriction violations are errors in `Strict`, warnings in `Tolerant`), plus `require-instance` post-checks.
- [Conformance test strategy](issues/12-conformance-test-strategy.md): three tiers (Tier 1 RFC/errata fixtures in `go test`; Tier 2 YangModels IETF+OpenConfig+RFC 9911 in `Strict`; Tier 3 vendor trees in `Tolerant`). Pass gate is non-nil schema plus committed golden diagnostic codes and structural fingerprint (fails on drift in either direction). Opt-in `pyang` differential oracle (`conformance` build tag). External corpora pinned by revision/SHA, never vendored. Every `DiagnosticCode` requires a Tier 1 negative fixture in both modes.
- [Performance and memory layout](issues/13-performance-and-memory-layout.md): SR Linux targets `< 1s` compile and `< 100 MB` live heap; per-`*Schema` interning/sharing of types, compiled patterns, namespaces, and `if-feature` conditions across `uses` expansions; zero post-freeze AST/scratch retention by spec; slice-backed children with small-branch linear scan and freeze-time map index above 16 children; `go test -bench` + `benchstat`, no flaky CI wall-clock gate.
- [Migration from goyang](issues/14-migration-from-goyang.md): delete all `schema-server` `goyang` workarounds (`__root__`, `REF_*` annotations, `normalizePath`, choice/case walks, `.Extra` scraping, prefix gymnastics); keep thin adapters for protobuf conversion, gNMI `ExpandPath`/`BuildPath`, reload/config identity, and file discovery; invoke `yang-go` with explicit schema set + `Tolerant` + `logr` diagnostic logging; single-branch rewrite → SR Linux fingerprint diff → hard cutover removing `goyang`; external protobuf contract unchanged (possible follow-up).
- [Final spec and glossary](issues/15-final-spec-and-glossary.md): deliverables at repo root — `GLOSSARY.md` (domain-only), `docs/architecture.md`, `docs/api.md` (exact Go signatures in markdown), and 3 ADRs under `docs/adr/` (`0001` feature views, `0002` typed nodes & namespace-keyed children, `0003` pure-Go `xsd2re2` & parse-only XPath).

## Not yet specified

<!-- in-scope fog: suspected questions, graduated into tickets as the frontier advances -->

_(none — all 15 tickets resolved; deliverables written to repo root)_

## Out of scope

<!-- work ruled beyond the destination; closed, never graduates -->

- RFC 8528 YANG Schema Mount: deferred from v1 (mount-point roots, mounted schema sets). Augment/deviation/grouping inside a single schema stay in scope.
- YIN (XML syntax, RFC 7950 §13): text syntax only.
- Runtime instance-data validation and XPath evaluation against a data tree.
- A `goyang`-compatible drop-in shim. The API is clean-slate.
- Unpublished NETMOD drafts (`yang-module-versioning`, `yang-semver`, `yang-module-filename`): not implemented in v1. Keep the loader's revision handling flexible enough to add them later.
- Implementation code. This map produces decisions and a spec.
