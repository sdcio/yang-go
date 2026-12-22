# Typed Concrete Nodes and Namespace-Keyed Children

We represent compiled schema nodes as typed concrete structs (`*Container`, `*List`, `*Leaf`, `*LeafList`, `*Choice`, `*Case`, `*AnyData`, `*AnyXML`, `*RPC`, `*Action`, `*Input`, `*Output`, `*Notification`) behind a sealed `Node` interface, with `*Schema` as the root and `*Module` as a separate non-`Node` type, and key branch children authoritatively by `(namespace URI, local name)`. This eliminates the entire class of `goyang` workarounds in `schema-server` — synthetic `__root__` nodes, untyped `Extra` maps for standard statements, silent first-match collisions across namespaces, and manual `choice`/`case` skipping.

## Considered Options

- **Single generic `Entry` struct** (like `goyang`): forces runtime kind checks everywhere, carries irrelevant fields on every leaf, and encourages untyped `Extra` / `Annotation` bags.
- **Key children by local name only**: violates YANG's namespace scoping when two modules augment the same container with identically named nodes.

## Consequences

- Unqualified lookup (`DataChildrenByName` / `SchemaChildrenByName`) returns all matching candidates (`[]Node`) so callers explicitly handle ambiguity instead of receiving an arbitrary first match.
- Adding a new YANG node kind is a breaking addition to the sealed `Node` interface, which is acceptable because YANG 1.0/1.1 node kinds are closed by the RFCs.
