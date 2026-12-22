# yang-go Architecture Specification

## 1. Scope and Constraints

`yang-go` is a pure-Go compiler for RFC 6020 (YANG 1.0) and RFC 7950 (YANG 1.1) schemas, producing an immutable, concurrency-safe **Compiled Schema Tree**.

- **In scope:** YANG text syntax parsing, semantic linking, `uses`/`refine`, `augment`, `deviation`, `if-feature`, `typedef`, `identity`, `leafref`, `choice`/`case`, `rpc`/`action`/`notification`, namespace-bound XPath 1.0 ASTs, XSD-to-RE2 pattern compilation, generic extension preservation, and structured diagnostics.
- **Out of scope (v1):** runtime instance-data validation, XPath evaluation against instance data, YIN (XML syntax, RFC 7950 §13), RFC 8528 YANG Schema Mount, unpublished NETMOD versioning drafts, and a `goyang`-compatible drop-in shim.
- **Standing constraints:** pure Go (no CGO), minimal dependencies, strict RFC compliance by default with explicit opt-in `Tolerant` policy, zero library logging (diagnostics returned as values).

## 2. Input Model and Module Selection

Compilation takes an explicit **Schema Set** backed by `fs.FS` (with a directory-scanning helper for callers).

- Each module entry in the Schema Set is tagged either **Implemented Module** or **Import-Only Module** (aligned with RFC 8525).
- **One implemented revision per module:** multiple implemented revisions of the same module are an `Error` in YANG 1.1 (RFC 7950 §5.6.5) and in `Strict` YANG 1.0 (RFC 8525 §4); in `Tolerant` mode, `DuplicateImplementedRevision` warns and keeps the newest revision.
- **Import without `revision-date`:** resolves to the newest revision present in the Schema Set (RFC 7950 §5.6.5).
- **One YANG version per module:** a module and every submodule it includes share a single `yang-version` (RFC 7950 §7.1.2, §12). A Schema Set may mix 1.0 and 1.1 modules subject to RFC 7950 §12 cross-version import/include rules.
- **Deviation modules:** must be tagged implemented (RFC 8525 §4).
- **Import-only modules:** contribute `typedef`, `grouping`, `identity`, `extension`, and `feature` definitions, but zero data nodes, RPCs, notifications, or augments to the Compiled Schema Tree.
- **Submodules:** are not separate Schema Set entries; they are discovered by name through the set and linked via `belongs-to`.
- **Features are not compile input:** feature selection happens post-compile via **Feature Views** (`*View`).

## 3. Compile Pipeline

Compilation runs over the entire Schema Set in nine ordered passes:

1. **Parse:** parse each `.yang` file into a **Statement AST**. Files are independent and parse in parallel.
2. **Link:** resolve `import`, `include`, and `belongs-to`; validate `yang-version` compatibility and RFC 6020 vs 7950 lexical/version rules (including verified RFC 7950 errata 4794, 4916, 5489, 5517, 5807, 6570).
3. **Collect `if-feature`:** parse `if-feature` expressions into boolean ASTs and intern each distinct expression once per `*Schema`. Nothing is pruned.
4. **Resolve identities and typedefs:** resolve identity base hierarchies (detecting cycles) and typedef derivation chains; compile `pattern` statements eagerly via `internal/xsd2re2`.
5. **Expand `uses`:** expand `grouping` instantiations, applying inline `refine` and `uses`-`augment` statements, carrying `if-feature` conditions and recording `uses` expansion provenance.
6. **Apply top-level `augment`:** apply augments from implemented modules in topological dependency order, carrying `if-feature` conditions and recording augmenting-module provenance.
7. **Apply `deviation`:** apply deviations from implemented modules (`not-supported`, `add`, `replace`, `delete`), recording provenance.
8. **Resolve `leafref` and post-checks:** resolve `leafref` targets in Data View, populate the **Reverse Leafref** index (`ReferencedBy()`), parse and namespace-bind `when`/`must` XPath ASTs, and run `default` and `require-instance` post-checks.
9. **Freeze:** precompute effective merged type restrictions, build freeze-time child lookup indices on large branches, drop all Statement AST and compile-time scratch references (unless AST retention was opted in), and return the immutable `*Schema`.

