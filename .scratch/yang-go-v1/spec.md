# Spec: yang-go v1

Status: resolved

Sources: the architecture and API documents under `docs/`, the ADRs, `GLOSSARY.md`, and the resolved decision tickets on the [wayfinder map](../yang-go/map.md). Where this spec is silent, those documents apply.

## Problem Statement

`schema-server` compiles vendor YANG models with a fork of `goyang`. The fork's output is one generic entry type with untyped side maps, so `schema-server` has to rebuild what a YANG compiler should provide: a synthetic root node, leafref target resolution, reverse references, `choice`/`case` skipping, prefix resolution, and scraping of `must`, `if-feature` and `presence`. Same-named nodes from different modules can be confused, some malformed input causes a panic, and errors are hard to trace to a source position.

Maintainers want a compiler that follows the YANG RFCs, copes with real vendor models, explains what is wrong with a model, and gives callers a typed schema they can navigate directly.

## Solution

`yang-go` is a pure-Go library with one main entry point. A caller passes a **Schema Set** and a **Compile Policy**, and receives an immutable **Compiled Schema Tree** plus every **Diagnostic** found in the run. If any error remains, there is no tree, only diagnostics.

The tree has typed nodes, lookup by **Qualified Name**, separate **Schema View** and **Data View** navigation, resolved types and leafrefs, **Reverse Leafrefs**, and **Feature Views** that filter by enabled features without recompiling. `Strict` policy follows the RFCs; `Tolerant` accepts a fixed list of known vendor quirks and reports each one.

## User Stories

### Building a Schema Set

1. As a library user, I want to supply modules through a standard Go file system, so that I can compile from disk, embedded files or memory.
2. As a library user, I want to tag each module as an **Implemented Module** or **Import-Only Module**, so that the tree holds only what the device implements.
3. As a library user, I want a helper that scans a directory into a Schema Set, so that simple cases need little code.
4. As a library user, I want Import-Only Modules to supply typedefs, groupings, identities, extensions and features without adding data nodes or augments, so that imports do not pollute the tree.
5. As a library user, I want submodules found and linked automatically, so that I do not list them separately.
6. As a library user, I want an import without a revision to use the newest revision in the set, so that the result is predictable.
7. As a library user, I want conflicting implemented revisions of one module reported, so that I never compile an ambiguous set unknowingly.
8. As a library user, I want YANG 1.0 and 1.1 modules in the same set, within the RFC's cross-version rules, so that I can compile real device model sets.

### Compiling

9. As a library user, I want to compile a whole Schema Set in one call, so that I do not manage compiler phases.
10. As a model author, I want version-specific lexical and grammar rules applied per module, so that each module is judged by the YANG version it declares.
11. As a model author, I want `uses` expanded with `refine` and nested `augment`, so that groupings behave as the RFC describes.
12. As a model author, I want names inside a grouping resolved where the grouping is defined, so that using it from another module does not change its types.
13. As a model author, I want each expansion of a grouping to be independent, so that a `refine` or deviation in one place does not leak into another.
14. As a model author, I want augments applied in dependency order, so that an augment can target nodes added by another augment.
15. As a model author, I want deviations from Implemented Modules applied, so that the tree reflects the device.
16. As a model author, I want a valid `deviate not-supported` to remove its target under `Strict` without a diagnostic, so that correct deviation modules compile cleanly.
17. As a `schema-server` maintainer, I want `Tolerant` to keep such nodes, marked and with a warning, so that data for them can still be recognised.
18. As a library user, I want the unresolved source statements available on request, so that tooling can inspect the original text.
19. As a library user, I want source statements dropped by default, so that memory use stays low.

### Navigating

