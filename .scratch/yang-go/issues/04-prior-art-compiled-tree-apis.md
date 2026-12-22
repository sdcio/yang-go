Type: research
Status: resolved
Blocked by:

## Question

How do existing YANG implementations structure the path from parsed statements to a navigable schema tree, and what API shapes do they expose? Compare libyang (C, context and schema node API), pyang, `openconfig/goyang`, `openconfig/ygot`, and any other Go or Rust YANG libraries found on the internet. Cover: how each represents the compiled tree (typed nodes or generic), how it handles prefix and module-qualified lookup, choice/case flattening, immutability and concurrency, memory per node, and error reporting. Use the local `libyang-rust`, `libyang-python`, `yang-parser`, and `newschemaserver` for context.

## Answer

Full comparison, API snippets, and sources are in [research/04-prior-art-compiled-tree-apis.md](../research/04-prior-art-compiled-tree-apis.md).

- Strongest pattern: keep the parsed AST separate from an immutable compiled schema, as libyang and `yrepo` do. `goyang` and `sdcio/yang-parser` lower into a second tree, but keep per-node maps and pinned ASTs, which cost memory.
- Key nodes by (module or namespace, name) so prefix and namespace lookup is correct. `goyang` and `ygot` collapse them to local names.
- Keep `choice` and `case` in the compiled tree, and offer a transparent data-view traversal that flattens them.
- Return structured, non-fatal diagnostics with spans and `uses` provenance. `pyang` and `yrepo` do this. `sdcio/yang-parser` uses panic and recover, which is fail-fast.
