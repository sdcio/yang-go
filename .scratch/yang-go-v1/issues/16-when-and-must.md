# 16: `when` and `must` expressions

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller gets each expression as original text and as an XPath AST whose names already carry their namespaces. Nothing is evaluated.

**Blocked by:** 10 (Augments)

**Status:** resolved

- [x] The full XPath 1.0 grammar is parsed; a syntax error in an expression is reported at a useful position
- [x] Prefixed names resolve through the defining module; unprefixed names use the context node for each statement kind, as recorded in ticket 08 of the decision map
- [x] The same grouping used in two modules gives each use the right namespaces
- [x] Error messages and tags on `must` are exposed, and a `must` that a `refine` adds (recorded by ticket 09) is on its target
- [x] `when` on a `uses` or `augment` is available on the nodes it creates
- [x] Fixtures under both policies cover `XPathNonStandardFunction`, `XPathFunctionArity`, `XPathFunctionRequiresYang11` and `XPathUnprefixedAtRoot`

## Comments

- The parser is `internal/xpath`; `yang/expression.go` finds the context node, checks names and functions, and shares equal trees. `xpath.PathExpr` got `Start` and `xpath.Step` got `Test` and `Target`, and `xpath.FilterExpr` is new, because the documented tree could not express `current()/../a`, `text()` or `(a | b)[1]`.
- `yang/conditions.go` has `statementsOf` and `addConditions`, for all tickets that need the statements that hold for a node. A `uses` or `augment` that adds no nodes leaves no trace in `compiler.conditions`; `checkConditions` checks its `when`.
- A prefix always has the meaning that it has in the file, as decided in ticket 08 of the decision map. In a grouping, the file's own prefix thus means the module of the grouping, and does not match the nodes when another module uses the grouping.
- The local SR Linux set has 651 `when` and 1091 `must` expressions on its nodes. Neither these nor those of SR OS 25.7.R1, Arista EOS 4.31.1F and 4.33.0F, Juniper 24.2R1.17 `junos` and the IETF modules give any finding. Compared with the same machine before, SR Linux takes about 15 ms and 2.3 MB of live heap more.
