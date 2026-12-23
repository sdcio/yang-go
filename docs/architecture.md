# yang-go Architecture Specification

## 1. Scope and Constraints

`yang-go` is a pure-Go compiler for RFC 6020 (YANG 1.0) and RFC 7950 (YANG 1.1) schemas, producing an immutable, concurrency-safe **Compiled Schema Tree**.

- **In scope:** YANG text syntax parsing, semantic linking, `uses`/`refine`, `augment`, `deviation`, `if-feature`, `typedef`, `identity`, `leafref`, `choice`/`case`, `rpc`/`action`/`notification`, namespace-bound XPath 1.0 ASTs, XSD-to-RE2 pattern compilation, generic extension preservation, and structured diagnostics.
- **Out of scope (v1):** runtime instance-data validation, XPath evaluation against instance data, YIN (XML syntax, RFC 7950 §13), RFC 8528 YANG Schema Mount, unpublished NETMOD versioning drafts, and a `goyang`-compatible drop-in shim.
- **Standing constraints:** pure Go (no CGO), minimal dependencies, strict RFC compliance by default with explicit opt-in `Tolerant` policy, zero library logging (diagnostics returned as values).

## 2. Input Model and Module Selection

Compilation takes an explicit **Schema Set** backed by `fs.FS` (with a directory-scanning helper for callers).

- Each module entry in the Schema Set is tagged either **Implemented Module** or **Import-Only Module** (aligned with RFC 8525).
- **One implemented revision per module:** several implemented revisions of one module are `DuplicateImplementedRevision` in both YANG versions (RFC 7950 §5.6.5, RFC 8525 §4): an `Error` in `Strict`, a `Warning` in `Tolerant`. The newest revision stays implemented. The others become import-only, so an import by revision still finds them.
- **Import without `revision-date`:** resolves to the newest revision in the Schema Set, even if an older one is the implemented one (RFC 7950 §5.6.5). If the same revision is present twice, the implemented module is used.
- **Several imports of one module in a YANG 1.0 file:** RFC 6020 §7.1.5 allows one revision per file. If one of the imports gives a revision, those without `revision-date` use it too, in any order; two different explicit revisions are a `SyntaxError`. YANG 1.1 allows several revisions (RFC 7950 §7.1.5), so there each import is resolved alone.
- **Imports of a module and its submodules** are independent in both versions, and may use different revisions. The rule in RFC 6020 §7.1.5 is about the imports of one "importing module or submodule", and neither RFC asks a module and its submodules to agree; RFC 7950 §5.1 asks that only for includes.
- **Import with `revision-date`:** needs a module whose newest `revision` statement has that date (RFC 6020 §7.1.5.1). An import never adds a module that is not listed.
- **One YANG version per module:** a module and every submodule it includes share a single `yang-version` (RFC 7950 §7.1.2, §12). A Schema Set may mix 1.0 and 1.1 modules subject to RFC 7950 §12 cross-version import/include rules.
- **Deviation modules:** must be tagged implemented (RFC 8525 §4). An import-only module with deviations is a `SyntaxError`, reported once at its first `deviation`, unless another revision of it is implemented. Its deviations are not applied.
- **Import-only modules:** contribute `typedef`, `grouping`, `identity`, `extension`, and `feature` definitions, but zero data nodes, RPCs, notifications, or augments to the Compiled Schema Tree.
- **Submodules:** need no Schema Set entry. An `include` finds its submodule by name, and `belongs-to` must name the including module. Listed files are searched first, then unlisted files by file name (`name.yang` or `name@revision.yang`), then unlisted files by content. Of several matches the newest revision is used, then a file in the directory of the module, then the first path. An unlisted file that cannot be parsed is reported only if no other file matches.
- **Include without `revision-date`:** both RFCs leave the choice open ("it is undefined which revision of the submodule is included", RFC 6020 §7.1.6, RFC 7950 §7.1.6). The rule here, for both YANG versions: if any include of the submodule within the module gives a revision, that one is used; otherwise the newest is used. Two different explicit revisions are a `SyntaxError`, reported at the include that loses: one in the module itself wins over one in a submodule, and then the newer one wins. Only includes in files that are part of the module count; a revision that drops the very file whose include asked for it stays chosen. Neither the order of the includes nor the order of the files in the Schema Set changes which revisions are used.
- **Circular includes:** allowed in YANG 1.1, including a submodule that includes itself. Each submodule is part of the module once, at the place of its first include.
- **Unused files:** an unlisted file that nothing includes is ignored, and so is a listed revision of a submodule whose module uses another one.
- **`DiscoverSchemaSet`:** lists every `.yang` file of a directory tree except submodules, all with the same conformance. It lists every revision of a module, so a directory with several revisions needs the caller to mark the older ones import-only.
- **Features are not compile input:** feature selection happens post-compile via **Feature Views** (`*View`).

## 3. Compile Pipeline

Compilation runs over the entire Schema Set in nine ordered passes:

1. **Parse:** parse each listed `.yang` file, and each submodule file that an `include` needs, into a **Statement AST** and check it against the lexical and grammar rules of the version it declares (RFC 6020 or RFC 7950, including the verified RFC 7950 errata 4916 and 5489). Files are independent and parse in parallel.
2. **Link:** resolve `import`, `include`, and `belongs-to`; give each file its own prefix map; validate `yang-version` compatibility between the linked files (RFC 7950 §12); check the set for duplicate revisions and namespaces, orphan submodules, circular imports and, in YANG 1.0, circular includes.
3. **Collect `if-feature`:** parse `if-feature` expressions into boolean ASTs and intern each distinct expression once per `*Schema`. Nothing is pruned.
4. **Resolve identities and typedefs:** resolve identity base hierarchies (detecting cycles) and typedef derivation chains; compile `pattern` statements eagerly via `internal/xsd2re2`.
5. **Expand `uses`:** expand `grouping` instantiations, applying inline `refine` and `uses`-`augment` statements, carrying `if-feature` conditions and recording `uses` expansion provenance.
6. **Apply top-level `augment`:** apply augments from implemented modules in topological dependency order, carrying `if-feature` conditions and recording augmenting-module provenance.
7. **Apply `deviation`:** apply deviations from implemented modules (`not-supported`, `add`, `replace`, `delete`), recording provenance.
8. **Resolve `leafref` and post-checks:** resolve `leafref` targets in Data View, populate the **Reverse Leafref** index (`ReferencedBy()`), parse and namespace-bind `when`/`must` XPath ASTs, and run `default` and `require-instance` post-checks.
9. **Freeze:** precompute effective merged type restrictions, build freeze-time child lookup indices on large branches, drop all Statement AST and compile-time scratch references (unless AST retention was opted in), and return the immutable `*Schema`.

`Compile` does not have all passes yet. It runs these phases:

