Type: grilling
Status: resolved
Blocked by: 03, 04

## Question

What is the compiler's input model? Decide: how modules, submodules and revisions are discovered and selected; how RFC 8525 schema-set concepts map onto it (implemented vs import-only modules); how enabled features and applied deviations are passed in; and how an import-only module's typedefs, groupings and identities are reached without its data nodes entering the tree.

## Answer

Decided by the user:

- **Input model (Q1):** the compiler takes an explicit schema set on each load. Every module is tagged `implemented` or `import-only`, with its features and applied deviations. A directory scan is a helper that builds the set.
- **Feature defaults (Q5):** a global flag on the schema set, with features on by default. Per-module feature lists override it. Enabling all features can make two nodes collide. That produces a diagnostic and never a silent pick.

**Amended by [ticket 06](06-compile-pipeline-and-semantic-model.md):** features are no longer compile input. The schema set carries no feature flag or feature lists. A caller selects features when creating a view of the compiled schema, and nothing is hidden when none are given. This replaces the feature parts of Q1 and Q5 above.

Settled from the RFCs and strict-by-default policy:

- **One implemented revision per module (Q2):** an error in YANG 1.1 (RFC 7950 §5.6.5, MUST NOT). In YANG 1.0 it is an error in strict mode (RFC 8525 §4, SHOULD NOT), and a warning in lenient mode.
- **Import without revision-date (Q3):** resolves to the newest revision in the set (RFC 7950 §5.6.5). A diagnostic is emitted only when the set holds no revision of that module.
- **Input source (Q4):** `fs.FS` as the core input, with a directory helper.

Derived, confirmed by the user:

- **One YANG version per module.** A module and every submodule it includes share one `yang-version` (RFC 7950 §7.1.2, §12). A schema set may mix 1.0 and 1.1 modules, but the cross-version import and include limits in RFC 7950 §12 still apply (see [research/01](../research/01-rfc-errata-and-yang10-vs-11.md)).
- **Deviation modules must be implemented.** RFC 8525 §4 requires their `conformance-type` to be `implement`.
- **Import-only modules do not contribute data nodes or augments to the tree.** RFC 8525 §4 says they "do not implement any protocol-accessible objects". An augment adds such objects. RFC 7950 never states this for augment, so it is our reading.
- **Submodules are not separate schema-set entries.** They are found by name through the set and linked via `belongs-to`. This is a proposal, not something an RFC requires.
