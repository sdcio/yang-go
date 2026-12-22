# 16: `when` and `must` expressions

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller gets each expression as original text and as an XPath AST whose names already carry their namespaces. Nothing is evaluated.

**Blocked by:** 10 (Augments)

**Status:** ready-for-agent

- [ ] The full XPath 1.0 grammar is parsed; a syntax error in an expression is reported at a useful position
- [ ] Prefixed names resolve through the defining module; unprefixed names use the context node for each statement kind, as recorded in ticket 08 of the decision map
- [ ] The same grouping used in two modules gives each use the right namespaces
- [ ] Error messages and tags on `must` are exposed, and a `must` that a `refine` adds (recorded by ticket 09) is on its target
- [ ] `when` on a `uses` or `augment` is available on the nodes it creates
- [ ] Fixtures under both policies cover `XPathNonStandardFunction`, `XPathFunctionArity`, `XPathFunctionRequiresYang11` and `XPathUnprefixedAtRoot`
