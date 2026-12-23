# Extensions of `grouping`, `uses` and `augment` in `Provenance`

An extension written in a `grouping`, `uses` or `augment` statement is not part of any node, yet vendor models give it a meaning for the nodes that the statement adds: SR Linux writes `first-released` in an `augment` and `delivery-node-override` in a `grouping`. The compiler does not know what an extension means, so we expose these in `Provenance` of the nodes that the statement adds directly, each marked with the kind of statement it came from and innermost first, and keep `Node.Extensions()` for what is written for the node itself, also by a `refine` or `deviate`.

## Considered Options

- **Leave them out**: loses information that callers need, unless they retain and search the source statements.
- **Copy them to `Extensions()` of each node**: a caller could not tell that `first-released` was written for the whole augment, and an extension meant only for the grouping would look like a statement about every node in it.

## Consequences

- A caller that wants an extension to apply to added nodes must read `Provenance` too, and look at the parents of a node for what applies to nodes further down. This is how `When()` works for conditions.
- `when` and `if-feature` of a `uses` or `augment` do appear on the node, because the RFCs define that they apply to it. No RFC does so for extensions.