- `load` parses the listed files (pass 1). Files are read one after another, because an `fs.FS` need not support concurrent use, and parsed in parallel; diagnostics are collected in schema set order.
- `link` is pass 2, and parses submodule files when an `include` needs them.
- `retainSource` copies the source statements of all modules, only with `RetainAST`. Nodes and extensions refer to these copies, so expansions share them (part of pass 9).
- `resolveExtensions` collects the extension definitions of all modules and checks every use of an extension, wherever it stands. It runs before the phases that build what can have extensions. What a statement has is compiled when it is first needed, and all expansions share it.
- `resolveFeatures` collects the features of all modules, resolves their own `if-feature` conditions, detects cycles and sorts the features by their dependencies (part of pass 3). It runs before identities, enums and bits, which can have conditions too.
- `resolveIdentities` connects identities with their bases and detects cycles (part of pass 4). It runs before typedefs, whose `identityref` types refer to identities.
- `resolveTypedefs` resolves typedef scopes and compiles typedefs, ranges, lengths, patterns, enums, bits and union members (part of pass 4).
- `linkGroupings` checks the names of groupings and finds circles among them.
- `build` turns the data definitions, RPCs, actions and notifications of modules and submodules into nodes, compiling their types, and expands each `uses` on the way (pass 5). Every expansion makes new nodes from the statements of the grouping; only their types and extensions are shared.
- `applyAugments` adds the nodes of the top-level augments of implemented modules (pass 6), before anything looks up or inherits from a finished tree.
- `applyDeviations` applies the deviations of implemented modules (pass 7), so `finish` sees only what they leave. `build` and these two phases also give the nodes their extensions.
- `finish` checks names, inherits `config`, resolves keys, `unique` and default cases, attaches the `if-feature` conditions of nodes, compiles the `when` and `must` expressions of the finished nodes (`compileExpressions`), and builds the views and module indexes (part of passes 8 and 9).
- `resolveLeafrefs` finds the targets of leafrefs, and with them their Effective Types and the Reverse Leafrefs (part of pass 8).
- `checkTypedefDefaults` checks the defaults of typedefs, except those of types with a leafref, and `checkModules` those of leaves and leaf-lists and the structure of the finished nodes: keys, `mandatory`, element limits and leafrefs to state data (part of pass 8). They follow `resolveLeafrefs`, because a default is checked against the target of a leafref. `finish` checks the nodes of import-only modules, before it drops them. `require-instance` is checked with the type statement.
- `checkAugments` reports the augments that add mandatory nodes to other modules, once `config` is known (part of pass 8).
- `checkUnusedGroupings` compiles the groupings that no node came from, only to report what is wrong with them.

Conditions are parsed where they are attached and not in a pass of their own, so the rest of pass 3 has no phase.

Of the other verified RFC 7950 errata, 4794 and 5807 set the XPath context node (§4.5). 5517 and 6570 concern XPath evaluation and module revision comparison, which the compiler does not do.

**Output contract:** diagnostics are collected across the entire Schema Set in a single run. `Warning` and `Info` never block compilation. If any `Error`-severity diagnostic remains after applying `CompilePolicy`, `Compile()` returns `(nil, diagnostics)` — never a partial tree.

## 4. Semantic Resolution Rules

### 4.1 `typedef` and `identity`
- **Lexical scoping:** prefixed names resolve via the defining module's import prefix map; unprefixed names resolve via the nearest enclosing scope (module/submodule/grouping subtree, then module). Inside a `grouping`, both prefixed and unprefixed names resolve in the scope where the grouping is defined, never at the `uses` site (RFC 7950 §7.12). Only unprefixed node names in XPath expressions and `leafref` paths use the `uses`-site context (§4.5).
- **Type chain:** each typedef application is an interned, immutable `*Type` level exposing `Typedef()`, `DerivedFrom()`, and `BuiltinKind()`. Restrictions (`range`, `length`, `pattern`, `enum`, `bits`) are stored per level as written, plus freeze-time effective merged restrictions (RFC 7950 §9.4.2).
- **`identityref`:** carries resolved `IdentityBases()`, at the level that names the builtin type and in the Effective Type. Each `*Identity` exposes `Bases()` (single in 1.0, multiple in 1.1) plus `IsDerivedFrom(base)` (transitive, excludes self, matching YANG `derived-from()`) and `IsDerivedFromOrSelf(base)` (derived or equal, matching `derived-from-or-self()`). Identity-base cycles are `IdentityCycle`, an `Error` in both modes. Each revision of a module has its own identities: one derived from a base in one revision is not derived from the base of the same name in another.

- **Groupings:** names are found like those of typedefs. A YANG 1.0 file sees only its own groupings and those of the submodules that it includes itself (RFC 6020 §5.1, §7.2.2). A grouping that repeats the name of one in the same or a higher scope is a `SyntaxError` (§5.5, §6.2.1 in both RFCs).
- **Expanded nodes** belong to the module with the outermost `uses`, and so do the nodes that an `augment` inside a `uses` adds (RFC 7950 §7.13). In the names of nodes, such as in `key`, `unique`, `refine` and `augment`, the prefix of the file's own module therefore stands for that module.
- **Inside a `uses`,** all `refine` statements are applied first, in order, and then the `augment` statements, in any order that lets one add to the nodes of another. A `refine` thus cannot name a node that an `augment` of the same `uses` adds, because that is not a node of the grouping (RFC 7950 §7.13.2).
- **Refined `must` and `if-feature`** are checked against the kind of node and add to those of the target.
- **Provenance** names the innermost grouping that defines a node and the `uses` statements that led there. A node written in an `augment` inside a `uses` belongs to what is around that `uses`.
- **Top-level augments** are applied in the order of the lengths of their paths, because a target that another augment adds is always deeper than the target of that augment. Those of equal length follow the order of module names, then that of the statements in the module and its submodules. Added children therefore come after those of the target itself, in an order that does not depend on the Schema Set. A path finds the nodes of the implemented revision of a module, even if the import means another one.
- **Augmented nodes** belong to the augmenting module, which `Provenance` names for them and all nodes below, also if a module augments itself. An `augment` inside a `uses` is not named there. Shorthand nodes for a choice get an implicit case of the augmenting module, whose YANG version decides what the augment can contain.
- **Augments that are not applied** have their content checked only against the grammar: those of import-only modules, which are ignored without a diagnostic, and those without a target.
- **Deviations** are applied in the order of module names, and within a module and its submodules in that of the statements, so the order of the Schema Set does not matter. All `not-supported` ones come last: another deviation can still name a node inside one that goes. Each expansion of a grouping has its own properties, so a deviation of one does not affect another.
  - `add` needs a property that is not written in the node, except for `must`, `unique` and the defaults of a leaf-list, which can occur several times. `replace` needs one that is written, and `delete` one with the same argument (RFC 7950 §7.20.3.2). Units and defaults that come from a typedef are not properties of the node. Every node has a value for `config`, `mandatory`, `min-elements` and `max-elements` even if none is written, so both `add` and `replace` can set one that is not. The RFC is not clear about this; Arista and SR OS models rely on `replace` for `config`.
  - A deleted `type` is compared by the type that it names, because the prefixes of the two modules can differ, and not by its restrictions. Every other argument is compared as text.
  - A property that the kind of node cannot have, and every other invalid combination, is a `SyntaxError` under both policies, and so is a leaf or leaf-list that is left without a type after all deviations. A target that does not exist is `UnknownChildName`, also if its module is import-only, but not if an `augment` that is reported as `UnappliedAugment` would have added it.
  - A `type` in a deviation is compiled in the scope of the deviating module, and prefixes in `unique` are those of that module. Unprefixed names in `unique` are nodes of the module of the list.
  - `Strict` removes a node that is not supported with everything in it, and the implicit case around it. An `input` or `output` stays without children, because it always exists. What still names the node, such as a `key`, is an error, because the model must be valid after all deviations (RFC 7950 §7.20.3); `Related` has the deviation.
  - `Provenance().Deviations` lists the deviations of the node itself, not those of nodes around it. `DeviatedNotSupported()` is also true for the nodes inside one that is not supported, so it marks what `Strict` leaves out.
  - `AugmentMandatoryCrossModule` judges an `augment` by the nodes as written: a deviation that makes one mandatory or optional does not change it. Nodes that `Strict` removes do not count.