**Output contract:** diagnostics are collected across the entire Schema Set in a single run. `Warning` and `Info` never block compilation. If any `Error`-severity diagnostic remains after applying `CompilePolicy`, `Compile()` returns `(nil, diagnostics)` — never a partial tree.

## 4. Semantic Resolution Rules

### 4.1 `typedef` and `identity`
- **Lexical scoping:** prefixed names resolve via the defining module's import prefix map; unprefixed names resolve via the nearest enclosing scope (module/submodule/grouping subtree, then module). Inside a `grouping`, both prefixed and unprefixed names resolve in the scope where the grouping is defined, never at the `uses` site (RFC 7950 §7.12). Only unprefixed node names in XPath expressions and `leafref` paths use the `uses`-site context (§4.5).
- **Type chain:** each typedef application is an interned, immutable `*Type` level exposing `Typedef()`, `DerivedFrom()`, and `BuiltinKind()`. Restrictions (`range`, `length`, `pattern`, `enum`, `bits`) are stored per level as written, plus freeze-time effective merged restrictions (RFC 7950 §9.4.2).
- **`identityref`:** carries resolved `Bases() []*Identity`. Each `*Identity` exposes `Bases() []*Identity` (single in 1.0, multiple in 1.1) plus `IsDerivedFrom(base)` (transitive, excludes self, matching YANG `derived-from()`) and `IsDerivedFromOrSelf(base)` (derived or equal, matching `derived-from-or-self()`). Identity-base cycles are `Error` in both modes.

### 4.2 `leafref`
- Uses a dedicated `LeafrefPath` type (RFC 7950 §9.9.2) retaining `Raw`, `Absolute`, `Steps`, `Predicates`, and resolved `Target` (`*Leaf` or `*LeafList`).
- Absolute paths resolve from the schema root in Data View across implemented modules; relative paths start at the referencing node's data parent (for a `typedef` leafref, the referencing leaf at the `uses` site), walking `..` over data ancestors and skipping `choice`/`case`.
- Key predicates validate key existence on the list step only (literal key values are not validated at compile time; `current()` predicates are parse-only).
- `Target` is the immediate resolved `*Leaf`/`*LeafList`; the leaf's effective type follows leafref chains to the ultimate non-leafref type. Leafref cycles are `Error` in both modes.

### 4.3 `require-instance` and `default` Post-Checks
- `require-instance false` is valid only when the effective builtin kind is `leafref` or `instance-identifier` (`Error` in `Strict`; `Warning` + keep in `Tolerant`, covering errata 6031).
- Every `default` is checked against its full effective type (RFC 7950 §7.3.4, §7.6.4, §7.7.4):
  - `InvalidDefault` (`Error` in both modes): the value is not valid for the kind, i.e. a number does not parse, an enum/bit name is not in the effective set, or an `identityref` value is not derived from all declared bases (§9.10.2; a base itself is not a valid value).
  - `DefaultViolatesRestriction` (`Error` in `Strict`, `Warning` in `Tolerant`): the value parses but violates `range`, `length` or `pattern`. Inactive patterns are skipped.
  - A union default is valid if any member type accepts it.

### 4.4 `if-feature` and Feature Views
- Conditions are never pruned at compile time. Conditions on `uses` and `augment` propagate to created nodes; a disabled parent hides its subtree.
- `schema.View(enabled FeatureSet) *View` evaluates each interned condition once (honoring feature-on-feature dependencies) into an immutable bitset.
- Unfiltered `*Schema` / `Node` accessors hide nothing (distinct from "all features enabled", which hides `not <feature>` nodes).