20. As a library user, I want each node kind to be its own Go type, so that only relevant properties are available.
21. As a library user, I want to look up a child by namespace and local name, so that the result is exact.
22. As a library user, I want lookup by local name alone to return all matches, so that I handle ambiguity myself.
23. As a library user, I want same-named nodes from different namespaces to coexist silently, so that valid models are not rejected.
24. As a library user, I want to find a node by an RFC 7951 path, so that I can use paths from JSON-encoded data.
25. As a library user, I want an ambiguous unqualified path to return a typed error listing the candidates, so that nothing is picked for me.
26. As a library user, I want a node to produce its canonical data and schema paths, so that they can be stored and looked up again.
27. As a library user, I want the Data View to skip `choice` and `case`, including nested choices, so that navigation matches instance data.
28. As a library user, I want the Schema View to keep `choice` and `case`, so that I can enforce or display them.
29. As a library user, I want shorthand cases to appear as real cases, so that I need no special handling.
30. As a library user, I want RPCs, actions and notifications fully compiled, so that I can use their inputs and outputs like other schema nodes.
31. As a library user, I want RPC and action input and output always present, so that I need no nil checks.
32. As a library user, I want to resolve a prefix within a module, so that I can interpret prefixed names correctly.
33. As a library user, I want children in a stable order, so that generated output is reproducible.
34. As a library user, I want list keys, uniqueness, ordering and size limits exposed, so that I can build and check list entries.
35. As a library user, I want presence, mandatory, config, status, units and descriptions exposed as typed properties, so that I never search an untyped map.
36. As a library user, I want to see which grouping, augment and deviations shaped a node, so that I can explain where it came from.

### Types, identities and leafrefs

37. As a library user, I want the **Effective Type** of a leaf, so that I can convert values without walking typedefs.
38. As a library user, I want each typedef level preserved, so that I can show the type as the author wrote it.
39. As a library user, I want exact numeric range bounds, so that 64-bit and decimal limits lose no precision.
40. As a library user, I want patterns compiled with XSD semantics, so that they match what the model author meant.
41. As a library user, I want inverted patterns and their error messages honoured, so that validation gives the intended result.
42. As a library user, I want to ask whether an identity is derived from another, with separate self-exclusive and self-inclusive checks, so that they match the YANG functions.
43. As a library user, I want an identityref to expose all its bases, so that I can check values under YANG 1.1 rules.
44. As a library user, I want a leafref to expose both its original path and its **Leafref Target**, so that I can navigate instance data and convert values.
45. As a library user, I want leafref chains followed to the final type, so that a leafref to a leafref converts correctly.
46. As a library user, I want a leaf to list the leafrefs that point at it, so that I can find dependants without a separate walk.
47. As a model author, I want every default checked against its type, so that invalid defaults are found at compile time.

### Expressions and features

48. As a library user, I want `when` and `must` parsed with namespaces already bound, so that my evaluator does not handle prefixes.
49. As a library user, I want the original expression text kept, so that I can display it or pass it on.
50. As a library user, I want no features hidden unless I ask, so that I can use the schema without knowing a device's features.
51. As a library user, I want a Feature View for a given set of features, so that one compiled schema serves many devices.
52. As a library user, I want conditional enums, bits and identities filtered too, so that values are judged by the enabled features.
53. As a library user, I want features that depend on other features evaluated correctly, so that views are accurate.
54. As a library user, I want extensions kept with their arguments and substatements, so that I can interpret vendor extensions myself.

### Diagnostics and policy

55. As a model author, I want all problems reported in one run, so that I do not fix them one at a time.
56. As a model author, I want a file, line and column for each problem, so that I can go straight to it.
57. As a model author, I want the chain of `uses` sites for a problem inside a grouping, so that I know which use caused it.
58. As a library user, I want stable typed diagnostic codes, so that I can react without matching message text.
59. As a library user, I want no tree when an error remains, so that I cannot use an incomplete schema by accident.
60. As a library user, I want strict RFC behaviour by default, so that leniency is always a deliberate choice.
61. As a `schema-server` maintainer, I want a tolerant preset, so that known vendor quirks do not stop a schema from loading.
62. As a library user, I want to override the severity of a single code, so that I can tune policy without a vendor-specific mode.
63. As an operator, I want every tolerated quirk reported, so that leniency is visible.
64. As a library user, I want malformed input to give diagnostics and never a panic, so that one bad model cannot crash my service.
65. As a library user, I want the library to write no logs, so that my application controls logging.