- **Unused groupings** are compiled as if they were used once at the top level of their module, so their faults are errors too. One that only another unused grouping uses is checked as part of that.
- **Depth:** nodes and `uses` statements may be nested 1000 levels deep in an expansion; a `uses` beyond that is a `SyntaxError`, reported once per compilation. The number of nodes has no limit.

### 4.2 `leafref`
- Uses a dedicated `LeafrefPath` type (RFC 7950 §9.9.2) retaining `Raw`, `Absolute`, `Steps`, `Predicates`, and resolved `Target` (`*Leaf` or `*LeafList`).
- Absolute paths resolve from the schema root in Data View across implemented modules; relative paths start at the leaf or leaf-list that has the type, also if a typedef or grouping has the path, and `..` leads to its data parent. `choice` and `case` are no steps.
- **Names:** a prefix has the meaning of the file where the path is written, also the prefix of that file's own module in a grouping that another module uses. A name without a prefix is in the module of the node with the type (RFC 7950 §6.4.1).
- **Operations:** a path in an RPC, action or notification can lead to the data nodes of the schema and to nodes in the same input, output or notification, but not in another one. The RPC, action or notification is a step, its input or output is not: from a parameter of an action, `..` leads to the action and `../..` to the container or list with it (RFC 7950 §6.4.1, §7.14, §7.15).
- **`UnresolvedLeafref`** is a path that does not lead to a leaf or leaf-list, or that has a predicate for something other than a key of the list at that step, or two for the same key (§9.9.2). It applies whatever `require-instance` says, which is about data. Values in predicates are not checked, and `current()` paths are only parsed. An absolute path is reported once, a relative one for each place where it is wrong; if the path is that of a typedef, `Related` has the leaf.
- **`LeafrefDerefInPath`** is reported once per `path` statement, used or not. Such a path has no steps and no target.
- **Not checked:** paths of unused typedefs, and those in import-only modules and their unused groupings. In an unused grouping of an implemented module, a path is reported only if the use of the grouping cannot make it valid: a relative path must fail inside the grouping, and an absolute one must have prefixes up to where it fails, which must be in an implemented module.
- **`LeafrefToStateData`** is a leafref in configuration that refers to state data, also as a member of a union (RFC 6020 §9.9). If the file with the path is written in YANG 1.1, it counts only if `require-instance` is true (RFC 7950 §9.9). It is reported at the path like `UnresolvedLeafref`, but not for unused groupings or for RPCs, actions and notifications, which are not configuration.
- **Types:** the target depends on the node, so a node has levels of its own for a type that contains a leafref, also in a union. Nodes for which such a type means the same share it, and all other types are shared as before. The type of a `*Typedef` has the path without a target, and without namespaces for names that have no prefix.
- `Target` is the immediate resolved `*Leaf`/`*LeafList`. The Effective Type of a leafref is that of its target, so it follows chains to the last type; without a target it stays a leafref. The members of a union stay in place, each with its own Effective Type.
- **`LeafrefCycle`** is a leafref that leads back to its own leaf, also through a member of a union. It is an `Error` in both modes, reported at the path that closes the circle; `Related` has the others.
- **`ReferencedBy()`** has the leaves and leaf-lists in schema order, each once, including those that refer through a member of a union.

### 4.3 `require-instance` and `default` Post-Checks
- `require-instance`, whatever its value, is valid only in a type whose builtin kind is `leafref` or `instance-identifier`; elsewhere it is `InvalidRequireInstance` (`Error` in both modes). In a type that is derived from one of these through a typedef it is `RequireInstanceOnDerivedType` (`Warning` in both modes, and it is applied): RFC 7950 §9.9.3 does not allow it, but erratum 6031 proposes to and advises tools to warn and accept it, and RFC 8639 has one. YANG 1.0 gets no diagnostic for a leafref: the text allows only `instance-identifier` (RFC 6020 §9.13.2), but the ABNF has both (§12).
- Every `default` is checked against its full effective type (RFC 7950 §7.3.4, §7.6.4, §7.7.4):
  - `InvalidDefault` (`Error` in both modes): the value is not valid for the kind, i.e. a number does not parse, an enum/bit name is not in the effective set, or an `identityref` value is not derived from all declared bases (§9.10.2; a base itself is not a valid value).
  - `DefaultViolatesRestriction` (`Error` in `Strict`, `Warning` in `Tolerant`): the value parses but violates `range`, `length` or `pattern`. Inactive patterns are skipped.
  - A number outside the values of its builtin type is an `InvalidDefault`, and so is every default of the type `empty` (§9.11). Integers can be hexadecimal or octal (§9.2.1). The names in an `identityref` or `instance-identifier` have the prefixes of the file with the default; an identity without a prefix is one of its module (§9.10.3), and an `instance-identifier` has a prefix for every name (RFC 6020 §9.13.3, RFC 7950 §9.13.2).
  - A union default is valid if any member type accepts it. If none does, it is a `DefaultViolatesRestriction` if only a restriction of a member excludes it.
  - In YANG 1.1 an enum or bit with an `if-feature` is not a valid default (`InvalidDefault`; RFC 7950 §7.6.4, §7.7.4), since a Feature View could lack it. The version is that of the file with the default.
  - A default written on a leaf is checked even if it has no effect, as on a key leaf. One that a leaf would only inherit from its typedef and that has no effect is not reported at the leaf. A typedef's default is always checked, also one that it inherits and makes invalid.
  - A wrong value is reported at its `default`, an inherited one at the `type` statement whose restrictions exclude it. The default of a typedef with a leafref is checked for each leaf that gets it, against the target there.
  - A leafref without a target accepts every default.