### 4.5 Expressions and Patterns
- `when` and `must` parse into an immutable XPath 1.0 AST (`xpath` subpackage) with QNames bound to `(namespace, prefix, local)` and function names validated against XPath 1.0 + YANG 1.1 functions. Location steps are not statically validated; expressions are never evaluated.
- Unprefixed XPath names inherit the context node's namespace (RFC 7950 §6.4.1 / §7.21.5, errata 4794 and 5807). When the context node is the document root (undefined by RFC), fallback uses the defining/target module plus `Info` diagnostic `XPathUnprefixedAtRoot`.
- `pattern` statements translate eagerly to RE2 via `internal/xsd2re2`. Each compiled `*Pattern` exposes `Raw`, `RE2`, `Regexp`, `InvertMatch`, `Active`, `ErrorMessage`, `ErrorAppTag`, and `MatchString`.

### 4.6 Extensions and Ecosystem RFCs
- Extension definitions are exposed on `*Module`. Extension instances on `Node`, `*Module`, `*Type`, `*Identity`, and `*Feature` are preserved as immutable `*ExtensionInstance` values (resolved `*ExtensionDef`, optional argument, raw parsed substatements, `Location`).
- No compile-time extension plugin hooks in v1.
- RFC 8791 `sx:structure`, RFC 8040 `rc:yang-data`, and RFC 7952 `md:annotation` stay generic `*ExtensionInstance`s in v1.
- RFC 7951 §4 module-qualified names are both resolved (`FindDataPath` / `FindSchemaPath`) and produced (`QualifiedName()`, `DataPath()`, `SchemaPath()`) with minimal qualification (module prefix at root and on module transitions).

## 5. Diagnostics and `CompilePolicy`

Every finding is a structured `Diagnostic` (`Severity`, typed `DiagnosticCode`, `Message`, `Location` with 1-based line/Unicode-code-point column and optional byte span, `Statement`, `Path`, `UsesChain`, `Related`).

- **Recovery:** parse errors skip only the broken file/subtree; link/expand errors skip dependents only; contained subtree errors keep siblings.
- **Children keying:** children are keyed by `(namespace URI, local name)`. Same local name in different namespaces is valid and silent; duplicate `(namespace, local)` is `DuplicateChildName` (`Error` in both modes).
- **`CompilePolicy`:** `Mode` (`Strict` default; `Tolerant` preset for `schema-server`) plus per-code `Overrides map[DiagnosticCode]RuleAction` (`Default`, `ForceError`, `ForceWarning`, `ForceInfo`). No per-vendor code paths.

### `Tolerant` Preset Rule Table (`Error` in `Strict`, `Warning` in `Tolerant`)

| Code | RFC / Errata | Tolerant Recovery |
| --- | --- | --- |
| `DuplicateImplementedRevision` | RFC 8525 §4; RFC 7950 §5.6.5 | Keep newest revision |
| `UnresolvedLeafref` | RFC 7950 §9.9.3; errata 9005 | Keep leaf; target unresolved |
| `LeafrefDerefInPath` | errata 5617 | Store path text; no static resolve for `deref()` |
| `RequireInstanceOnDerivedType` | errata 6031 | Accept on typedef-derived leafref/instance-identifier |
| `PatternLenient` | RFC 7950 §9.4.6 | Strip `^`/`$`, unescape `\/`, retry; else mark inactive |
| `UnappliedAugment` | RFC 7950 §7.17 | Omit augmented nodes; keep augment record |
| `AugmentMandatoryCrossModule` | RFC 6020 §7.15; RFC 7950 §7.17 | Keep nodes |
| `XPathNonStandardFunction` | RFC 7950 §10 | Keep text; syntax checked only |
| `XPathFunctionArity` | RFC 7950 §10 | Keep text and AST |
| `SubmoduleCircularInclude` | RFC 7950 §5.1 | Break cycle; process each submodule once |
| `OrphanSubmodule` | RFC 7950 §5.1 | Skip submodule |
| `TypedefInUnincludedSubmodule` | RFC 7950 §5.1 | Resolve from flat YANG 1.1 submodule scope |
| `Yang10UnknownStringEscape` | RFC 6020 §6.1.3 | YANG 1.0 only: literal backslash |
| `DuplicateModuleNamespace` | Unique namespace per module | Compile all modules; flag incoherent set |
| `DefaultViolatesRestriction` | RFC 7950 §7.3.4, §7.6.4, §7.7.4 | Keep the default as written |

