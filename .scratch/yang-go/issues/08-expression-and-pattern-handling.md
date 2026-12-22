Type: grilling
Status: resolved
Blocked by: 02

## Question

How much of the XPath and pattern machinery does the compiler own? Decide: whether `leafref` `path`, `when` and `must` expressions are only parsed and bound to the schema, or also evaluated over a subset of XPath 1.0 and the YANG 1.1 functions; the parser and AST shape for expressions; and the approach to `pattern` (translation to RE2, a custom engine, or reject untranslatable constructs), using the findings from ticket 02.

## Answer

Decided by the user:

- **Compile-time scope for `when` and `must` (Q1):** parse into an immutable XPath 1.0 AST, bind every `prefix:name` QName to its resolved `(namespace, local name)` using the defining module's prefix map, and validate function names against XPath 1.0 plus the YANG 1.1 functions. Location steps are not statically validated against the schema tree. There is never runtime evaluation: executing XPath over instance data stays out of scope (see map.md).
- **XPath AST package and shape (Q5):** the AST lives in a dedicated `xpath` subpackage as a closed `Expr` interface with concrete node structs (`BinaryExpr`, `UnaryExpr`, `PathExpr`, `Step`, `Predicate`, `FuncCall`, `Literal`, `Number`, `VarRef`). Names carry a resolved `QName{Namespace, Prefix, Local}`, where `Prefix` is the prefix as written (empty when unprefixed). The YANG variable binding set is empty (RFC 7950 §6.4.1), but `VarRef` stays in the grammar.
- **`if-feature` expressions (Q4):** exposed as a parsed boolean AST (`FeatureRef` with resolved `(module, name)`, `Not`, `And`, `Or`) alongside the interned raw text from ticket 06, so callers can inspect feature dependencies without re-parsing.
- **Function diagnostics (Q6, Q10):** three cases, expression text and AST always kept, per-code policy overrides always apply:

  | Case | Code | `Strict` | `Tolerant` |
  | --- | --- | --- | --- |
  | YANG 1.0 module uses a 1.1 function (e.g. `derived-from()`) | `XPathFunctionRequiresYang11` (new) | Warning | Warning |
  | Function unknown to both XPath 1.0 and YANG 1.1 | `XPathNonStandardFunction` | Error | Warning |
  | Known function, wrong argument count | `XPathFunctionArity` (new) | Error | Warning |

  The middle row is ticket 09's existing rule, unchanged. A YANG 1.0 schema collected from the wild and using 1.1 functions must still compile, hence warning-only in both modes.
- **Prefix scoping (Q7, Q11, Q12):** prefixed names resolve in the defining module's import prefix map. Unprefixed names take the namespace of the expression's context node (RFC 7950 §6.4.1), determined per statement kind (RFC 7950 §7.21.5, errata 4794 and 5807):
  - `when`/`must` on a data node: the node itself.
  - `when` on a `uses`, `choice`, or `case`: the closest ancestor data node.
  - `when` directly on an `augment`: the augment's target node, or its closest ancestor data node.
  - Inside a grouping: prefixed names keep the grouping's defining module; unprefixed names take the context node at the `uses` site.
  - In a `typedef` holding a `leafref` path: the referencing leaf/leaf-list (or `uses` site, if inside a grouping).

  The bound `xpath.Expr` is stored per compiled node. One case is genuinely undefined by the RFC: when the context node is the document root (e.g. `when` on a top-level `choice`, on a `uses` at top level, or on an `augment` of a top-level `choice`), the root has no namespace for unprefixed names to inherit. Fallback: the module of the top-level `choice`, the module containing the `uses`, or the augment target's module, plus an `Info` diagnostic `XPathUnprefixedAtRoot` (new, never blocking).
- **`leafref` paths (Q2, Q8):** a dedicated `LeafrefPath` type, separate from the general XPath AST, matching the tighter RFC 7950 §9.9.2 grammar:
  - `Raw string`: original path text, always kept (ticket 06).
  - `Absolute bool`.
  - `Steps []LeafrefStep`: each step is either a parent step (`..`) or `(Namespace, Prefix, Local)` with `Predicates`.
  - `LeafrefPredicate`: `KeyNamespace`, `KeyLocal`, and `CurrentPath []LeafrefStep` for `[key = current()/...]` predicates.
  - `Target`: the resolved `*Leaf` or `*LeafList`, skipping transparent `choice`/`case` nodes (RFC 7950 §9.9.2); `nil` when unresolved in `Tolerant` mode or when the path goes through `deref()` (ticket 09, `LeafrefDerefInPath`).
- **Patterns (Q3, Q9):** a pure-Go `xsd2re2` translator targets Go's `regexp` (RE2); no custom regex engine. Counted repeats above RE2's compile limits are untranslatable.
  - Patterns compile eagerly during `Compile()`, so all pattern diagnostics surface at compile time and the compiled tree stays lock-free.
  - The translator itself stays internal (`internal/xsd2re2`) in v1.
  - Compiled `Pattern` exposes `Raw` (XSD text), `RE2` (translated text), `Regexp *regexp.Regexp`, `InvertMatch`, `Active`, `ErrorMessage`, `ErrorAppTag`, and `MatchString(s string) bool`, which honours `InvertMatch` and returns `true` when the pattern is inactive.
  - Retry and inactivation behaviour on untranslatable patterns remains ticket 09's `PatternLenient` rule.
