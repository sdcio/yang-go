# yang-go

A pure-Go compiler for RFC 6020 (YANG 1.0) and RFC 7950 (YANG 1.1) schemas that transforms YANG source modules into an immutable, navigable **Compiled Schema Tree**.

## Language

### Inputs and Compilation

**Schema Set**:
An explicit collection of YANG modules and submodules submitted for a single compilation, where each module is tagged as either an **Implemented Module** or an **Import-Only Module**.
_Avoid_: Directory bundle

**Search Path**:
A directory in which the compiler finds modules that a **Schema Set** does not list, but that its modules import. A module found there is an **Import-Only Module** unless **Promotion** applies. Files that nothing imports are not part of the compilation.
_Avoid_: Library directory, include path

**Promotion**:
The change of a module from a **Search Path** to an **Implemented Module**, because an implemented module refers to its nodes in an augment, a `leafref` path or a deviation. A module that the **Schema Set** lists is never promoted.
_Avoid_: Auto-implement, upgrade

**Never Implemented File**:
A file that the caller keeps out of the model, but that an import or include may use if no other file fits. Its module is an **Import-Only Module** without **Promotion**.
_Avoid_: Excluded file, blacklist

**Implemented Module**:
A YANG module in a **Schema Set** whose protocol-accessible data nodes, RPCs, actions, notifications, augments, and deviations enter the **Compiled Schema Tree**. At most one revision of a given module may be implemented per **Schema Set**.
_Avoid_: Active module, target module

**Import-Only Module**:
A YANG module in a **Schema Set** that contributes reusable definitions (`typedef`, `grouping`, `identity`, `extension`, `feature`) to importing modules without contributing any data nodes, RPCs, notifications, or augments to the **Compiled Schema Tree**.
_Avoid_: Library module, passive module

**Unused Grouping**:
A `grouping` from which no node of the **Compiled Schema Tree** comes. It can be that nothing uses it, or only other unused groupings, the nodes of an **Import-Only Module** or an augment that is not applied.
_Avoid_: Dead grouping, orphan grouping

**Statement AST**:
The lossless syntactic tree of parsed YANG statements produced from source files prior to semantic linking and expansion. Discarded after compilation unless explicitly retained.
_Avoid_: Parse tree, raw schema

**Compiled Schema Tree**:
The immutable, fully resolved graph of schema nodes, modules, types, identities, and expressions produced by compiling a **Schema Set**.
_Avoid_: Entry tree, runtime tree, `__root__`

### Views and Navigation

**Schema View**:
Navigation over the **Compiled Schema Tree** that preserves every schema-level construct, including `choice`, `case`, `rpc`, `action`, `notification`, `input`, and `output`.
_Avoid_: Full tree, raw view

**Data View**:
Navigation over the **Compiled Schema Tree** that exposes only protocol-accessible data nodes, transparently skipping `choice` and `case` nodes (including nested choices) and excluding `rpc`, `action`, and `notification`.
_Avoid_: Flattened tree, instance view

**Feature View**:
A lightweight immutable projection over a **Compiled Schema Tree** parameterized by an enabled feature set, filtering conditional nodes, enums, bits, and identities without recompiling or mutating the tree. A feature that no module defines is never enabled.
_Avoid_: Pruned schema, feature-filtered tree

**Qualified Name**:
A node identifier scoped by module identity: either a `(namespace URI, local name)` pair for authoritative tree lookup, or an RFC 7951 `<module-name>:<local-name>` string for canonical path representation.
_Avoid_: Prefixed name, QName (when referring to RFC 7951 module-name qualification)

### Types and References

**Effective Type**:
The resolved builtin kind and merged restrictions (range, length, pattern, enum, bits) obtained by walking a node's typedef derivation chain (and, for `leafref`, following the chain to the ultimate non-leafref type).
_Avoid_: Flattened type, base type

**Leafref Target**:
The immediate `leaf` or `leaf-list` node in the **Data View** resolved by a `leafref` `path` expression.
_Avoid_: Referenced entry

**Reverse Leafref**:
A compile-time index on a `leaf` or `leaf-list` listing every `leaf` or `leaf-list` whose **Leafref Target** points to it.
_Avoid_: `REF_*` annotation, back-pointer

### Diagnostics and Extensions

**Diagnostic**:
A structured compiler finding carrying severity (`Error`, `Warning`, or `Info`), a typed code, source location (with optional byte span and `uses` expansion chain), and formatted message.
_Avoid_: Log line, parse error

**Compile Policy**:
A configuration selecting `Strict` (RFC-compliant default) or `Tolerant` (vendor-quirk preset) severity handling, with optional per-code overrides that govern which **Diagnostic** codes block compilation.
_Avoid_: Lenient flags, vendor mode

**Extension Instance**:
An immutable record of a YANG extension statement attached to a compiled node, module, type, identity, feature, or `must` constraint, or to the `grouping`, `uses`, or `augment` that added a node, preserving its resolved extension definition, optional argument, raw substatements, and source location.
_Avoid_: `Extra` map, annotation, plugin payload