### Operating and maintaining

66. As a service developer, I want unlimited concurrent reads without locks, so that request handlers can share one schema.
67. As a service developer, I want large vendor schemas to compile quickly and use little memory, so that loading many is practical.
68. As a service developer, I want no CGO, so that builds and cross-compilation stay simple.
69. As a maintainer, I want pinned real-world model sets checked against expected results, so that behaviour changes are noticed.
70. As a maintainer, I want an optional comparison with `pyang`, so that mistakes shared by our own expectations can be found.

## Implementation Decisions

### Shape of the library

- The `yang` package, in `yang/`, holds the input model, compiler, policy, diagnostics and compiled schema. The public `yang/xpath` package holds the expression AST. The XSD-to-RE2 translator is internal.
- The public API follows the signatures in the API document. It requires Go 1.23 or newer, for iterators.
- Pure Go, no CGO, minimal dependencies.
- The compiled schema is deeply immutable. Nothing is computed lazily after compilation, so reads need no locks.

### Compile pipeline

- Nine ordered passes over the whole set: parse, link, collect feature conditions, resolve identities and typedefs, expand `uses`, apply augments, apply deviations, resolve leafrefs and run post-checks, freeze.
- Files can be parsed in parallel. The output and the order of diagnostics must not depend on scheduling.
- Failures are contained: a broken file or subtree is skipped and the rest continues, so one run reports as much as is safe.

### Tree and navigation

- Nodes are concrete types behind a sealed interface. The schema and its modules are not nodes.
- Children are keyed by namespace and local name. A duplicate key under one parent is always an error, even if feature conditions would keep the two apart.
- Paths use RFC 7951 module names with minimal qualification, and generated paths can be looked up again.
- In a Feature View, child lookups with no parent given start at the top level of the schema.

### Name and type resolution

- Type, grouping and identity names inside a grouping resolve where the grouping is defined (RFC 7950 §7.12).
- Unprefixed node names in XPath and leafref paths take the namespace of the context node, which for a grouping is at the `uses` site. These are two separate rules and must not share one lookup.
- An identityref value must be derived from all of its bases; a base is not itself a valid value.
- A default that is not valid for its type's kind is always an error. One that parses but breaks a range, length or pattern is an error under `Strict` and a warning under `Tolerant`.
- Identity cycles and leafref cycles are always errors.

### Expressions and patterns

- `when` and `must` are parsed, bound and checked for known functions. They are never evaluated, and their steps are not checked against the tree.
- Patterns are translated and compiled during compilation. `Tolerant` retries a failing pattern after removing common vendor mistakes, then marks it inactive if it still fails.

### Policy

- The architecture document's rule table is the complete list of what `Tolerant` relaxes. There is no vendor-specific code.
- A valid `deviate not-supported` produces no diagnostic under `Strict` and removes the target. Under `Tolerant` the target stays, is marked, and produces a warning.
- An unresolvable leafref under `Tolerant` keeps its leaf with no target.
- A `list` without data nodes (`EmptyList`), an `augment` that adds no nodes (`EmptyAugment`), an `input` or `output` without data nodes (`EmptyInputOutput`), a `deviate` substatement that only the substatement table allows (`MisplacedDeviateSubstatement`) and, in YANG 1.1, a `refine` without braces (`RefineWithoutBlock`) are errors under `Strict` and warnings under `Tolerant`. The list, `input` and `output` stay in the tree without children; the augment and the refine have no effect; the `deviate` substatement is applied as written.
- An `include` of a submodule revision that the set does not have (`IncludeRevisionMismatch`) and whitespace around an `if-feature` expression (`IfFeatureWhitespace`) are errors under `Strict` and warnings under `Tolerant`. The `include` gets another revision, as if it gave none; the whitespace has no effect.
- A `deviate delete` of the only `default` or `units` of a node with another argument (`DeviateDeleteMismatch`) is an error under `Strict` and a warning under `Tolerant`; the property is deleted.
- An unknown escape in YANG 1.0 (`Yang10UnknownStringEscape`), a plus sign in a `range` (`RangePlusSign`) and a byte order mark at the start of a file (`ByteOrderMark`) are warnings under both policies.
- Module sections in the wrong order are errors under both policies.
- `CanonicalStatementOrder` is reported at most once per source file, with the number of statements out of order.