- **Structure:** a configuration list without a key, a key leaf whose `config` differs from that of its list, a `default` with `mandatory true`, in YANG 1.1 a leaf-list `default` with `min-elements` above 0 and a `when` or `if-feature` on a key leaf, and in YANG 1.0 a key leaf of type `empty` are a `SyntaxError` under both policies. These hold for the nodes as they are after `uses`, augments and deviations. A key leaf can have both `default` and `mandatory true`, because both are ignored there (§7.8.2 in both RFCs), and only gets `KeyLeafHasDefault`. The rules on `config` are not checked in unused groupings. Nodes that `Tolerant` keeps although they are not supported are not checked at all, because `Strict` removes them.

### 4.4 `if-feature` and Feature Views
- Nothing is pruned at compile time. A `uses` or `augment` passes its conditions to the nodes that it adds directly to their parent, for a shorthand node in a choice to its implicit case. A disabled parent hides its subtree, choices and cases included.
- **Names:** features resolve like identities: a prefix has the meaning that it has in the file of the statement, also inside a grouping, and a YANG 1.0 file uses only its own features and those of the submodules that it includes itself (RFC 6020 §5.1). Conditions are checked wherever they stand, also in import-only modules, in unused groupings and on a `uses` of an empty grouping.
- **Expressions:** `not` binds more tightly than `and`, and that more tightly than `or`; operators of the same kind are grouped from the left (RFC 7950 §7.20.2, §14). `not`, `and` and `or` can also be names of features. At most one reading of a text is valid, so `not or a` is the feature `not` or the feature `a`. Several `if-feature` statements must all hold.
- **Interning:** conditions with the same text that name the same features are one `*IfFeatureExpr` per schema.
- **Order:** `IfFeatures()` of a node has its own statements first, then those that refines add, then those of the `uses` and `augment` statements that added it, innermost first.
- **Enabled features:** a feature is enabled if the `FeatureSet` has it and its own conditions hold, whatever the set says. The set is asked once per feature when the view is created. Each revision of a module has its own features, which can have different conditions, but all revisions share the answer of the set, and `FeatureRef` has only the module name. A nil set has no features.
- **Enums and bits:** a type that restricts an enumeration or bits type can only remove values (RFC 7950 §9.6.4, §9.7.4). So a name is enabled if its conditions hold at every level, although `IfFeatures()` has only those of its own level.
- **Identities:** the conditions of a base have no influence on the identities derived from it, for which the RFC has no rule.
- `schema.View(enabled FeatureSet) *View` evaluates each interned condition once (honoring feature-on-feature dependencies) into an immutable bitset. Its lookups see only enabled nodes, find nothing below a hidden parent, and do not take a hidden node for a candidate of an ambiguous path.
- Unfiltered `*Schema` / `Node` accessors hide nothing (distinct from "all features enabled", which hides `not <feature>` nodes).

### 4.5 Expressions and Patterns
- `when` and `must` parse into an immutable XPath 1.0 AST (`xpath` subpackage) with QNames bound to `(namespace, prefix, local)` and function names validated against XPath 1.0 + YANG 1.1 functions. Location steps are not statically validated; expressions are never evaluated.
- **Prefixed names** in an expression have the module that the prefix stands for in the file of the statement. This includes the file's own prefix, also inside a grouping that another module uses; it differs from `key`, `refine` and `augment` (§4.1). A prefix that is not declared is a `SyntaxError`.
- **Unprefixed names** have the namespace of the context node (RFC 7950 §6.4.1), also inside predicates. `*` has none. The context node (RFC 7950 §7.5.3, §7.21.5 with errata 4794 and 5807) is:
  - for `must`, and for `when` on a data node, the node itself;
  - for `when` on a `choice`, `case`, `uses` or `augment`, the closest data node, RPC, action or notification around the nodes concerned, which can be the target of the augment itself;
  - in an `input` or `output`, the RPC or action, because the parameters are the children of the node that stands for the operation (§6.4.1). This holds for a `must` directly in the `input`, too.
- **At the root,** which has no namespace, unprefixed names take that of the outermost `choice` around the statement, or else of the module with the `uses`. `XPathUnprefixedAtRoot` reports this at the first such name, once for each place where the statement is used. Unused groupings do not get it, since they can be meant for another place.
- **`When()`** has the condition of the node itself, then those of the `uses` and `augment` statements that added it directly, the innermost first. The conditions of nodes around it are not repeated.
- **Functions** are those of XPath 1.0 §4, `current()` and the YANG 1.1 functions of RFC 7950 §10. The version of the file with the expression decides whether the latter are reported. Each fault is reported at the first call of a function in a statement.
- **Variables** are parsed. YANG binds none (§6.4.1), so an evaluation always fails there, but the compiler does not report it.
- **Faults in an expression** are reported once per statement, also if it holds for many nodes or for none. The position is that of the token concerned if it is in the first string of the argument and before any escape sequence and any line whose indentation is trimmed. Otherwise it is that of the argument, and the message has the number of the character.
- **Limits:** parentheses, predicates and calls can be nested 500 levels deep, and an expression can have 10,000 operators. More is a `SyntaxError`.
- `pattern` statements translate eagerly to RE2 via `internal/xsd2re2`. Each compiled `*Pattern` exposes `Raw`, `RE2`, `Regexp`, `InvertMatch`, `Active`, `ErrorMessage`, `ErrorAppTag`, and `MatchString`.
- An Effective Type has the patterns of all levels, the builtin type's first. A valid string satisfies every one of them (RFC 7950 §9.4.5).
- The translation follows XSD 1.0 Second Edition, appendix F: the whole string has to match, `^` and `$` are ordinary characters, and `\d`, `\w` and the categories cover all of Unicode, in the version of the Go toolchain. `\i` and `\c` are the name characters of XML 1.0 Second Edition. The blocks are the 84 in the table of appendix F.1.1. Where its grammar and its text disagree, the text counts: `{` and `}` have to be escaped.
- RE2 limits a repeat, multiplied by the repeats inside it, to 1000. Higher counts are split into several repeats. A pattern that needs more than 3,355,443 instructions, such as `a{10000000}`, or that nests deeper than RE2 allows cannot be translated.