- **`Tolerant` only, `Warning`:** `DeviateNotSupportedRetained` (RFC 7950 §7.20.3) keeps nodes annotated `DeviatedNotSupported`. `Strict` removes them and emits no diagnostic, because `deviate not-supported` is valid YANG.
- **Always `Warning`:** `XPathFunctionRequiresYang11`.
- **Always `Info`:** `CanonicalStatementOrder`, `RevisionStatementOrder`, `KeyLeafHasDefault`, `XPathUnprefixedAtRoot`.
- **Always `Error`:** unreadable module files, fatal parse errors, missing imported module, unknown type/identity, `DuplicateChildName`, `InvalidDefault`, identity/leafref cycles, and any failure whose structure would have to be guessed.

## 6. Performance Budgets and Memory Layout

- **SR Linux baseline target** (~380–470 `.yang` files, ~5 MB source): `< 1s` compile time on a modern multi-core CPU and `< 100 MB` live retained heap after `Compile()` + GC.
- **Interning & sharing:** namespace URIs, `*Type` chains, compiled `*Pattern` (`*regexp.Regexp`), and `if-feature` conditions are interned per `*Schema`. Expanded `Node`s remain distinct while sharing immutable metadata pointers.
- **Post-freeze GC:** in default mode (AST retention off), Pass 9 drops all references to the Statement AST, temporary symbol tables, and unexpanded grouping trees.
- **Branch child index:** deterministic slice for zero-alloc `iter.Seq[Node]` iteration; linear scan for small branches (`<= 16` children), read-only lookup map built at freeze for larger branches.
- **Benchmarks:** `go test -bench` covering full compile wall time/allocs, post-GC `HeapAlloc`, and hot-path `FindDataPath`/`DataChild`/`View.DataChildren`, tracked with `benchstat`.

## 7. Conformance Test Strategy

- **Tier 1 (default `go test`):** small committed fixtures, one per RFC clause/errata and at least one negative fixture per `DiagnosticCode` asserting severity in both `Strict` and `Tolerant`.
- **Tier 2 (`Strict` gate):** external pinned YangModels (IETF + OpenConfig + RFC 9911 common-types modules) must compile with zero `Error` diagnostics.
- **Tier 3 (`Tolerant` gate):** external pinned vendor trees (SR Linux, Juniper, Arista) must compile in `Tolerant`; `Strict` failures are inventoried.
- **Pass criteria:** non-nil `*Schema` plus committed golden snapshots of per-module `(severity, code)` diagnostics and sorted RFC 7951 structural fingerprints `(DataPath, kind, builtin)`. Drift in either direction fails CI.
- **Differential oracle:** opt-in (`conformance` build tag) comparison of Tier 2 node sets against `pyang`.

## 8. Migration Path from `goyang` (`schema-server`)

- **Delete outright:** synthetic `__root__`, `buildReferencesAnnotation` / `REF_*` annotations, `normalizePath`, `getChildren`/`getParent`/`findChoiceCase`, `.Extra` scraping (`must`/`if-feature`/`presence`), and `FindModuleByPrefix`/`RootNode` workarounds.
- **Keep as thin adapters:** protobuf `SchemaElem` conversion, gNMI `ExpandPath`/`BuildPath` key population, reload/config identity, and file discovery (`helpers.go`).
- **Invocation:** `NewSchema`/`Reload` build an explicit Schema Set over `fs.FS`, compile with `Tolerant`, and log diagnostics via `logr`.
- **Rollout:** single-branch rewrite of `pkg/schema` → validate with existing tests and SR Linux protobuf fingerprint diff vs `goyang` → hard cutover removing `goyang`. External protobuf contract remains unchanged in this migration.
