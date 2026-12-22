# Diagnostics and Vendor Leniency (Ticket 09)

*Researched against primary sources on 2026-12-22: local `pyang` (mbj4668/pyang, Python 3.12 site-packages under `/home/mava/projects/newschemaserver/.venv`), local `openconfig/goyang` + upstream/sdcio tags via `/home/mava/projects/goyang` and `https://github.com/sdcio/goyang`, `trislu/yrepo` v0.7.3 (`diag.rs`, `compile.rs`, `library.rs` on GitHub), local `schema-server` (`/home/mava/projects/schema-server`), and normative text from [RFC 6020](https://www.rfc-editor.org/rfc/rfc6020), [RFC 7950](https://www.rfc-editor.org/rfc/rfc7950), [RFC 8525](https://www.rfc-editor.org/rfc/rfc8525), plus ticket 06 policy and [research/03](03-goyang-fork-behaviors.md) / [research/01](01-rfc-errata-and-yang10-vs-11.md).*

## Summary

Prior art splits into three diagnostic philosophies:

1. **pyang** — append-only `(Position, code, args)` tuples with four numeric severity levels; validation runs 15+ phases per module, skips subtrees marked grammatically invalid, and can abort a phase via `Abort` without stopping other modules. Canonical statement order is enforced only when `--canonical` is set; duplicate child names are keyed by `(module, identifier)` so cross-module augments with the same local name are allowed.
2. **yrepo** — never returns `Err` for user-content problems; `Repository::compile()` → `Outcome { library: Option<Arc<Library>>, diagnostics }` with LSP-ordered severities and 19 stable `DiagnosticCode` values. Cross-file / cross-instance duplicate local names under augment are **skipped** in validation (by design); same-file duplicates remain errors.
3. **goyang** — unstructured `[]error` strings on `Entry.Errors`, aggregated by `GetErrors()` / `Modules.Process()`. `Entry.merge()` records duplicate-node errors on the parent but `Process()` does not surface merge collisions in its returned slice unless augment targets are missing. **schema-server** depends on sdcio fork behavior that avoids failing `Process()` on those hidden merge errors; it logs each returned error via `sc.log.Error` and aborts schema load on any `Process()` error.

yang-go (ticket 06) already decided: structured diagnostics, collect-all in one compile, `nil` schema on any error-severity diagnostic unless tolerant policy downgrades specific rules; library never logs. This document inventories prior-art shapes and proposes an evidence-backed **lenient rule catalog** aligned with `schema-server` and vendor corpora.

---

## 1. pyang: diagnostic structure, severity, codes, recovery

**Primary sources:** `/home/mava/projects/newschemaserver/.venv/lib/python3.12/site-packages/pyang/error.py`, `context.py`, `statements.py`, `grammar.py`, `scripts/pyang_tool.py`, `xpath.py`, `yang_parser.py`.

### 1.1 Position and error tuple

`Position` (`error.py:6–31`) carries:

| Field | Role |
| --- | --- |
| `ref` | Source path (file URL/path) |
| `line` | 1-based line number |
| `top` | Top-level statement for submodule/import-expanded errors |
| `uses_pos` | Chain for `uses` expansion provenance; `label()` prints `uses_pos (at ref:line)` |

`err_add(errors, pos, tag, args)` (`error.py:565–572`) appends `(copy(pos), tag, args)` with duplicate suppression on `(line, ref, top, tag, args)`.

CLI formatting sorts by `(ref, line)` and can deprioritize non-primary modules (`pyang_tool.py:492–495`).

### 1.2 Severity model

Documented in `error.py:58–62`:

| Level | Meaning | Promotable to warning? |
| --- | --- | --- |
| 1 | Critical | No (`allow_warning`: level > 2 only) |
| 2 | Major | No |
| 3 | Minor | Yes (`-W`) |
| 4 | Warning | N/A |

Helpers: `is_error(level)` ⇔ `level < 4` (`error.py:577–578`); `is_warning` is the negation.

Examples tying levels to RFC-adjacent checks:

- Level **1**: `UNKNOWN_KEYWORD`, `TYPE_NOT_FOUND`, `DUPLICATE_NAMESPACE` (`error.py:452–454`), `DUPLICATE_CHILD_NAME` (`error.py:371–374`), `AUGMENT_MANDATORY` (`error.py:504–506` — unconditional cross-module mandatory augment).
- Level **2**: `XPATH_SYNTAX_ERROR`, `RANGE_BOUNDS`, many deviation errors (`error.py:207–227`).
- Level **3**: `LONG_IDENTIFIER` — marked “recoverable” in grammar (`grammar.py:656–657` sets `is_grammatically_valid = True` anyway).
- Level **4**: `REVISION_ORDER`, `UNUSED_IMPORT`, `XPATH_DEREF_TARGET` (`error.py:488–503`), `KEY_HAS_DEFAULT` (data semantics ignored at runtime).

### 1.3 Machine-readable codes

`error_codes` is a large static map (`error.py:63–543`); plugins register more via `add_error_code(tag, level, fmt)` (`error.py:545–549`). Tags are SCREAMING_SNAKE strings (e.g. `LEAFREF_TO_NONLEAF`, `STRICT_XPATH_FUNCTION`).

There is **no** separate enum in the type system; consumers match on string tags. CLI supports `--print-error-code`, per-tag ignore lists, and `-W` to demote level 3 to warnings (`pyang_tool.py:500–518`).

### 1.4 Validation phases and recovery

`validate_module` (`statements.py:359–421`):

- Runs fixed phases: `init` → `init2` → `grammar` → `import` → `type` / `type_2` → `expand_1` → `inherit_properties` → `expand_2` / `expand_3` → `unique_name` → `reference_*` → `unused` → `strict` (`statements.py:122–176`).
- Before each statement in a phase, if `is_grammatically_valid is False`, subtree iteration **returns early** (`statements.py:368–369`) — downstream semantic checks are skipped for broken syntax trees.
- Phase handlers may return `'stop'` → raises `Abort`, caught at module level (`statements.py:376–377, 419–420`) — **that module's remaining phases are skipped**, not the whole context.
- `Context.validate()` loops **all** loaded modules and then checks duplicate namespaces globally (`context.py:340–371`).

Grammar checking (`grammar.py:579–673`):

- Sets `stmt.is_grammatically_valid` per statement.
- Unknown keywords under extensions default to `is_grammatically_valid = True` and permissive `$any` grammar (`grammar.py:668–673`).
- With `canonical=True`, out-of-order keywords get `UNEXPECTED_KEYWORD_CANONICAL` / `_v1.1` (level 1); without `--canonical`, only `UNEXPECTED_KEYWORD` applies.

**Parse recovery:** `YangParser.parse` returns `None` on hard abort but still accumulates errors; `LONG_IDENTIFIER` allows continuing validation (`grammar.py:656–657`).

### 1.5 Context flags affecting leniency

`Context` (`context.py:26–41`, `pyang_tool.py:177–186, 261–268`):

| Flag | Effect |
| --- | --- |
| `canonical` | Enforce RFC 7950 §14 / 6020 §12 statement order in grammar |
| `strict` | Disallow “extra” XPath functions (`xpath.py:165–169` → `STRICT_XPATH_FUNCTION`, level 2) |
| `lax_quote_checks` | Passes `not ctx.lax_quote_checks` into `YangTokenizer` (`yang_parser.py:288–290`) |
| `lax_xpath_checks` | Used in XPath validation paths (paired with quote laxity in plugins) |
| `implicit_errors` | When `False`, hides errors from implicitly imported modules not in the CLI file list (`pyang_tool.py:503–511`) |

### 1.6 Unique names vs RFC 7950 §7.17

`v_unique_name_children` keys duplicates by `(c.i_module.i_modulename, c.arg)` (`statements.py:1960–1968`), **not** by namespace alone. That matches RFC 7950 §7.17 (“MUST NOT add multiple nodes with the same name **from the same module**”) but differs from goyang’s local-name-only `Entry.Dir` map ([research/03](03-goyang-fork-behaviors.md), goyang issue [#5](https://github.com/openconfig/goyang/issues/5)).

---

## 2. trislu/yrepo (Rust): `Diagnostic`, `DiagnosticCode`, compile outcome

**Primary sources:** `https://raw.githubusercontent.com/trislu/yrepo/v0.7.3/src/diag.rs`, `library.rs`, `compile.rs` (also summarized in [research/04](04-prior-art-compiled-tree-apis.md) §8).

### 2.1 `Diagnostic` shape

```rust
// diag.rs (abridged)
pub struct Diagnostic {
    pub url: Option<Arc<str>>,
    pub range: Option<Range<usize>>,  // byte offsets
    pub severity: Severity,        // Error | Warning | Info | Hint
    pub code: DiagnosticCode,
    pub message: String,
}
```

`DiagnosticCode` is `#[non_exhaustive]` with 19 variants including `ParseError`, `UnresolvedImport`, `AugmentTargetNotFound`, `DuplicateNode`, `UnresolvedLeafref` (`diag.rs:36–60`). Stable snake-case strings via `as_str()` (`diag.rs:64–88`).

Architecture note in `diag.rs` header: user-content problems are **always** `Diagnostic`, never `Err` ([D3] decision log referenced in crate docs).

### 2.2 `Outcome` and partial success

`Repository::compile()` → `Outcome { library: Option<Arc<Library>>, diagnostics: Vec<Diagnostic> }` (`library.rs:19–22`). A library snapshot may be present alongside error-severity diagnostics (caller interprets policy).

`build()` in `compile.rs` assembles per-module diagnostics in deterministic order; validation phase runs list checks, symbol checks, duplicate-node checks, leafref checks (`compile.rs` comments ~2320+).

### 2.3 Duplicate-node policy (vendor-relevant)

`validate_duplicate_nodes` (`compile.rs` ~2320–2365):

- For sibling name collisions, if **not** (`same origin module` **and** `same defining file`), the duplicate check **`continue`s** — cross-instance / augment bookkeeping is skipped “by design”.
- Same-file, same-module duplicates → `DiagnosticCode::DuplicateNode` error.

This is the closest published analogue to yang-go’s desired **namespace-qualified collision** behavior for Cisco IOS-XR–class models (see goyang PR [#5](https://github.com/sdcio/goyang/pull/5), [research/03](03-goyang-fork-behaviors.md)).

---

## 3. goyang (openconfig / sdcio): errors, `ParseWithOptions`, merge duplicates

**Primary sources:** `/home/mava/projects/goyang/pkg/yang/{entry.go,modules.go,options.go,node.go}`, upstream `v1.6.3` `yangentry/build_yang.go` on GitHub, sdcio `ba81f1d` `modules.go`, `entry_test.go` `TestAugmentMergeCollisionRetainsLoser`.

### 3.1 Error representation

- Errors are plain `fmt.Errorf` strings stored in `Entry.Errors` (`entry.go:357–360`).
- Location prefix via `Source(n Node)` → `Statement.Location()` (`node.go:67–71`).
- `GetErrors()` deduplicates and sorts (`entry.go:404–418`, `errorSort` at `entry.go:1917+`).
- No severity, code, column, or byte span in the public error type.

### 3.2 `ParseWithOptions` / `yang.Options`

Upstream `v1.6.3` adds (`yangentry/build_yang.go`):

- `ParseWithOptions(files, paths, parseOptions)` sets `ms.ParseOptions` before `parse()`.
- `Parse()` remains strict wrapper with zero options.

`yang.Options` (`options.go:19–42`):

| Field | Purpose |
| --- | --- |
| `IgnoreSubmoduleCircularDependencies` | Skip circular submodule include errors (`entry.go:1043`) |
| `StoreUses` | Populate `Entry.Uses` provenance (`entry.go:1114`) |
| `DeviateOptions.IgnoreDeviateNotSupported` | Keep nodes under `deviate not-supported` (`entry.go:1470`, tests `entry_test.go:3344+`) |

There is **no** option for merge collisions, lenient leafref, or pattern dialects.

### 3.3 `Modules.Process()` aggregation and early exit

Documented behavior (`modules.go:320–323`): may return multiple errors but **can terminate early** by error class/location.

Actual flow (`modules.go:324–410`):

1. `process()` — includes, identity + typedef resolution errors.
2. Early return if `ToEntry` errors on modules/submodules (`modules.go:335–343`).
3. Augment fixpoint loop calling `Augment(false)` (`modules.go:356–371`).
4. **Dead code in sdcio `v1.6.2-2`:** `if len(errs) > 0 { return errorSort(errs) }` immediately after augment loop when `errs` is still empty ([research/03](03-goyang-fork-behaviors.md) — commit `627bd94` removed post-augment `GetErrors()` collection).
5. `FixChoice()` on all modules.
6. Collect errors only from modules with **unapplied** augments (`Augment(true)` + `GetErrors()`, `modules.go:387–391`).
7. `ApplyDeviate` errors appended (`modules.go:399–407`).

**Merge collisions:** `Entry.merge()` (`entry.go:1811–1844`) on `Dir[k]` already occupied:

- Appends duplicate error to parent `Errors`.
- **Winner** stays in `Dir[k]`; **loser** moved to `Collisions[k]` on upstream master / collision PR (`entry_test.go:775–816` documents that `Process()` does **not** return these errors).

### 3.4 Augment target missing

`Entry.Augment` (`entry.go:1355–1383`): if `Find` fails, records `augment %s not found` only when `addErrors == true`; leaves augment in `e.Augments` for retry.

### 3.5 Read-time vs process-time errors

`Modules.Read` / parse failures return a single `error` and stop `yangentry.parse` before `Process()` (`build_yang.go:54–68`). IO and lexer failures are fail-fast; semantic issues are mostly non-fatal strings unless returned from `Process()`.

---

## 4. schema-server: goyang error handling and logging

**Primary sources:** `/home/mava/projects/schema-server/pkg/schema/helpers.go`, `schema.go`.

| Stage | Behavior |
| --- | --- |
| `readYANGFiles` | `modules.Read` per file — **any read error fails load immediately** (`helpers.go:57–60`). |
| `modules.Process()` | If `len(errors) > 0`, formats bullet list, **`sc.log.Error(e, "yang processing error")` per error**, returns wrapped `fmt.Errorf` (`helpers.go:63–71`). |
| Success path | Builds synthetic `__root__`, `ToEntry` per module (`schema.go:68–81`), `buildReferencesAnnotation` (leafref workarounds — [research/03](03-goyang-fork-behaviors.md)). |

Implications for yang-go:

- schema-server today is **fail-fast** on any `Process()` error string; it does **not** inspect per-entry `GetErrors()` for merge collisions.
- Hidden merge duplicate errors are intentionally **not** in `Process()` output (sdcio fork + goyang design); IOS-XR loads rely on that.
- Logging is application-owned (matches ticket 06); library must return structured diagnostics only.
- Post-compile, schema-server implements multi-module lookup, choice/case skipping, and leafref resolution because goyang lacks prefix-aware `Dir` and resolved leafrefs.

---

## 5. RFC 6020 / 7950 / 8525: MUST vs SHOULD violations vendors commonly break

### 5.1 RFC 7950 (YANG 1.1) — compiler-relevant

| RFC section | Normative strength | Common vendor / tooling drift |
| --- | --- | --- |
| §6.1.3 double-quoted escapes | 1.1: backslash MUST NOT be followed by other chars | 1.0 modules often contain undefined escapes; vendors treat literally ([research/01](01-rfc-errata-and-yang10-vs-11.md)) |
| §14 canonical statement order | RECOMMENDED (“SHOULD”-level readability) | Widespread out-of-order statements; pyang flags only with `--canonical` |
| §7.17 augment | MUST NOT duplicate same **module** local name; conditional `when` for cross-module mandatory **config** | goyang/local-name `Dir` treats many cross-module cases as duplicates; unconditional mandatory augments exist in old models |
| §7.13 / §6.4.1 | Namespace of instantiated nodes from `uses` | Local-name-only maps (goyang, yang-parser) break multi-namespace siblings |
| §9.4.6 `pattern` | XSD 1.0 semantics | Vendor-specific regex dialects, `^...$`, `regexp-posix` ([research/02](02-xsd-regex-vs-re2.md)) |
| §9.9.3 `leafref` path | `path-arg` ABNF strict; errata [5617](https://www.rfc-editor.org/errata/eid5617) proposes `deref()` in paths | pyang / vendors accept `deref()` in path strings ([research/01](01-rfc-errata-and-yang10-vs-11.md)) |
| §9.9.1 `require-instance` on derived types | Built-in only in RFC text; errata [6031](https://www.rfc-editor.org/errata/eid6031) | Common on typedef chains; verifier suggests **warning** + allow |
| §8.1 referential integrity | Errata [9005](https://www.rfc-editor.org/errata/eid9005): applies when `require-instance` true | Vendors ship broken leafrefs; ticket 06 “contained” policy |
| §12 YANG 1.0/1.1 `import`/`include` rules | MUST / MUST NOT version coexistence | Import without revision, orphan submodules (goyang [#189](https://github.com/openconfig/goyang/issues/189)) |

### 5.2 RFC 6020 (YANG 1.0)

| RFC section | Note |
| --- | --- |
| §7.15 augment mandatory | 1.0: augment to other module MUST NOT add mandatory nodes (stricter than 1.1 conditional rule) |
| §7.12 `uses` | `augment` under `uses` is `0..n` in the RFC 6020 substatement table ([research/03](03-goyang-fork-behaviors.md) caveats) — upstream goyang enforced `0..1` until sdcio fork |
| §6.1.3 strings | Undefined escape behavior — compilers often accept literal backslashes |

### 5.3 RFC 8525 (YANG Library)

RFC 8525 is primarily a **server instrumentation** model (module inventory, features, deviations), not a YANG module syntax checker.

Compiler-adjacent normative snippets:

- §2 (`ietf-yang-library`): deviation module “MUST be present” in the library’s module list for advertised deviations (deployment/conformance, not parse-time).
- YANG 1 modules: “SHOULD NOT be more than” one revision per module name in the library tree — mirrors multi-revision import semantics in RFC 7950 §7.1.5.

yang-go should treat RFC 8525 as **downstream consumer** expectations (what schema-server advertises), not as a source of lexer rules. Duplicate namespace / revision policy nonetheless affects whether a compiled set is “library coherent.”

---

## 6. yang-go alignment (ticket 06 decisions)

From [issues/06-compile-pipeline-and-semantic-model.md](../issues/06-compile-pipeline-and-semantic-model.md):

| Topic | Decision |
| --- | --- |
| Diagnostic transport | Structured list; library does not log |
| Completion | Single compile collects all diagnostics |
| Schema availability | Any **error-severity** diagnostic ⇒ `nil` schema unless tolerant policy downgrades |
| Tolerance classes | Harmless → warn + accept in tolerant; Contained → warn + fallback; Fatal → always block |
| schema-server default | Tolerant mode on; strict library default |

Ticket 09 supplies the **per-rule** mapping into those classes.

---

## 7. Proposed diagnostic shape (synthesis)

Combine pyang’s provenance, yrepo’s typed codes + byte ranges, and ticket 06 policy:

```text
Diagnostic {
  severity: Error | Warning | Info
  code:     DiagnosticCode (stable string, non-exhaustive enum)
  message:  human-readable
  location: { file, line, column, byte_range }   // column/range: yrepo-style
  path:     optional schema path / statement path
  uses_chain: optional[]Location                  // pyang uses_pos
  related:  optional[]DiagnosticCode             // suppression / causality
}
```

**Recovery strategy (recommended):**

| Pass | On error-severity in strict mode | In tolerant mode (per-rule overrides) |
| --- | --- | --- |
| Parse file | Record diagnostic; AST best-effort for that file; continue other files | Same, unless fatal parse |
| Link imports | Unresolved import: block in strict; tolerant may skip module | Rule `LEN_UNRESOLVED_IMPORT` |
| Expand uses/augment | Missing grouping: error subtree skip (pyang-style) | — |
| merge / duplicate names | Error if same `(namespace, name)` under parent | yrepo-style: allow cross-namespace; retain collisions list |
| leafref resolve | Error in strict | Warn + `UnresolvedLeafref` type fallback (ticket 06) |

**Cross-module blocking:** One module’s fatal diagnostics should not prevent **parsing** siblings, but ticket 06 says the **schema set** is `nil` if any error-severity remains after policy — schema-server loads a single named schema bundle, so it still fails the request, but diagnostics list should include **all** modules’ issues in one response (improvement over goyang early `Process()` return).

---

## 8. Candidate lenient rules table

Severity columns: **strict** = default yang-go; **tolerant** = `schema-server` default expectation. Recovery describes what the compiler still does when tolerant downgrades.

| Rule ID | RFC / errata ref | Strict severity | Tolerant severity | Recovery action | Evidence |
| --- | --- | --- | --- | --- | --- |
| `LEN_AUGMENT_MERGE_COLLISION` | RFC 7950 §7.17 (same-module duplicate only); §7.13 namespaces | Error if same `(instance_ns, name)` collide ambiguously | Warning | Keep winner in primary child map; index losers in `Collisions` / qualified lookup ([yrepo skips cross-file dup check](https://github.com/trislu/yrepo/blob/v0.7.3/src/compile.rs); goyang `Collisions` `entry.go:1838–1841`; [research/03](03-goyang-fork-behaviors.md) schema-server PR #178 / IOS-XR `um-*`) | |
| `LEN_CROSS_NS_SAME_LOCAL_NAME` | RFC 7950 §7.13, §7.17 | Error (if lookup ambiguous without prefix) | Info/warning | Require `namespace`-qualified navigation API; do not merge distinct namespaces into one map key | goyang #5; ticket 04 / yrepo `instance_module` |
| `LEN_UNRESOLVED_LEAFREF` | RFC 7950 §9.9.3; errata 9005 | Error | Warning | Keep leaf; mark `leafref` unresolved; no target type for conversion (ticket 06 contained) | schema-server manual resolution [research/03](03-goyang-fork-behaviors.md); yrepo `UnresolvedLeafref` |
| `LEN_LEAFREF_DEREF_PATH` | Errata 5617 (non-normative today) | Error | Warning | Parse/store path text; skip static target resolution for `deref()` segments | [research/01](01-rfc-errata-and-yang10-vs-11.md); pyang vendor behavior |
| `LEN_REQUIRE_INSTANCE_ON_DERIVED` | Errata 6031 | Error | Warning | Accept restriction on typedef-derived `leafref` / `instance-identifier` | Errata verifier text |
| `LEN_PATTERN_VENDOR_REGEX` | RFC 7950 §9.4.6 XSD 1.0 | Error on compile failure | Warning | Try XSD translation; optional POSIX / strip `^$` / unescape `\/` flags ([research/02](02-xsd-regex-vs-re2.md)) | goyang skips pattern validation; vendor models |
| `LEN_CANONICAL_STMT_ORDER` | RFC 7950 §14 RECOMMENDED | Info (strict off) / Warning with `--canonical` equivalent | Ignored | Full parse | pyang `UNEXPECTED_KEYWORD_CANONICAL*` only if `ctx.canonical` |
| `LEN_YANG10_UNKNOWN_ESCAPE` | RFC 6020 §6.1.3 unspecified; RFC 7950 §6.1.3 MUST NOT (1.1) | Error in 1.1 | Warning in 1.0 tolerant | Treat as literal char in 1.0 | [research/01](01-rfc-errata-and-yang10-vs-11.md) |
| `LEN_DUPLICATE_NAMESPACE` | Unique namespace per module (RFC 7950 §7.1.3-style invariant) | Error | Warning | Compile modules; flag library incoherence | pyang `DUPLICATE_NAMESPACE` level 1; goyang #198 silent |
| `LEN_UNAPPLIED_AUGMENT` | RFC 7950 §7.17 target MUST exist | Error | Warning | Leave augment in pending list; omit nodes from tree | goyang `Augment(true)` (`entry.go:1366–1372`); yrepo `AugmentTargetNotFound` |
| `LEN_DEVIATE_NOT_SUPPORTED_IGNORE` | RFC 7950 §7.20.3 | Error (node removed) | Warning / info | Retain subtree (deviation as annotation) | goyang `IgnoreDeviateNotSupported` (`options.go:36–40`) |
| `LEN_SUBMODULE_CIRCULAR_INCLUDE` | Submodule graph SHOULD be acyclic | Error | Warning | Break cycle; process submodule once | goyang `IgnoreSubmoduleCircularDependencies` |
| `LEN_XPATH_VENDOR_FUNCTION` | RFC 7950 §10 | Error in strict XPath | Warning | Allow non-standard function names in parse-only store | pyang `extra_xpath_functions` if not `ctx.strict` (`xpath.py:165–169`) |
| `LEN_AUGMENT_MANDATORY_CROSS_MODULE` | RFC 7950 §7.17 (1.1 conditional); RFC 6020 §7.15 stricter | Error | Warning | Keep nodes; surface in conformance report | pyang `AUGMENT_MANDATORY` level 1 |
| `LEN_REVISION_STMT_ORDER` | RFC 6020/7950 revision ordering | Warning | Ignored | Parse | pyang `REVISION_ORDER` level 4 |
| `LEN_ORPHAN_SUBMODULE` | RFC 7950 §5.1 submodule belongs-to | Error | Warning | Skip submodule processing | goyang #189 |
| `LEN_TYPEDEEF_IN_UNIMPORTED_SUBMODULE` | RFC 7950 §5.1 scoping (1.1 flat scope) | Error in strict | Warning in tolerant 1.1 | Resolve from sibling submodule scope | goyang #239 |
| `LEN_DUPLICATE_KEY_DEFAULT` | RFC 7950 §7.6 | Warning | Ignored | Strip default on key leaf | pyang `KEY_HAS_DEFAULT` level 4 |
| `LEN_MODULE_FILENAME_MISMATCH` | NETMOD practice / RFC 7950 §5.2 naming | Error | Warning | Parse module under declared name | pyang `BAD_MODULE_NAME` vs `WBAD_*` (`context.py:86–98`) |

---

## 9. Top 10 lenient rule candidates (priority for v1)

1. **`LEN_AUGMENT_MERGE_COLLISION`** — Cross-namespace / cross-module augment local-name collisions; retain losers (goyang `Collisions`, yrepo skip cross-file dup, schema-server IOS-XR).
2. **`LEN_CROSS_NS_SAME_LOCAL_NAME`** — Prefix-aware compiled tree instead of goyang `Dir` local keys (foundational; pairs with #1).
3. **`LEN_UNRESOLVED_LEAFREF`** — Contained error → warning + unset target (ticket 06; schema-server `references.go`).
4. **`LEN_LEAFREF_DEREF_PATH`** — Accept `deref()` in paths (errata 5617; de-facto vendor syntax).
5. **`LEN_PATTERN_VENDOR_REGEX`** — XSD default + optional POSIX / anchor leniency ([research/02](02-xsd-regex-vs-re2.md)).
6. **`LEN_REQUIRE_INSTANCE_ON_DERIVED`** — Errata 6031 warning posture.
7. **`LEN_DUPLICATE_NAMESPACE`** — Flag incoherent sets without silent acceptance (goyang #198).
8. **`LEN_UNAPPLIED_AUGMENT`** — Warn when augment target never resolves (submodule ordering issues; goyang #265).
9. **`LEN_DEVIATE_NOT_SUPPORTED_IGNORE`** — Mirror goyang deviation option for multi-target servers.
10. **`LEN_CANONICAL_STMT_ORDER`** — RFC 7950 §14 is RECOMMENDED only; do not fail vendor modules on statement order.

---

## 10. Open questions for grilling (ticket 09)

1. Should tolerant mode ever return a **non-nil** schema when error-severity diagnostics remain (ticket 06 says no) — i.e. tolerant only **reclassifies** severities, never returns partial trees?
2. Exact duplicate policy under a parent: align pyang `(module, name)`, yrepo `(origin_module, file)`, or RFC 7951 qualified names?
3. Whether `LEN_AUGMENT_MERGE_COLLISION` and `LEN_CROSS_NS_SAME_LOCAL_NAME` merge into one namespace-qualified collision rule in the spec API.
4. Column/byte span requirements in v1 diagnostics (yrepo has bytes; pyang line-only; goyang file:line in strings only).

---

## Sources (index)

| Source | Path or URL |
| --- | --- |
| pyang `error.py` | `/home/mava/projects/newschemaserver/.venv/lib/python3.12/site-packages/pyang/error.py` |
| pyang `statements.py` | same venv `pyang/statements.py` |
| pyang `context.py` | same venv `pyang/context.py` |
| pyang `grammar.py` | same venv `pyang/grammar.py` |
| pyang `pyang_tool.py` | same venv `pyang/scripts/pyang_tool.py` |
| yrepo `diag.rs` | `https://raw.githubusercontent.com/trislu/yrepo/v0.7.3/src/diag.rs` |
| yrepo `library.rs` | `https://raw.githubusercontent.com/trislu/yrepo/v0.7.3/src/library.rs` |
| yrepo `compile.rs` | `https://raw.githubusercontent.com/trislu/yrepo/v0.7.3/src/compile.rs` |
| goyang `entry.go` / `modules.go` | `/home/mava/projects/goyang/pkg/yang/` |
| goyang `yangentry` | `https://raw.githubusercontent.com/openconfig/goyang/v1.6.3/yangentry/build_yang.go` |
| sdcio fork `modules.go` | `https://raw.githubusercontent.com/sdcio/goyang/ba81f1d/pkg/yang/modules.go` |
| schema-server | `/home/mava/projects/schema-server/pkg/schema/helpers.go`, `schema.go` |
| RFC 7950 §7.17, §14 | `https://www.rfc-editor.org/rfc/rfc7950` |
| RFC 8525 | `https://www.rfc-editor.org/rfc/rfc8525` |
| Prior research | [03-goyang-fork-behaviors.md](03-goyang-fork-behaviors.md), [04-prior-art-compiled-tree-apis.md](04-prior-art-compiled-tree-apis.md), [01-rfc-errata-and-yang10-vs-11.md](01-rfc-errata-and-yang10-vs-11.md), [02-xsd-regex-vs-re2.md](02-xsd-regex-vs-re2.md) |