### 4.6 Extensions and Ecosystem RFCs
- Extension definitions are exposed on `*Module`. Extension instances on `Node`, `*Module`, `*Type`, `*Identity`, and `*Feature` are preserved as immutable `*ExtensionInstance` values (resolved `*ExtensionDef`, optional argument, raw parsed substatements, `Location`).
- **Refine and deviate:** extensions in a `refine` are added after those of the node. Those in a `deviate` follow its kind: `add` appends, `replace` replaces all uses of the same extension, and `delete` removes those with the same extension and argument, without a diagnostic if there are none. In the same way, `replace` just adds if there is nothing to replace. SR OS relies on `delete`. Extensions are the same if their module and name are, whatever the prefix and the revision of the module. Those in a `deviation` itself or in `not-supported` are only checked.
- **`grouping`, `uses` and `augment`:** their extensions are in the `Provenance` of the nodes that they add directly (ADR 0004).
- **`must`** has the extensions written in it, because SR Linux limits constraints that way. Those in other substatements are only in the retained source.
- **Checks:** `UnknownExtension` is an extension that its module does not define. A missing or unexpected argument is a `SyntaxError`. Both are reported wherever the extension stands, also in unused groupings and import-only modules, once per statement.
- **Names:** the prefix has the meaning of the file with the statement, also in a grouping that another module uses, and is needed in the module itself, too. A YANG 1.0 file uses only its own extensions and those of the submodules that it includes itself (RFC 6020 §5.1, §6.3.1); others are `UnknownExtension`. Two extensions with one name in a module and its submodules are a `SyntaxError` (§6.2.1 in both RFCs).
- **Inside an extension** only YANG statements and extensions are valid (RFC 6020 §7.17, RFC 7950 §7.19), so the extensions there are checked like any other. Two parts are not checked: what is below a statement or extension with a `prefix`, `import` or `belongs-to`, such as a whole `module`, because prefixes can have another meaning there; and what is below a statement that is not part of YANG, which the ABNF of YANG 1.0 allows. No names other than those of extensions are resolved, because only the definition says what they mean.
- **Types:** an extension belongs to the level of the `type` statement with it. An Effective Type has those of the level that names the builtin type, because they are no restrictions.
- **Retained source** is as written, without the effect of `refine` and deviations.
- No compile-time extension plugin hooks in v1.
- RFC 8791 `sx:structure`, RFC 8040 `rc:yang-data`, and RFC 7952 `md:annotation` stay generic `*ExtensionInstance`s in v1.
- RFC 7951 §4 module-qualified names are both resolved (`FindDataPath` / `FindSchemaPath`) and produced (`QualifiedName()`, `DataPath()`, `SchemaPath()`) with minimal qualification (module prefix at root and on module transitions).

### 4.7 RPCs, Actions and Notifications
- **Views:** RPCs, actions and notifications are children of their module, container or list in the Schema View and are missing from its Data View. An `*Input`, `*Output` or `*Notification` has both views of its own children. None of these nodes has a `DataPath`, and `FindDataPath` finds none; `SchemaPath` names the `input` or `output`, as in `/m:reset/input/delay`.
- **`DataParent`** skips the RPC, action or notification and its input or output, like a choice. For a node directly in the input of an action it is thus the container or list with the action, and nil in the input of an RPC.
- **Input and output** always exist. One that is not written has no children and the location of its `rpc` or `action`, and an `augment` can add to it.
- **`config`** has no meaning here: `Config()` is false for these nodes and all nodes in them, and `config` statements, also in a `refine`, are ignored (RFC 7950 §7.14.2, §7.14.3, §7.16).
- **Placement** (RFC 7950 §7.15, §7.16): an action or notification cannot be inside an RPC, an action, a notification or a list without a key, at any depth, nor directly in a case. An action cannot be at the top level of a module. A `uses` or `augment` can lead to such a place, so this is checked for each expanded node; `Related` has the node around it that is the reason. It is a `SyntaxError` under both policies. An unused grouping can have an action at its top.

## 5. Diagnostics and `CompilePolicy`

Every finding is a structured `Diagnostic` (`Severity`, typed `DiagnosticCode`, `Message`, `Location` with 1-based line/Unicode-code-point column and optional byte span, `Statement`, `Path`, `UsesChain`, `Related`).

- **Recovery:** parse errors skip only the broken file/subtree; link/expand errors skip dependents only, and names that depend on a failed link are not reported again; contained subtree errors keep siblings.
  - A statement that breaks a rule is left out, and the rest of its file is compiled. Each file records what was left out. A name that is not found is not reported if a statement left out could define it, such as a misspelled `typedef`, `grouping` or `identity` or a `leaf` without a name, or could bring it in, such as a misspelled `include`.
  - A type or typedef that lacks a part because of an error is checked as far as possible, but types that depend on it are not. Automatic enum values and bit positions are not compared if a broken statement could change them. Names are also not reported if a broken revision, `revision-date` or file leaves open which revision an import or include means, or if two modules have the same prefix in a file.
  - A node lacks children if a statement that adds to it has an error, be it the node's own, that of a grouping or an `augment`. If the target of an `augment` is not known because of an error, no name in the namespace of its module is reported as missing. A `refine` with an error leaves the `config` and `default` of its target open.
  - After a syntax error, parsing continues behind the statement concerned. A string without its closing quote is taken to end at the first line that ends a statement or opens a block.
  - A file is left out as a whole, and imports of it are not reported, if its header is not usable (`namespace`, `prefix`, `belongs-to`), its YANG version is not known, or its braces do not match. Its own problems are reported all the same, but only the syntax errors if the braces do not match.
  - An error can hide others in the same file: a missing semicolon those in the next statement, and a string or comment that never ends all but the first syntax error.
- **`Path`** is the schema path of the node that a finding is about: the one with a wrong name, property, default or leafref, the target of a deviation or augment, or the node around a misplaced action or notification. It is empty for findings about statements, types, expressions and the nodes of an unused grouping. If a finding is reported once for several nodes, it is that of the first.
- **`UsesChain`** holds the `uses` statements that led to a finding inside a grouping, innermost first. A fault of the grouping itself is reported once, for its first use. A fault that depends on where the grouping is used, such as a name that a sibling of the `uses` has, is reported for each such use. For a duplicate name, `Related` has the first node and then the `uses` statements that brought it there.
- **Children keying:** children are keyed by `(namespace URI, local name)`. Same local name in different namespaces is valid and silent; duplicate `(namespace, local)` is `DuplicateChildName` (`Error` in both modes). `choice` and `case` do not open a new scope: a node inside a case must differ from the nodes in all other cases, from the siblings of the choice and from the choice itself. Only case names are separate, one scope per choice (RFC 7950 §6.2.1). RPCs, actions and notifications share the scope of the nodes around them; each `input`, `output` and `notification` opens a new one.
- **`CompilePolicy`:** `Mode` (`Strict` default; `Tolerant` preset for `schema-server`) plus per-code `Overrides map[DiagnosticCode]RuleAction` (`Default`, `ForceError`, `ForceWarning`, `ForceInfo`). An override can raise or lower every code of the `Tolerant` preset and every code that is always a `Warning` or `Info`. A lowered error is recovered from as in the preset table. A code that is always an `Error` has no such recovery, so an override of it has no effect. No per-vendor code paths.

### `Tolerant` Preset Rule Table (`Error` in `Strict`, `Warning` in `Tolerant`)

