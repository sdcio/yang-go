Type: grilling
Status: resolved
Blocked by: 04, 06

## Question

What is the public Go API shape of the Compiled Schema Tree? Decide: node types (typed versus generic); navigation by path, with prefix and module-qualified lookup; how choice and case appear to callers; how RPCs, actions and notifications are reached; and concurrency and immutability guarantees. Check the answer against the `schema-server` call sites it has to replace.

## Answer

Decided by the user:

- **Node representation (Q1):** typed concrete structs behind a sealed `Node` interface (`*Container`, `*List`, `*Leaf`, `*LeafList`, `*Choice`, `*Case`, `*AnyData`, `*AnyXML`, `*RPC`, `*Action`, `*Input`, `*Output`, `*Notification`). Common read-only accessors (`Name`, namespace/module, parent, location, description, config, etc.) live on `Node`; child storage exists only on branch kinds. No exported mutable fields and no untyped `Extra` map crutches.
- **Root and module topology (Q2):** `*Schema` is the root object (not a `Node`) holding all modules in the set, with top-level lookup across implemented modules. `*Module` is a separate object (not a `Node`) holding its top-level data nodes, RPCs, notifications, typedefs, identities, and features. Import-only modules expose typedefs/identities/groupings with no data nodes (ticket 05); augment-only modules have no original top-level nodes. `Node.Module()` and `Node.Parent()` (`nil` at top level) connect the tree to its module. Replaces `schema-server`'s synthetic `__root__`.
- **Child identity and lookup (Q3, Q7):** `(namespace, local name)` is the authoritative child key. Both qualified and unqualified lookup are first-class on branch nodes and `*Schema`:
  - `DataChild(namespace, local string) Node` / `SchemaChild(namespace, local string) Node` for exact qualified lookup.
  - `DataChildrenByName(local string) []Node` / `SchemaChildrenByName(local string) []Node` returning all matches (0 = not found, 1 = unambiguous, >1 = caller decides, e.g. `schema-server`'s policy, never silent first-match).
  - String paths use RFC 7951 module-name qualification (`/module:a/b/other-mod:c`) with separate `FindDataPath(path string) (Node, error)` (skips `choice`/`case`, data nodes only) and `FindSchemaPath(path string) (Node, error)` (walks `choice`/`case`, `rpc`/`action`/`notification`, `input`/`output`). Unprefixed segments inherit the parent's module/namespace; an ambiguous unprefixed root returns a typed `AmbiguousPathError` carrying the candidate `[]Node`.
  - Import-prefix resolution lives on `*Module` (`Module.ResolvePrefix(prefix string) *Module`), since prefixes are local to one module.
- **Choice and case (Q4):** preserved as real `*Choice`/`*Case` nodes in the schema view (with implicit shorthand cases materialised as `*Case`), and transparently skipped in the data view (including YANG 1.1 nested choice-in-choice) for children enumeration, child lookup, and data-parent walks. `Parent()` remains the schema parent.
- **RPCs, actions, and notifications (Q5, Q10):** first-class compiled node kinds with full eager resolution (types, `uses`, augments, `must` on `input`/`output`), reachable from `*Module` (top-level `rpc` and `notification`) and from branch nodes that legally contain them (`action` and `notification` under `container`/`list`), and excluded from data-view traversal. `*Input` and `*Output` are concrete `Node` types, always materialised on `*RPC` and `*Action` (`rpc.Input()`, `rpc.Output()`).
- **Feature views (Q8):** `*Schema` and `Node` methods are always unfiltered. `schema.View(enabled FeatureSet) *View` returns a lightweight immutable `*View` (`*Schema` + evaluated bitset) exposing `IsEnabled(n Node) bool`, `IsEnumEnabled`, `IsBitEnabled`, `IsIdentityEnabled`, plus filtered `DataChildren`, `DataChild`, `DataChildrenByName`, and `FindDataPath`.
- **Reverse leafref index (Q9):** populated during Pass 8 before freeze and exposed natively on `*Leaf` and `*LeafList` (`ReferencedBy()`), replacing `schema-server`'s post-compile `Annotation["REF_*"]` walk in `references.go`.
- **Immutability, concurrency, and collections (Q6, Q11):** deeply immutable from the moment `Compile()` returns; unlimited concurrent reads with zero locking and zero lazy mutation (schema reloads in `schema-server` compile a new `*Schema` and swap). Collection and tree iteration use Go 1.23+ `iter.Seq[T]` (zero-alloc, impossible to mutate internal slices), with defensive-copy or indexed helpers only where random access is needed.

