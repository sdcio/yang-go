Type: grilling
Status: resolved
Blocked by: 01

## Question

What is the error and diagnostics model, and what does lenient mode permit? Decide: the error type and its fields (file, line, column, span, severity, code); the error-recovery strategy (continue after errors, or stop per module); the list of opt-in lenient flags and the RFC clause each one relaxes; and whether errors on one module block the rest of the schema set.

## Answer

Decided by the user:

- **Diagnostic shape (Q1):** a stable value returned in a list, never logged by the library.
  - `Severity`: `Error`, `Warning`, or `Info`.
  - `Code`: a `DiagnosticCode` (Q3).
  - `Message`: fully formatted text, ready to log. No structured message arguments in v1.
  - `Location`: file path or URI, 1-based line, 1-based column counted in Unicode code points from the start of the line, and an optional byte span `[start, end)` into the file when the parser has offsets (Q12). Module is also recorded when known.
  - `Statement`: keyword of the offending statement (e.g. `leafref`, `augment`), when applicable.
  - `Path`: schema path to the node, when the diagnostic is semantic.
  - `UsesChain`: zero or more extra locations for `uses` expansion provenance (pyang-style `uses_pos`).
  - `Related`: optional secondary locations or paths (e.g. leafref target, collision partner).
- **Severity and success (Q2):** `Warning` and `Info` never fail a compile. Only a remaining `Error`-severity diagnostic does. Success returns a non-nil immutable schema plus the full diagnostic list; failure returns a `nil` schema plus the full list. There is no partial schema in v1.
- **Codes (Q3):** a typed Go enum `DiagnosticCode` with one stable serialization per code (snake_case string; Go identifiers in CamelCase). Callers match on the enum. The v1 set has tens of codes, not hundreds; rare cases share a generic code plus message detail until a corpus needs a dedicated code.
- **Recovery (Q4):** one compile collects as much as safely possible and never stops the whole schema set on the first error.
  - Parse: a syntax error is recorded and only that file (or the broken subtree, if the parser recovers) is skipped; other files still parse.
  - Per module: a fatal link/expand failure skips dependents of the broken part only; siblings continue.
  - Per subtree: a contained failure (e.g. a bad typedef under one container) keeps siblings and continues the pass.
- **Cross-module behavior (Q5):** diagnostics are always collected across every module. Only the output tree is gated: a successful tree exists only when zero error-severity diagnostics remain after policy. `schema-server` logs the diagnostics; the library logs nothing (ticket 06).
- **Tolerance configuration (Q6):** a `CompilePolicy` on the compile options with a `Mode` (`Strict`, the library default, or `Tolerant`, for `schema-server`) and per-code overrides `map[DiagnosticCode]RuleAction` (`Default`, `ForceError`, `ForceWarning`, `ForceInfo`). `Tolerant` only downgrades the rules listed below from error to warning and applies each rule's documented recovery; it never returns a partial tree while errors remain, and there is no per-vendor code. Recovery is tied to the rule, not the vendor.
- **Duplicate children (Q7/Q7b):** children under a parent are keyed by `(namespace URI, local name)`.
  - Same local name in different namespaces (e.g. `/ietf:interface` beside `/srlinux:interface`) is valid YANG: allowed silently, no diagnostic.
  - Duplicate qualified name — same namespace and same local name under the same parent (`DuplicateChildName`) — is an `Error` in both modes.
  - There is no separate augment-merge-collision leniency code; qualified children make it unnecessary.
- **Tolerant preset (Q8, Q11b):** these codes are `Error` in `Strict` and `Warning` in `Tolerant`:

  | Code | RFC / errata | Tolerant recovery |
  | --- | --- | --- |
  | `DuplicateImplementedRevision` | RFC 8525 §4; RFC 7950 §5.6.5 | Keep the newest revision in the set |
  | `UnresolvedLeafref` | RFC 7950 §9.9.3; errata 9005 | Keep the leaf; target type unresolved |
  | `LeafrefDerefInPath` | errata 5617 | Store path text; no static resolve for `deref()` segments |
  | `RequireInstanceOnDerivedType` | errata 6031 | Accept on typedef-derived `leafref` / `instance-identifier` |
  | `PatternLenient` | RFC 7950 §9.4.6 | See pattern rule below |
  | `UnappliedAugment` | RFC 7950 §7.17 | Omit augmented nodes; augment stays on record |
  | `AugmentMandatoryCrossModule` | RFC 6020 §7.15; RFC 7950 §7.17 | Keep the nodes |
  | `XPathNonStandardFunction` | RFC 7950 §10 | Keep expression text; syntax checked only |
  | `XPathFunctionArity` | RFC 7950 §10 | Keep expression text and AST (ticket 08) |
  | `SubmoduleCircularInclude` | RFC 7950 §5.1 | Break the cycle; process each submodule once |
  | `OrphanSubmodule` | RFC 7950 §5.1 | Skip that submodule |
  | `TypedefInUnincludedSubmodule` | RFC 7950 §5.1 | Resolve from the flat YANG 1.1 submodule scope |
  | `Yang10UnknownStringEscape` | RFC 6020 §6.1.3 | YANG 1.0 modules only: literal backslash |
  | `DuplicateModuleNamespace` | unique namespace per module | Compile all modules; flag the incoherent set |
  | `DefaultViolatesRestriction` (added by ticket 11) | RFC 7950 §7.3.4, §7.6.4, §7.7.4 | Keep the default as written |

  `DeviateNotSupportedRetained` (Q10, RFC 7950 §7.20.3) is `Warning` in `Tolerant`, which keeps the nodes annotated `DeviatedNotSupported`. `Strict` removes the nodes and emits no diagnostic, because `deviate not-supported` is valid YANG. _(Corrected during `/to-spec`: the table listed it as an `Error` in `Strict`.)_

  Not in the preset, so `Error` in both modes: fatal parse errors, import with no module in the set, unknown type or identity, duplicate qualified child (above), and any failure whose structure would have to be guessed (ticket 06 fatal tier).
  Default `Info` in both modes (never blocking): `CanonicalStatementOrder` (RFC 7950 §14 is RECOMMENDED only), `RevisionStatementOrder`, `KeyLeafHasDefault`, and `XPathUnprefixedAtRoot` (RFC 7950 §6.4.1 leaves the root context node undefined; see ticket 08).
- **Patterns (Q9b):** one rule, `PatternLenient`, enabled by `Tolerant` — not three separate flags. In `Strict`, a pattern that XSD 1.0 translation cannot compile to RE2 is an error. In `Tolerant`, the compiler strips a leading `^` and trailing `$`, unescapes `\/`, and retries; if it still cannot compile, it warns, keeps the leaf type, and marks the pattern inactive. XSD-only translation remains the default in both modes (research/02).
- **XPath functions (ticket 08):** `XPathFunctionRequiresYang11` (new) is `Warning` in both modes — a YANG 1.0 module using a 1.1 function must still compile; the expression text and AST are kept. `XPathFunctionArity` (new) joins the Tolerant preset table above. `XPathUnprefixedAtRoot` (new) is `Info` in both modes. Per-code overrides apply to all three.

Detail in [research/09](../research/09-diagnostics-and-vendor-leniency.md).