| Code | RFC / Errata | Tolerant Recovery |
| --- | --- | --- |
| `DuplicateImplementedRevision` | RFC 8525 §4; RFC 7950 §5.6.5 | Keep newest revision implemented; older ones become import-only |
| `UnresolvedLeafref` | RFC 7950 §9.9.3; errata 9005 | Keep leaf; target unresolved |
| `LeafrefDerefInPath` | errata 5617 | Store path text; no static resolve for `deref()` |
| `LeafrefToStateData` | RFC 6020 §9.9; RFC 7950 §9.9 (only if `require-instance` is true) | Keep the target |
| `PatternLenient` | RFC 7950 §9.4.6 | Strip `^`/`$`, also from a valid pattern; if it is invalid, also unescape `\/` and retry, else mark inactive |
| `UnappliedAugment` | RFC 7950 §7.17 | Omit augmented nodes; keep augment record |
| `AugmentMandatoryCrossModule` | RFC 6020 §7.15; RFC 7950 §7.17 | Keep nodes |
| `XPathNonStandardFunction` | RFC 7950 §10 | Keep text and AST |
| `XPathFunctionArity` | RFC 7950 §10 | Keep text and AST |
| `SubmoduleCircularInclude` | RFC 6020 §5.1 | YANG 1.0 only: break cycle; process each submodule once |
| `OrphanSubmodule` | RFC 7950 §5.1, §7.2.2 | Skip submodule |
| `TypedefInUnincludedSubmodule` | RFC 7950 §5.1 | Resolve from flat YANG 1.1 submodule scope |
| `DuplicateModuleNamespace` | Unique namespace per module | Compile all modules; flag incoherent set |
| `DefaultViolatesRestriction` | RFC 7950 §7.3.4, §7.6.4, §7.7.4 | Keep the default as written |
| `EmptyList` | `list-stmt` in RFC 6020 §12; RFC 7950 §14 | Keep the list without data nodes |
| `EmptyAugment` | `augment-stmt` and `uses-augment-stmt` in RFC 6020 §12; RFC 7950 §14 | Accept the augment; it has no effect |
| `EmptyInputOutput` | `input-stmt` and `output-stmt` in RFC 6020 §12; RFC 7950 §14 | Accept the `input` or `output`; it has no children |
| `RefineWithoutBlock` | `refine-stmt` in RFC 7950 §14 | YANG 1.1 only: accept `refine x;` as a refine that changes nothing |
| `MisplacedDeviateSubstatement` | `deviate-*-stmt` in RFC 6020 §12, RFC 7950 §14; RFC 6020 §7.18.3.2, RFC 7950 §7.20.3.2 | Apply the substatement as written: `add` sets, `replace` replaces, `delete` removes; no effect in `not-supported` |
| `IncludeRevisionMismatch` | RFC 6020 §7.1.6; RFC 7950 §7.1.6 | Use another revision of the submodule, as if the `include` gave none |
| `IfFeatureWhitespace` | `if-feature-stmt` in RFC 6020 §12; `if-feature-expr` in RFC 7950 §14 | Ignore the whitespace |
| `UnknownExtension` | RFC 6020 §6.3.1; RFC 7950 §6.3.1 | Keep the extension without a definition |

- **`SubmoduleCircularInclude`** applies to YANG 1.0 only. RFC 6020 §5.1 forbids circular chains of imports and includes; RFC 7950 §5.1 forbids only those of imports. A submodule that includes itself is a circle of one. RFC 7950 speaks of including "other" submodules, but has no rule against this, so YANG 1.1 gets no diagnostic for it either.
- **`UnappliedAugment`** is an `augment` whose target does not exist: for one inside a `uses` in the grouping, for one at the top level in the implemented modules. A target in an import-only module thus does not exist either (RFC 7950 §5.6.5). A target that exists but cannot take the nodes, such as a leaf or an `rpc`, is a `SyntaxError`; so is a `case` for a node that is not a choice, a `uses` for a choice, or an `action` or `notification` for a node that is not a container or list (RFC 7950 §7.17).
- **`AugmentMandatoryCrossModule`** is reported once per top-level `augment` that adds mandatory nodes to a node of another module; `Related` has these nodes. A mandatory node is one with `mandatory true` or a `min-elements` above zero, or a container without presence that has one inside (RFC 6020 §3.1, RFC 7950 §3). What other augments add to the new nodes is not counted. A case is never mandatory, so neither is a shorthand node that an augment adds to a choice. The YANG version of the augmenting file counts: 1.0 forbids all mandatory nodes, also in an RPC or notification, 1.1 only configuration, which nothing in there is, and only if the `augment` itself has no `when`.
- **`OrphanSubmodule`** is a listed submodule whose module is not in the set or does not include it, and a YANG 1.1 submodule, listed or not, that is included only by another submodule: in YANG 1.1 a module includes all its submodules itself (RFC 7950 §5.1). In YANG 1.0 a submodule that another submodule includes is part of the module.
- **`TypedefInUnincludedSubmodule`** applies to YANG 1.0 only: a module or submodule uses a typedef defined at the top level of a submodule of its module that it does not directly include (RFC 6020 §5.1, §7.1.6). Under `Tolerant`, the typedef is resolved from the module's flat YANG 1.1 submodule scope. A YANG 1.0 submodule referencing a typedef of its parent module is `UnknownType` under both policies (RFC 6020 §7.2.2).
- **`PatternLenient`** is a `pattern` that is not a valid XSD regular expression or is beyond the limits of RE2, reported once per statement. Under `Tolerant` a leading `^` and a trailing `$` are removed, `\/` becomes `/`, and the result is tried once. If it works, `RE2` and `Regexp` hold it and `Raw` stays as written. If not, the pattern is inactive: `MatchString` accepts every string, also with `invert-match`. In a valid pattern, XSD takes `^` and `$` literally. `Strict` does so without a diagnostic, so `^a$` matches only the string `^a$`. `Tolerant` takes a leading `^` and a trailing `$` as the anchors that the author most likely meant, so `^a$` matches `a`, and reports it as a warning. It leaves the pattern as written if it is not valid without them, and never changes a `^` or `$` elsewhere in it. The mode alone decides this: an override of the code changes only the severity.
- **`DuplicateModuleNamespace`** covers every module in the set, import-only ones too. Revisions of one module share a namespace without a diagnostic. A name that two implemented modules define in a shared namespace is still `DuplicateChildName`.
- **`EmptyList`, `EmptyAugment` and `EmptyInputOutput`:** the ABNF requires at least one data definition, or for an augment also a `case` or, in YANG 1.1, an `action` or `notification`. The substatement tables contradict it with `0..n` for each kind (RFC 6020 §7.8.1, §7.13.2.1, §7.13.3.1, §7.15.1; RFC 7950 §7.8.1, §7.14.2.1, §7.14.3.1, §7.17.1), and libyang, pyang, ConfD, goyang, yangson and OpenDaylight YANG Tools accept an empty list and augment. An empty augment is accepted for a target of any kind, because Arista models describe leaves that way. A `uses` satisfies the grammar even if its grouping is empty. Descriptions, `typedef`, `grouping`, `must`, extension statements and, in a list, actions and notifications do not. `EmptyInputOutput` applies to `rpc` and `action`; an `input` or `output` that is not written at all is valid.
- **`RefineWithoutBlock`:** RFC 6020 §12 allows `refine x;`, so a YANG 1.0 module gets no diagnostic. Braces with nothing between them are valid in both versions.
- **`IncludeRevisionMismatch`** is an `include` with a `revision-date` for which the set has only other revisions of the submodule, or a file without a revision. SR Linux ships `ietf-snmp` like that. The `include` then counts as one without a `revision-date`, so it gets the revision that another `include` in the module asks for, if the set has that one, or else the newest. It does not matter whether the revision used is older or newer, or lists the one asked for in its history. The message names both. It is reported once per module and revision. If two includes ask for different revisions and the set has both, that is still a `SyntaxError`. An `import` by revision is not relaxed: it stays `MissingImport`.
- **`IfFeatureWhitespace`** is an `if-feature` whose argument starts or ends with spaces, tabs or line breaks, as in some SR Linux releases, and is valid without them. It applies to both YANG versions. `Raw` keeps the text as written.
- **`MisplacedDeviateSubstatement`:** both RFCs have one substatement table for all kinds of deviation, but an ABNF rule for each kind that permits less: `type` only in `replace`; `config`, `mandatory`, `min-elements` and `max-elements` only in `add` and `replace`; `must` and `unique` only in `add` and `delete`; nothing in `not-supported`; and in YANG 1.1 one `default` in `replace`, where the table has `0..n`. Each substatement beyond the ABNF is reported and, under `Tolerant`, applied as written, because vendor models rely on it: a `delete` of a `type` followed by an `add` of another replaces the type, and several defaults in `replace` all count. What the table does not permit either, such as a second `type`, is a `SyntaxError`.

