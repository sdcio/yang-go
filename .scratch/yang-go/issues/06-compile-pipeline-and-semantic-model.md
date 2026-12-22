Type: grilling
Status: resolved
Blocked by: 01, 03

## Question

What does the compile pipeline do, and in what order? Decide: the stages from parsed statements to the Compiled Schema Tree; which of `uses`/`refine`, `augment`, `deviation`, `if-feature`, `typedef`, `identity` and `leafref` are resolved eagerly; how the YANG 1.0 and 1.1 differences from ticket 01 are handled; and what the output guarantees (immutable, error-recovering).

## Answer

Decided by the user:

- **Pipeline (Q1):** compilation runs over the whole schema set, in ordered passes:
  1. Parse each file into a statement AST. Files are independent, so this can run in parallel.
  2. Link imports, includes and submodules, and check versions.
  3. Collect and intern `if-feature` conditions. They are evaluated per view, not here.
  4. Resolve identities and typedefs.
  5. Expand `uses`, with its `refine` and `augment`.
  6. Apply top-level `augment` in dependency order.
  7. Apply `deviation`.
  8. Resolve `leafref` targets and run the post-checks.
  9. Freeze the Compiled Schema Tree.
- **Output on error (Q4):** the compiler collects all diagnostics in one run. Any error-severity diagnostic means a `nil` schema plus the full diagnostics list.

- **`if-feature` (Q2):** compile once, filter by view. Nothing is pruned at compile time.
  - Each distinct condition is stored once. Conditional nodes, enum values, bits and identities point to it. Its original expression stays readable.
  - Conditions on `uses` and `augment` carry over to the nodes they create. A hidden parent hides its subtree.
  - A caller passes a feature set and gets a view: the same tree plus one evaluated bit per condition. Evaluation honours features that themselves depend on other features.
  - With no feature set given, nothing is hidden. This differs from "all features on", which hides nodes marked `not <feature>`.
  - Same-named siblings that collide are an error diagnostic.
  - Basis: SR Linux v24.3.2 has 265 features, 967 `if-feature` statements and 314 distinct expressions in the Nokia models.
- **Version enforcement and vendor tolerance (Q5):** every violation is always reported, and a policy decides whether it blocks.
  - Harmless (meaning is clear): accept and warn in tolerant mode.
  - Contained (one item is broken, such as an unresolvable `leafref`): in tolerant mode warn, keep the node, and use a safe fallback type.
  - Fatal (structure would have to be guessed): always blocks.
  - The library is strict by default. `schema-server` turns tolerant mode on by default. Individual rules can be overridden, with no per-vendor code. Ticket 09 defines the rule list.

- **Resolution (Q3):** `typedef`, `identity` and `leafref` are all resolved eagerly, and the originals are retained.
  - Always kept: the original text of `leafref` paths, `must`, `when`, `if-feature` and patterns; typedef names; file and line per node; and provenance (grouping, augmenting module, applied deviations).
  - Kept on request, off by default: the full statement tree as written, linked from each compiled node.
  - `data-server` needs both the original `leafref` path (it navigates instance data with it, including `current()` predicates) and the resolved target type (value conversion fails without it).
- **Logging (Q4b):** the library logs nothing and returns structured diagnostics. `schema-server` does the logging.

Consequence outside this library: gNMI has no standard way to report a device's enabled features, so SDC needs another source for them before it can use filtered views. Until then it uses the unfiltered view, which matches today's behavior.
