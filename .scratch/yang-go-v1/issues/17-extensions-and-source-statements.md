# 17: Extensions and source statements

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can read vendor extensions wherever they were used, and can ask to keep the original source statements.

**Blocked by:** 15 (Features and Feature Views)

**Status:** resolved

- [x] Extension definitions are listed on their module
- [x] Extension uses on nodes, modules, types, identities and features keep their definition, argument, substatements and location
- [x] An undefined extension, or a missing or unexpected argument, is reported; the undefined case is tolerated under `Tolerant`. Add the codes to the architecture and API documents
- [x] `sx:structure`, `rc:yang-data` and `md:annotation` are kept as plain extensions and add no nodes
- [x] Extensions inside a grouping appear on its expanded nodes
- [x] With retention on, each node returns its source statement; by default it returns nothing
- [x] A `must` exposes the extensions written in it
- [x] Extensions in a `refine` are added after those of the node
- [x] Extensions in a `deviate` follow its kind: `add` appends, `replace` replaces all uses of the same extension, `delete` removes those with the same extension and argument
- [x] Extensions of a `grouping`, `uses` or `augment` are in the `Provenance` of the nodes that it adds directly, not among those of the node
- [x] With retention on, a module returns its own source statement and those of its submodules

**Decided:**

- An extension that its module does not define is `UnknownExtension`: an error under `Strict`; `Tolerant` keeps the use without a definition. A missing or unexpected argument and a prefix that is not declared are `SyntaxError`. All are checked wherever they stand, also in unused groupings and import-only modules. A module that is missing is only reported as `MissingImport`.
- A `delete` that matches nothing gives no diagnostic, because only the definition of the extension says what is valid.
- Extensions in other substatements, such as `range` or `pattern`, are only in the retained source. This is final for v1 (decided 2026-12-23).
- Source statements are as written, without the effect of `refine` or deviations, and nil where nothing is written, as for an implicit case.
- Why `Provenance`: [ADR 0004](../../../docs/adr/0004-extensions-of-grouping-uses-and-augment-in-provenance.md).