- **`Tolerant` only, `Warning`:** `DeviateNotSupportedRetained` (RFC 7950 §7.20.3) keeps nodes annotated `DeviatedNotSupported`. `Strict` removes them and emits no diagnostic, because `deviate not-supported` is valid YANG. It is reported for each `deviate not-supported`. The mode alone decides whether the nodes stay: an override changes only the severity of the warning and has no effect under `Strict`.
- **Always `Warning`:** `XPathFunctionRequiresYang11`, `Yang10UnknownStringEscape`, `RangePlusSign`, `ByteOrderMark`, `MinElementsAboveMax`, `RequireInstanceOnDerivedType`.
- **`Yang10UnknownStringEscape`** is a backslash in a double-quoted string that starts no known sequence. In YANG 1.0 its meaning is undefined (RFC 6020 §6.1.3, erratum 4911); the backslash is kept as written. In YANG 1.1 it is a `SyntaxError` (RFC 7950 §6.1.3).
- **`RangePlusSign`** is a `range` with a boundary such as `+5`, reported once per `range`. The ABNF of `range-boundary` has no plus sign, but a boundary must match the type (§9.2.4 in both RFCs), and integers and decimal64 values may start with one (§9.2.1, §9.3.1). The boundary means the same as without the sign. `length` has no such text: its values are non-negative integers (§9.4.4), so a sign there is a `SyntaxError`.
- **`ByteOrderMark`** is U+FEFF at the very start of a file. YANG files are UTF-8 (§6 in both RFCs), where the mark has no function and the ABNF has no place for it (RFC 3629 §6). It is skipped; it counts in byte offsets but not as a column. Anywhere else it is an ordinary character.
- **Always `Info`:** `CanonicalStatementOrder`, `RevisionStatementOrder`, `KeyLeafHasDefault`, `XPathUnprefixedAtRoot`.
- **`CanonicalStatementOrder`** (RFC 7950 §14) is reported at most once per module or submodule file, at the first statement that is out of order. The message gives the number of such statements in the file: those that follow, under the same parent, a statement that the canonical order puts after them. Module sections in the wrong order are a `SyntaxError` instead.
- **Always `Error`:** unreadable module files, `SyntaxError`, `MissingImport`, unknown type/identity/feature, `UnknownGrouping`, `DuplicateChildName`, `UnknownChildName`, `InvalidDefault`, `InvalidRequireInstance`, identity/feature/leafref cycles, and any failure whose structure would have to be guessed.
- **`UnknownIdentity`** is a `base` that names an identity that does not exist or that the file cannot use. In YANG 1.0 a file uses only its own identities and those of the submodules that it includes, and a submodule cannot use those of its module (RFC 6020 §5.1, §7.16.2). Unlike for typedefs, `Tolerant` does not relax this.
- **`IdentityCycle`** is reported at the `base` that closes the circle; `Related` has the other `base` statements in it (RFC 7950 §7.18.2). Two identities with one name in a module and its submodules are a `SyntaxError` (§6.2.1).
- **`UnknownFeature`** is an `if-feature` that names a feature that does not exist or that the file cannot use (§4.4), reported once per name in a statement.
- **`FeatureCycle`** is reported at the `if-feature` that closes the circle; `Related` has the other `if-feature` statements in it (RFC 6020 §7.18.1, RFC 7950 §7.20.1). Two features with one name in a module and its submodules are a `SyntaxError` (§6.2.1).
- **`UnknownGrouping`** is a `uses` whose grouping does not exist, or is not visible to a YANG 1.0 file.
- **`UnknownChildName`** is a `key`, `unique`, choice `default`, `refine` or `deviation` that names a node that does not exist: a key that is not a child of the list, a `unique` path with a step that is not a child of the node before it, a default that is not a case of the choice, a `refine` whose target is not in the grouping, or a `deviation` whose target is not in the implemented modules (RFC 7950 §7.8.2, §7.8.3, §7.9.3, §7.13.2, §7.20.3). A `choice` and a `case` count as steps, so a leaf inside a choice is not a child of the list.
- **`MissingImport`** is an `import` or `include` whose target the set does not have: no module or submodule with that name, no module at the given revision, or a submodule that belongs to another module. A submodule at another revision is `IncludeRevisionMismatch`. A target that is left out because of errors in its own file is not reported again.
- **`SyntaxError`** covers text that cannot be parsed and every violation of the grammar of the declared YANG version that has no code of its own: unknown, misplaced, missing or repeated statements, and malformed arguments. It also covers arguments that leave a node without a definite meaning: a `key` or `unique` that names an existing node that is not a leaf, a repeated key, `config true` below `config false`, a `min-elements` or `max-elements` value above 2^64-1, a grouping that uses itself, directly or through others, a `refine` or `deviate` with a property that its target cannot have, a `deviate` that adds what is there or replaces or deletes what is not (§4.1), a deviation in an import-only module, an `action` or `notification` in a place that §4.7 excludes, and the combinations of properties that §4.3 lists. For types and typedefs without a dedicated code, it covers builtin-named, duplicate, shadowing and circular typedefs; incompatible, missing or unrestrictable type substatements (including YANG 1.0 restrictions on `enumeration` or `bits` and `empty` or `leafref` union members); invalid, out-of-order or widened `range` or `length` restrictions; and duplicate, out-of-range, exhausted, added or renumbered `enum` or `bit` definitions. And it covers links that the RFCs forbid in every case:
  - an `include` between YANG versions, and an `import` by revision of a YANG 1.1 module from YANG 1.0 (RFC 7950 §12);
  - a prefix that is not declared in the file, or is declared twice (RFC 7950 §7.1.4);
  - a module that imports itself, directly, through its submodules or through other modules (RFC 7950 §5.1);
  - imports of several explicit revisions of one module in one YANG 1.0 file (RFC 6020 §7.1.5);
  - includes of several revisions of one submodule within a module (RFC 6020 §7.1.6; RFC 7950 §5.1, §7.1.6).