### Memory and speed

- Types, patterns, namespaces and feature conditions are shared within a schema. Expanded nodes stay distinct but share immutable metadata.
- By default, nothing from parsing or intermediate passes stays reachable after the freeze.
- Targets on the SR Linux model set are under 1 second to compile and under 100 MB of live heap. The complete compiler takes about 225 ms and 18 MB (ticket 21).

## Testing Decisions

- **What makes a good test:** it supplies YANG text and checks what a caller can observe. It does not inspect passes, internal structures or message wording. A refactor that keeps behaviour should break no tests.
- **Main seam: compilation.** Tests supply modules through an in-memory file system and check only the returned diagnostics (code, severity, location) and the public schema and view API. Parsing, linking, expansion, XPath and leafrefs are all tested here. There are no separate parser or pass-level seams.
- **Second seam: the XSD-to-RE2 translator.** Table tests give a pattern with strings that must and must not match, or an expected failure. They cover anchoring, character-class subtraction, Unicode blocks, XSD-specific escapes and repeat limits. A few compilation tests confirm that patterns are wired in.
- **Tier 1, default test run:** small committed fixtures for each RFC rule and erratum. Every diagnostic code has at least one fixture checked under both policies. For the retained-deviation code, the `Strict` check is that no diagnostic appears and the node is gone.
- **Tier 2, external:** pinned IETF, OpenConfig and RFC 9911 modules compile under `Strict` with no errors.
- **Tier 3, external:** pinned SR Linux, SR OS, Juniper and Arista EOS models compile under `Tolerant`. Their `Strict` failures are recorded, not required to pass.
- **Golden results:** Tiers 2 and 3 compare diagnostic codes and a structural fingerprint with committed results. Any change in either direction fails.
- **Robustness:** fuzz the compilation seam. Arbitrary input must never panic.
- **Concurrency:** run concurrent reads of one schema under the race detector.
- **Oracle:** an opt-in comparison of Tier 2 trees with `pyang`.
- **Performance:** benchmarks cover compile time, allocations, live heap and lookups, and are compared over time rather than gated on wall-clock time.
- **Prior art:** `schema-server` has table tests and small YANG fixtures for leafrefs under `choice`, bad leafrefs and nested choices, which are good starting scenarios. Its tests of internal helpers are not a model to follow.

## Out of Scope

- Migrating `schema-server`. The decisions are recorded in ticket 14, but the work is in another repository and needs its own spec there.
- Changes to the external protobuf schema contract.
- Validating instance data and evaluating XPath.
- YIN syntax.
- YANG Schema Mount (RFC 8528).
- Unpublished NETMOD versioning drafts.
- A `goyang`-compatible API.
- Compile-time extension plugins.
- Compiled trees for `sx:structure`, `rc:yang-data` and `md:annotation`; they are kept as plain extensions.

## Further Notes

- The first slice should be a tracer bullet: one small module with a container and a leaf, from text to a path lookup, with a syntax error reported at the right position.
- Real models will probably expose gaps in the rule table. A new leniency needs a code, an RFC reference, a documented recovery and a fixture.
- Compile a real SR Linux model set early. It is the first real test of the performance targets and the tolerance rules.
- Known `goyang` fork bugs that must not be copied are listed in the decision map's research on fork behaviour.
