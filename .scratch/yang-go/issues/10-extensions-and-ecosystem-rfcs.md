Type: grilling
Status: resolved
Blocked by: 05

## Question

How do extensions and ecosystem RFCs attach to the compiler? Decide: the generic extension model (parsed arguments and substatements attached to compiled nodes, with optional handler hooks); whether RFC 8791 `sx:structure` and RFC 8040 `rc:yang-data` get first-class support or stay generic; whether RFC 7952 `md:annotation` is supported; and how RFC 7951 §4 module-qualified names are produced and resolved.

## Answer

Decided by the user:

- **Generic extension model (Q1):** every `extension` definition is exposed on `*Module`, and every extension instance attached to a `Node`, `*Module`, `*Type`, `*Identity`, or `*Feature` is preserved as an immutable `*ExtensionInstance` carrying its resolved `*ExtensionDef`, optional argument string, raw parsed substatements, and source `Location`. The compiler validates that the extension is defined and that an argument is present if and only if the definition declares `argument`, with tolerant-mode downgrade for unknown extensions.
- **No plugin hooks in v1 (Q2):** there is no compile-time extension plugin/handler hook API. Callers inspect extensions post-compile via `Extensions()`. This is revisited only once a real consumer needs pipeline hooks.
- **`sx:structure` and `rc:yang-data` stay generic (Q3):** RFC 8791 `sx:structure` and RFC 8040 `rc:yang-data` do not get first-class compiled schema trees in v1. Their raw substatements remain accessible on `*Module.Extensions()`.
- **`md:annotation` stays generic (Q4):** RFC 7952 annotations do not get a first-class `*Annotation` type with resolved `*Type` in v1, for consistency with Q3. Runtime instance-data handling is out of scope.
- **RFC 7951 §4 name production (Q5, complementing ticket 07 resolution):** `Node` exposes `QualifiedName() string` (`<module>:<local>`) plus `DataPath() string` and `SchemaPath() string`, using canonical RFC 7951 §4 minimal qualification: module prefix at the root and whenever the module changes from the parent, omitted when unchanged. Produced paths round-trip with `FindDataPath`/`FindSchemaPath` (ticket 07).