## 6. Performance Budgets and Memory Layout

- **SR Linux baseline target** (~380–470 `.yang` files, ~5 MB source): `< 1s` compile time on a modern multi-core CPU and `< 100 MB` live retained heap after `Compile()` + GC. The complete compiler takes about 225 ms and 18 MB for SR Linux v24.3.1 ([ticket 21](../.scratch/yang-go-v1/issues/21-performance-and-final-checks.md#comments)). The first measurement, 136 to 145 ms and 12.5 MB with the passes that existed then, is in [ticket 18](../.scratch/yang-go-v1/issues/18-first-sr-linux-run.md#comments).
- **Interning & sharing:** namespace URIs, `*Type` chains, compiled `*Pattern` (`*regexp.Regexp`), and `if-feature` conditions are interned per `*Schema`. Expanded `Node`s remain distinct while sharing immutable metadata pointers.
- **Post-freeze GC:** in default mode (AST retention off), Pass 9 drops all references to the Statement AST, temporary symbol tables, and unexpanded grouping trees.
- **Branch child index:** deterministic slice for zero-alloc `iter.Seq[Node]` iteration; linear scan for small branches (`<= 16` children), read-only lookup map built at freeze for larger branches.
- **Benchmarks:** `go test -bench` covering full compile wall time/allocs, post-GC `HeapAlloc`, and hot-path `FindDataPath`/`DataChild`/`View.DataChildren`, tracked with `benchstat`.

## 7. Conformance Test Strategy

- **Tier 1 (default `go test`):** small committed fixtures, one per RFC clause/errata and at least one negative fixture per `DiagnosticCode` asserting severity in both `Strict` and `Tolerant`.
- **Tier 2 (`Strict` gate):** external pinned YangModels (IETF + OpenConfig + RFC 9911 common-types modules) must compile with zero `Error` diagnostics.
- **Tier 3 (`Tolerant` gate):** external pinned vendor trees (SR Linux, SR OS, Juniper, Arista EOS) must compile in `Tolerant`; `Strict` failures are inventoried.
- **Pass criteria:** non-nil `*Schema` plus committed golden snapshots of per-module `(severity, code)` diagnostics and structural fingerprints of the nodes `(SchemaPath, kind, builtin)`. Drift in either direction fails CI.
- **External model sets:** `scripts/fetch-models.sh` fetches them from public repositories, each at a pinned commit, into `.models/`, which git ignores. The runs in `internal/conformance` need the `conformance` build tag, so the default `go test ./...` needs neither the models nor a network. Without the models they fail. `SRLINUX_MODELS` names another directory to take the SR Linux models from.

  | Set | Models | Without |
  | --- | --- | --- |
  | `ietf` | IETF RFC and IANA modules of YangModels; IEEE modules only as imports | drafts, which are not finished standards; `ietf-template`, which is a form and not a model |
  | `rfc9911` | `ietf-inet-types` and `ietf-yang-types` of RFC 9911 alone | |
  | `openconfig` | OpenConfig v5.11.0 | |
  | `srlinux` | SR Linux v24.3.1 | |
  | `srlinux-25.10` | SR Linux v25.10.3, which has `if-feature` expressions with a space at their end | `openconfig-srl-deviations`, which deletes a default `oc-acl:LOG_NONE` where the leaf has `LOG_NONE` |
  | `sros` | SR OS 25.7.R1 | `nokia-combined`, a second copy of the other modules |
  | `junos` | Juniper 24.2R1.17 for `junos`, configuration and RPCs | the copies with extensions |
  | `eos` | Arista EOS 4.31.1F; modules that it does not ship come from the IETF set | `arista-rcf-rcf-open-config`, which has keys that are not in their lists |

  Of several revisions of a module, the newest is implemented and the others are import-only. The sets and the reasons for what they leave out are in `internal/conformance/sets_test.go`.
- **CI:** each pull request and push to `main` runs the default tests, also with the race detector. The conformance run, with the comparison with `pyang`, is weekly and on demand.
- **Golden files:** `testdata/<set>.<policy>.golden` has the number of diagnostics by module, severity and code, the place of each error, and for each module the number of its nodes and a hash of their paths, kinds and builtin types. The path is the schema path, because nodes in RPCs and notifications have no data path. Any difference fails the run. A set without a schema fails too, except for vendor models under `Strict`, whose errors are only recorded. A golden file is never updated to hide a finding: an error in a standard model is for a human to decide.

  ```bash
  scripts/fetch-models.sh
  go test -tags conformance -count=1 ./internal/conformance
  # To see which nodes differ, write them before and after a change and compare
  mkdir -p /tmp/nodes && go test -tags conformance -count=1 -run TestGolden ./internal/conformance -dump /tmp/nodes
  # Accept the new results after a look at the difference in git
  go test -tags conformance -count=1 -run TestGolden ./internal/conformance -update
  # Compile time, allocations, live heap and lookups
  go test -tags conformance -run '^$' -bench . -benchtime 20x -count 10 ./internal/conformance
  ```
- **Differential oracle:** `go test -tags conformance -run TestPyang ./internal/conformance -pyang python3` compares the path, kind and builtin type of every node of the standard sets with those of `pyang`. The two agree on all nodes with pyang 2.6.1. Two habits of pyang are taken into account: it applies the augments of import-only modules, and those of every revision that it is given.

## 8. Migration Path from `goyang` (`schema-server`)

- **Delete outright:** synthetic `__root__`, `buildReferencesAnnotation` / `REF_*` annotations, `normalizePath`, `getChildren`/`getParent`/`findChoiceCase`, `.Extra` scraping (`must`/`if-feature`/`presence`), and `FindModuleByPrefix`/`RootNode` workarounds.
- **Keep as thin adapters:** protobuf `SchemaElem` conversion, gNMI `ExpandPath`/`BuildPath` key population, reload/config identity, and file discovery (`helpers.go`).
- **Invocation:** `NewSchema`/`Reload` build an explicit Schema Set over `fs.FS`, compile with `Tolerant`, and log diagnostics via `logr`.
- **Rollout:** single-branch rewrite of `pkg/schema` → validate with existing tests and SR Linux protobuf fingerprint diff vs `goyang` → hard cutover removing `goyang`. External protobuf contract remains unchanged in this migration.
