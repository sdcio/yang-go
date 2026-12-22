# Prior Art: From Parsed YANG Statements to Compiled Schema Tree APIs

## Summary

Across C, Python, Go, and Rust YANG toolchains, implementations diverge sharply along three architectural axes:

1. **Parsed-vs-compiled separation**: `libyang` (C) and `yrepo` (Rust) build a distinct, immutable compiled schema representation separate from the raw statement AST (`lysp_*` vs `lysc_*`; `Repository` syntax tree vs `Arc<Library>` snapshot). By contrast, `pyang` and `freeconf/yang` mutate the parsed AST in place (`Statement.i_*` attributes; `meta.Compile` mutating `meta.*` structs), while `goyang`, `sdcio/yang-parser`, and `zebra-rs/libyang` lower the AST into a second schema tree (`Entry` or `schema.Node`) with varying degrees of AST retention.
2. **Typed vs uniform nodes**: `libyang` (intrusive C struct prefixing), `freeconf/yang` (concrete structs behind small capability interfaces), and `sdcio/yang-parser` (sealed Go interfaces per node kind) give callers typed node kinds and avoid leaf-side child storage (except `sdcio/yang-parser`, which embeds `*node` with two eagerly allocated maps on every leaf). `goyang`, `pyang`, `yrepo`, and `zebra-rs/libyang` use a single uniform node type (`Entry`, `Statement`, `SchemaNode`) discriminated by a kind tag.
3. **Choice/case handling & namespace-qualified lookup**: Retaining `choice`/`case` in the compiled tree (for `augment`/`deviation`/mutual-exclusion semantics) while offering a **data-view traversal** that skips wrappers (`lys_getnext` in `libyang`, `ModuleRecord::data_children` / `Library::data_child` in `yrepo`, `util.search_data_node` in `pyang`) is the cleanest pattern. Flattening directly into a local-name-only map (`sdcio/yang-parser`'s `ModelSet`, `goyang`'s `Entry.Dir`, `ygot`'s `yangschema.Tree` stripping prefixes) simplifies lookups at the cost of RFC 7950 §7.13/§7.17 namespace collision bugs when modules augment the same parent with identical local names.

---

## Comparison Table

| Project | Language | Tree representation | Lookup model | Choice/case handling | Immutability / concurrency | Error reporting | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| **CESNET/libyang** (v3.13.5) | C | Dual tree: `lysp_*` (parsed) + `lysc_*` (compiled). Intrusive base `struct lysc_node` (80 B on 64-bit) embedded at offset 0 of typed structs (`lysc_node_container`, `_leaf`, `_list`, `_choice`, `_case`, etc.); intrusive `next`/`prev` sibling lists; sized arrays; interned string dict (`ly_dict`). | Module-aware: `lys_find_child(parent, module, name, ...)`, JSON-module-qualified `lys_find_path(ctx, ctx_node, path, output)` and `lys_find_xpath(...)`; `ly_ctx_get_module[_ns|_implemented]`. | Preserved in compiled tree (`lysc_node_choice`, `lysc_node_case` including implicit cases); children of sibling cases are linked as siblings with `parent` pointing to their `case`. `lys_getnext()` skips `choice`/`case` by default unless `LYS_GETNEXT_WITHCHOICE` / `LYS_GETNEXT_WITHCASE` is passed. | Mutable during load/compile (recompiles context; modules cannot be removed). Post-load: `const ly_ctx` reads + `ly_dict` (lock-protected) are documented thread-safe for concurrent readers. | `LY_ERR` return code + `LY_VECODE` validation code; structured `struct ly_err_item` (level, err, vecode, msg, data_path, schema_path, line, apptag) stored per-context & per-thread (`ly_err_first`/`ly_err_last`). | Reference implementation for RFC 7950 semantics and low memory footprint (~96–136 B/node + interned strings). |
| **holo-routing/yang3** (v0.17.0) | Rust (FFI to libyang3) | Thin stack handle `SchemaNode<'a>` (`&'a Context`, `*mut lysc_node`, `SchemaNodeKind`, 24 B) over C `lysc_*`. | Delegates to libyang: `Context::find_path`, `Context::find_xpath`, `get_module[_implemented]`, `SchemaNode::children` / `traverse`. | Exposes `Getnext` iterator with `IterSchemaFlags` (`WITH_CHOICE`, `NO_CHOICE`, `WITH_CASE`, `INTO_NP_CONT`, `OUTPUT`). | `unsafe impl Send + Sync for Context`; load methods require `&mut self`, query methods take `&self`, borrowing lifetimes tie `SchemaNode<'a>` to `&'a Context`. | `Result<T, yang3::Error>` populated from `ly_err_last` (`errcode`, `msg`, `path`, `apptag`). | Used by local `/home/mava/projects/libyang-rust`. |
| **CESNET/libyang-python** | Python (CFFI to libyang) | Subclass hierarchy `SNode` (`SContainer`, `SList`, `SLeaf`, `SChoice`, `SCase`, ...) + `PNode` hierarchy. Forces `LY_CTX_SET_PRIV_PARSED` so each `SNode` holds both `lysc_node*` and `lysp_node*`. | `Context.find_path` (via `lys_find_xpath`), `get_module`, `SNode.children()`, `SNode.iter_tree(full=...)`. | `SContainer.children(with_choice=False)` / `SChoice.children(with_case=False)` wrap `lys_getnext` flags; `iter_tree` walks `lysc_node_child` directly. | Inherits C libyang context mutability; no Python lock around `Context`. | Raises `LibyangError` constructed from `ly_err_first`/`ly_err_last`. | Used by local `/home/mava/projects/libyang-python`. Retains parsed tree in memory. |
| **mbj4668/pyang** | Python | Single uniform AST node `Statement` (`__slots__` + `__dict__`) mutated in place across 15+ validation phases (`_validation_phases`), attaching `i_children`, `i_config`, `i_module`, `i_type_spec`, etc. | Module-aware helper functions: `statements.search_child(children, modulename, ident)` (keeps wrappers), `util.search_data_node(...)` (skips `choice`/`case`/`input`/`output`), `util.prefix_to_module(...)`. | `v_expand_1_children` materializes shorthand cases as artificial `case` statements inside `choice.i_children`; `choice`/`case` remain in `i_children`, skipped only by data-node search helpers. | Fully mutable (`internal_reset()` strips `i_*`); `Context` and `Statement` are not thread-safe for mutation; read-only traversal after `validate()` is convention only. | Accumulated list `ctx.errors` of `(Position, code, args)` with 4 severity levels (1=critical..4=warning); `Position` tracks `ref`, `line`, and `uses_pos` expansion chain. | Used by local `/home/mava/projects/newschemaserver`. Deep-copies `Statement` subtrees on `uses` expansion. |
| **openconfig/goyang** | Go | Uniform god-struct `Entry` (~25 exported fields, `Kind EntryKind`, `Dir map[string]*Entry`), lowered from AST `Node` via `ToEntry(Node)` and cached in `Modules.entryCache`. | `Entry.Find(path)`: resolves prefix on first segment of absolute paths via `FindModuleByPrefix`, then **strips prefixes** (`_, part = getPrefix(part)`) and looks up `e.Dir[part]` by local name only. `Entry.Namespace()` / `InstantiatingModule()` walk parent chain. | `FixChoice()` inserts implicit `CaseEntry` nodes; `ChoiceEntry`/`CaseEntry` remain in `Entry.Dir`. `Entry.Find` does **not** skip `choice`/`case`. | Mutable exported fields on `Entry`. `Modules` protects `byNS` (`nsMu`) and `entryCache` (`entryCacheMu`), but `Entry` trees themselves have no immutability guarantees. | Per-node `Entry.Errors []error` collected/deduplicated/sorted via `Entry.GetErrors()` and returned as `[]error` from `Modules.Process()` / `GetModule()`. | High memory per node: ~350–400 B struct + eager `Extra` map on every leaf/dir + `Dir` map on dirs + retained AST `Node`. |
| **openconfig/ygot** | Go | Codegen: consumes goyang `*yang.Entry` -> `ygen.IR` (`ParsedDirectory`, `NodeDetails`) + `yangschema.Tree` (`ctree.Tree` of leaves) -> generated typed `GoStruct`s. Runtime: `ytypes.Schema` embeds gzipped-JSON stripped `map[string]*yang.Entry`. | `yangschema.Tree` strips prefixes (`removeXPATHNamespaces`); `ytypes` maps `GoStruct` struct tags (`path:"..."`) against `SchemaTree` and `util.StripModulePrefixes`. | Flattened during codegen (`ygen`) and runtime validation/unmarshal via `util.FindFirstNonChoiceOrCase(e)` (walks through `Choice`/`Case` into direct data children). | Generated `GoStruct`s are plain mutable Go structs (caller synchronizes); `SchemaTree` is read-only after unmarshal of embedded JSON. | `util.Errors` (`[]error`) aggregated across recursive `Validate` / `ygen` passes. | Optimized for OpenConfig Go codegen + runtime validation rather than general-purpose schema compiler API. |
| **sdcio/yang-parser** (local `yang-parser`) | Go | Sealed typed interfaces (`ModelSet`, `Model`, `Tree`, `Container`, `List`, `ListEntry`, `Leaf`, `LeafList`, `Choice`, `Case`) backed by unexported structs embedding `*node`. | `Child(localName string)` and `Descendant([]string)` look up `n.children[localName]` by **local name only** (`ModelSet` merges all modules into one root map); `Node.Namespace()` / `Module()` exist as metadata. | **Dual representation**: `addChildren` flattens case data children directly into parent's `children map[string]Node` **and** keeps `Choice` nodes separately in `n.choices []Node` (`Choices()`). | Effectively immutable after `Compile*` (all struct fields unexported except `node.Desc`/`node.Ref`); no locks needed for concurrent reads (unverified for `xpath.Machine` evaluation state). | Fail-fast `panic`/`recover` inside `Compiler` (`c.error` panics with `ErrorContext` + msg -> single `error` returned); separate `[]xutils.Warning` for XPath warnings; runtime validation returns RFC 6241 `mgmterror` errors. | Local fork of DANOS/Vyatta YANG compiler. Eagerly allocates `children` + `defChildren` maps on every leaf via `makenode()`. |
| **freeconf/yang** | Go | Distinct concrete structs (`*Module`, `*Container`, `*List`, `*Leaf`, `*LeafList`, `*Choice`, `*ChoiceCase`, `*Rpc`, ...) behind fine-grained interfaces (`Meta`, `Definition`, `HasDataDefinitions`, `Leafable`, etc.). | `meta.Find(p, path)` resolves `prefix:` only on `*Module` via `ModuleByPrefix(prefix)`, then drops prefix on nested segments; `Definition(ident)` checks `notifications`, `actions`, `dataDefsIndex[ident]` (local name only). | Preserves `*Choice`/`*ChoiceCase` in `dataDefs` slice **and** indexes case data children into parent's `dataDefsIndex` map (recursively via `addDataDefinitionWithoutOwning`), so `Definition(ident)` finds flattened children directly. | AST mutated in place during `meta.Compile(root)`; post-compile fields are unexported with getter methods (effectively read-only via public API, no internal locks). | Fail-fast single `error` returned from `meta.Compile` with `SchemaPath(node)` prefix; no multi-error accumulation or source line/col in compile errors. | Lighter leaf structs (no child map on `*Leaf`), preserves declaration order via `dataDefs []Definition` alongside `dataDefsIndex` map. |
| **trislu/yrepo** (v0.7.3) | Rust (pure) | Per-module flat arena `Vec<SchemaNode>` indexed by `NodeId = usize` inside immutable `Arc<Library>` snapshot; uniform `SchemaNode` with `NodeKind` enum. Separate syntax tree via `Repository::statement()`. | Distinguishes schema vs instance lookup: `resolve_abs_schema_node_id(module, path)` (walks effective tree) vs `ModuleRecord::data_child(id, name)` (local name) and `Library::data_child(module, id, ns, name)` (checks `instance_module`'s namespace). | Keeps `Choice`/`Case`/`Input`/`Output` as real nodes (`NodeKind::is_wrapper()`, shorthand cases materialized); `ModuleRecord::data_children(id)` and `Library::data_child(...)` transparently look through `choice`/`case`. | `Repository` is mutable workspace (`upsert`/`remove`); `Repository::compile()` returns an immutable `Arc<Library>` snapshot (`Send + Sync`, lock-free concurrent reads). | Never fails compilation on user content errors: returns `Outcome { library: Option<Arc<Library>>, diagnostics: Vec<Diagnostic> }` with LSP `Severity`, `DiagnosticCode`, `url`, and byte `Range<usize>`. | Exemplary modern Rust design: explicit `origin_module` vs `instance_module` (RFC 7950 §7.13), arena layout, snapshot immutability. |
| **zebra-rs/libyang** (v2.5.0, crates.io `libyang`) | Rust (pure) | Uniform `Rc<Entry>` tree built by `to_entry(&store, module)` after 4-stage `parol` parse -> AST -> `YangStore` resolve -> `Entry`. Children in `RefCell<Vec<Rc<Entry>>>`. | Linear scan of `ent.dir.borrow()` (`Vec<Rc<Entry>>`) by `name`; `YangStore::find_module` / `find_submodule`. | Flattens case children directly into parent `dir`, tagging flattened entries with `choice: RefCell<Option<String>>` and `case: RefCell<Option<String>>`, and recording choice names on parent in `choice_defs` for augments. | Interior mutability via `Rc` + `RefCell`; **not `Send` or `Sync`** (single-threaded only). | `Result<_, YangError>` (`#[non_exhaustive]` with file/module/parse details) for hard errors; non-fatal augment problems collected as `Diagnostic`s via `store.take_diagnostics()`. | Unrelated to C `CESNET/libyang` (pure Rust crate on crates.io). |

---

## Local Context Repositories

Before detailing each upstream library, here is what each of the four local repositories in `/home/mava/projects/` does and how it relates to this research:

1. **`/home/mava/projects/libyang-rust`**: A minimal Rust prototype binary (`Cargo.toml` depends on `yang3 = "0.17"` and `walkdir = "2.5.0"`). In `src/main.rs`, it creates a `yang3::context::Context`, recursively adds every subdirectory of a Nokia SR Linux YANG tree (`srl-24.10.1`) via `ctx.set_searchdir(path)`, and loads every `.yang` file under `srl_nokia/models` by stem via `ctx.load_module(stem, None, &[])`. It exercises the `holo-routing/yang3` FFI wrapper over C `libyang` v3.
2. **`/home/mava/projects/libyang-python`**: A Python prototype (`main.py`, alongside Debian packages `libyang3_3.13.5-2_amd64.deb` and `libyang-dev_3.13.5-2_amd64.deb`) using `CESNET/libyang-python`. Notably, `main.py` works around inter-module load ordering by retrying `ctx.parse_module_file(open(yang_file), features="*")` in a fixpoint loop until `failed` stops shrinking, then iterates `ctx` -> `module.children()` -> `child.iter_tree(True)` to print `schema_path()`, `musts()`, `extensions()`, and `keyword()` for nodes where `config_set()` is false.
3. **`/home/mava/projects/yang-parser`**: Full checkout of **`github.com/sdcio/yang-parser`** (Nokia's Apache-2.0 SDC fork of DANOS / AT&T / Brocade's pure-Go YANG compiler, Go 1.25). Contains `parse/` (lexer + recursive-descent AST parser), `compile/` (topological import sort, feature/identity/grouping/augment/deviation expansion, XPath compilation), `schema/` (typed compiled schema tree interfaces `ModelSet`/`Model`/`Tree`/`Container`/`List`/`Leaf`/`Choice`/`Case`), `xpath/` (bytecode VM for `when`/`must`/leafref evaluation), and `data/` (XML/JSON data tree encoding). Analyzed in full as a first-class Go implementation below.
4. **`/home/mava/projects/newschemaserver`**: A Python gRPC schema server implementing `sdcio` `SchemaServer` (`schema_pb2_grpc.SchemaServerServicer`) backed by **`pyang`**. `store.py` maintains an in-memory `SchemaRegistry` keyed by `(name, vendor, version)`. `yang_index.py` wraps a `pyang.context.Context` + `FileRepository`, calls `ctx.add_module(...)` and `ctx.validate()`, and then queries `Statement.i_children` directly for `ToPath`, `GetSchema`, `ExpandPath`, and `GetSchemaElements`. Notably, its `_find_child` splits `prefix:local` and matches `stmt.i_module.i_prefix`, and does **not** skip `choice`/`case` nodes in `i_children` (highlighting a real-world pitfall of raw `pyang` `i_children` traversal).

---

## Project-by-Project Analysis & Key API Shapes

### 1. CESNET/libyang (C, v3.13.5)

**Primary sources**: `/usr/include/libyang/tree_schema.h`, `/usr/include/libyang/context.h`, `/usr/include/libyang/log.h`, `/usr/include/libyang/dict.h`, `/usr/include/libyang/libyang.h` (from `libyang-dev 3.13.5-2`).

**Pipeline (parsed -> compiled)**:
`libyang` maintains a strict two-stage model inside `struct lys_module`:
- `parsed` (`struct lysp_module *`): lossless parsed syntax tree reflecting input YANG/YIN, including submodules (`lysp_submodule`), `grouping`s, `typedef`s, `uses`, `augment`s.
- `compiled` (`struct lysc_module *`): fully resolved, validated schema tree produced only for **implemented** modules (`implemented == 1`). Submodules are folded into the main module; `uses` and `typedef`s are expanded; `if-feature` is evaluated during compilation; `augment`s and `deviation`s are applied. Imported-only modules remain parsed-only (`compiled == NULL`) to supply `typedef`s/`grouping`s without instantiating data (`tree_schema.h:48-75`).
- With `LY_CTX_EXPLICIT_COMPILE`, callers can batch module loads and call `ly_ctx_compile()` once instead of recompiling on every load (`context.h:190-196`).

**Tree representation & memory per node**:
`libyang` uses C struct-prefix inheritance: every compiled node starts with `union { struct lysc_node node; struct { ... }; }` at offset 0 (`tree_schema.h:1421-1737`), allowing safe casts based on `node->nodetype` (`LYS_CONTAINER`, `LYS_LEAF`, `LYS_LIST`, `LYS_CHOICE`, `LYS_CASE`, etc.):

```c
// /usr/include/libyang/tree_schema.h:1421-1437
struct lysc_node {
    uint16_t nodetype;               /* schema node type */
    uint16_t flags;                  /* schema node flags (config, mandatory, status, key, ...) */
    uint8_t hash[LYS_NODE_HASH_COUNT]; /* 4-byte schema hash for LYB */
    struct lys_module *module;       /* owning module (namespace owner) */
    struct lysc_node *parent;        /* NULL for top-level */
    struct lysc_node *next;          /* next sibling (NULL for last) */
    struct lysc_node *prev;          /* previous sibling (first->prev points to last) */
    const char *name;                /* interned in ly_dict */
    const char *dsc;
    const char *ref;
    struct lysc_ext_instance *exts;  /* sized array */
    void *priv;                      /* user data or lysp_node* if LY_CTX_SET_PRIV_PARSED */
};
```

- **Memory per node** (calculated from 64-bit struct layouts in `tree_schema.h`; empirical RSS not measured): base `lysc_node` = **80 B**; `lysc_node_case` = **96 B**; `lysc_node_choice` = **104 B**; `lysc_node_container` and `lysc_node_leaf` = **120 B**; `lysc_node_list` = **136 B**. There are **no per-node hash tables**: children are an intrusive doubly-linked list (`next`/`prev`), optional arrays (`musts`, `when`, `exts`) are NULL or contiguous sized arrays (4-byte count header before element 0, `libyang.h:126-139`), and all repeated strings (`name`, `dsc`, `units`, etc.) are deduplicated via reference-counted context dictionary `lydict_insert` (`dict.h:31-81`).

**Prefix & module-qualified lookup**:
- Module lookup on context: `ly_ctx_get_module(ctx, name, rev)`, `ly_ctx_get_module_ns(ctx, ns, rev)`, `ly_ctx_get_module_implemented(ctx, name)`, `ly_ctx_get_module_implemented_ns(ctx, ns)` (`context.h:484-550`).
- Child lookup is explicitly module-qualified:
```c
// /usr/include/libyang/tree_schema.h:2266-2267
const struct lysc_node *lys_find_child(const struct lysc_node *parent,
        const struct lys_module *module, const char *name, size_t name_len,
        uint16_t nodetype, uint32_t options);
```
- Path / XPath lookup uses **RFC 7951 JSON module-name qualification** (`/module-name:node/child`), avoiding ambiguous local prefixes:
```c
// /usr/include/libyang/tree_schema.h:2108-2109
const struct lysc_node *lys_find_path(const struct ly_ctx *ctx,
        const struct lysc_node *ctx_node, const char *path, ly_bool output);
```

**Choice/case handling**:
`lysc_node_choice` and `lysc_node_case` (including implicit shorthand cases) are retained in the compiled tree, with an unusually clever sibling-list invariant (`tree_schema.h:1577-1579`):
> *"Note that all the children of all the sibling cases are linked each other as siblings with the parent pointer pointing to appropriate case node."*

Traversal is unified via `lys_getnext(last, parent, module, options)` (`tree_schema.h:2218-2252`): by default it **skips `choice` and `case`**, yielding only data-instantiable siblings; callers opt into schema-only nodes with `LYS_GETNEXT_WITHCHOICE`, `LYS_GETNEXT_WITHCASE`, `LYS_GETNEXT_NOCHOICE`, `LYS_GETNEXT_INTONPCONT`, or `LYS_GETNEXT_OUTPUT`. `lysc_path()` similarly offers `LYSC_PATH_LOG` (includes `choice`/`case`) vs `LYSC_PATH_DATA` (skips them) (`tree_schema.h:2114-2132`).

**Immutability & concurrency**:
- Contexts are mutable during setup (loading modules or changing features may trigger full recompilation and invalidate existing data trees); modules **cannot be removed** from a context (`context.h:37-43`).
- Once prepared, `libyang.h:152-164` explicitly documents that **concurrent reads on `const struct ly_ctx *` are thread-safe**, and the string dictionary (`ly_dict`) is internally lock-protected. Data trees are single-writer or multi-reader.

**Error reporting**:
Functions return `LY_ERR` (`LY_SUCCESS`, `LY_EVALID`, `LY_ENOTFOUND`, `LY_ERECOMPILE`, etc.) paired with `LY_VECODE` (`LYVE_SYNTAX_YANG`, `LYVE_REFERENCE`, `LYVE_XPATH`, `LYVE_SEMANTICS`, ...). Detailed `struct ly_err_item` records (`level`, `err`, `vecode`, `msg`, `data_path`, `schema_path`, `line`, `apptag`) are stored **per-context and per-thread**, controlled by `LY_LOSTORE_LAST` (default) vs `LY_LOSTORE` (accumulate list), queried via `ly_err_first(ctx)` / `ly_err_last(ctx)` (`log.h:206-354`).

---

### 2. holo-routing/yang3 (Rust FFI over C libyang3) & CESNET/libyang-python (Python CFFI)

**Primary sources**: `/home/mava/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f/yang3-0.17.0/src/{context,schema,iter,error}.rs`; `https://raw.githubusercontent.com/CESNET/libyang-python/master/libyang/{context,schema}.py`.

- **`yang3` (Rust)**: Wraps `struct ly_ctx` in `Context` (`unsafe impl Send + Sync for Context`, `context.rs:604-605`). Module loading takes `&mut self` (`load_module(&mut self, name, revision, features)`), preventing concurrent mutation while any `SchemaNode<'a>` (which borrows `&'a Context`) is live — Rust's borrow checker enforces libyang's phase discipline statically! `SchemaNode<'a>` is a uniform 24-byte handle `{ context: &'a Context, raw: *mut ffi::lysc_node, kind: SchemaNodeKind }` (`schema.rs:85-107`). Iteration exposes `IterSchemaFlags` (`WITH_CHOICE`, `WITH_CASE`, `NO_CHOICE`, `INTO_NP_CONT`, `OUTPUT`) over `lys_getnext` (`iter.rs:72-88`). Errors pull `ly_err_last(ctx)` into `yang3::Error { errcode, msg, path, apptag }` (`error.rs:15-43`).
- **`libyang-python` (Python)**: Forces `LY_CTX_SET_PRIV_PARSED` in `Context.__init__` (`context.py:231-232`) so every compiled `SNode` can access `self.cdata_parsed` for parsed-only metadata (like `presence` string, `if_features` expressions, `PNode`s). Exposes a typed subclass hierarchy (`SNode` -> `SContainer`, `SList`, `SLeaf`, `SLeafList`, `SChoice`, `SCase`, `SRpc`, `SNotif`, `SAnyxml`, `SAnydata`, `schema.py:1299-1848`). `SContainer.children(with_choice=False)` and `SChoice.children(with_case=False)` map cleanly to `lys_getnext` options (`schema.py:1677-1700, 1849-1895`). `Context.find_path` wraps `lys_find_xpath` (`context.py:400-420`).

---

### 3. mbj4668/pyang (Python)

**Primary sources**: `/home/mava/projects/newschemaserver/.venv/lib/python3.12/site-packages/pyang/{context,statements,util,error}.py`.

**Pipeline (parsed -> compiled)**:
`pyang` does **not** produce a separate compiled schema tree. `Context.add_module()` parses YANG/YIN into a tree of `Statement` objects (`substmts: list[Statement]`). `Context.validate()` runs `statements.validate_module()` through a fixed, plugin-extensible list of 15+ phases (`statements.py:122-176`):
`init` -> `init2` -> `grammar` -> `import` -> `type` -> `type_2` -> `expand_1` (expands `uses` by deep-copying `Statement` subtrees into `i_children`, materializes shorthand `case`s and implicit `input`/`output`) -> `inherit_properties` (`i_config`) -> `expand_2`/`expand_3` (`augment`) -> `unique_name` -> `reference_1..4` (keys, leafrefs, `must`/`when`, deviations) -> `unused` -> `strict`.

**Tree representation & memory per node**:
```python
# pyang/statements.py:2993-3036
class Statement(object):
    __slots__ = (
        'top', 'parent', 'pos', 'raw_keyword', 'keyword',
        'ext_mod', 'arg', 'substmts',
        'is_grammatically_valid', 'i_is_validated', 'i_config',
        'i_module', 'i_orig_module', 'i_main_module', 'i_not_implemented',
        'i_children', 'i_typedefs', 'i_groupings', 'i_uniques',
        'i_uses', 'i_uses_pos', 'i_uses_top',
        'i_extension_modulename', 'i_extension_revision', 'i_extension',
        '__dict__',  # still allocates per-instance dict for plugin/type attrs!
    )
```
- **Memory**: Every node is a Python object with 25 slots plus a dynamic `__dict__`, a `Position` object, `substmts` list, `i_children` list, and `i_typedefs`/`i_groupings` dicts. `Statement.copy()` deep-copies grouping subtrees at every `uses` site (`statements.py:3104-3132`). Exact per-node byte footprint was not empirically benchmarked, but structurally it is the heaviest representation studied.

**Prefix & module-qualified lookup**:
`Statement` carries `i_module` (owning namespace module) and `i_orig_module` (defining module, e.g., of a grouping). Lookups resolve prefixes via `util.prefix_to_module(module, prefix, pos, errors)` (`util.py:91-100`) and match `(modulename, identifier)`:
```python
# pyang/statements.py:2538-2545
def search_child(children, modulename, identifier):
    for child in children:
        if child.arg == identifier:
            if (child.i_module.i_modulename == modulename or
                child.i_module.i_including_modulename is not None and
                child.i_module.i_including_modulename == modulename):
                return child
    return None
```
Note that `i_children` is a Python `list`, so child lookup is **O(N) linear scan**.

**Choice/case handling**:
`v_expand_1_children` (`statements.py:1431-1441`) keeps `choice` and `case` in `i_children` and calls `create_new_case()` for shorthand statements (`leaf`, `container`, etc. directly under `choice`). Callers that need data-tree children must use `util.search_data_node()` (`util.py:148-161`), which recursively descends through `skip = ['choice', 'case', 'input', 'output']`. (As seen in local `newschemaserver/src/newschemaserver/yang_index.py:68-77`, callers who iterate `i_children` directly easily forget to skip `choice`/`case`!)

**Immutability, concurrency, and error reporting**:
- Mutable in place (`Statement.internal_reset()` deletes all `i_*` attributes). Not designed for concurrent mutation; safe for concurrent read-only walks only after `validate()` completes.
- Errors accumulate in `ctx.errors` as `(Position, code, args)` via `error.err_add()`. Error codes carry 4 severity levels (1=critical, 2=major, 3=minor/demotable, 4=warning; `error.py:58-63`). `Position` tracks `ref`, `line`, and `uses_pos` so errors inside expanded groupings print `"<uses-site> (at <grouping-def-site>)"` (`error.py:6-32`).

---

### 4. openconfig/goyang (Go)

**Primary sources**: `https://github.com/openconfig/goyang/blob/master/pkg/yang/entry.go`, `https://raw.githubusercontent.com/openconfig/goyang/master/pkg/yang/modules.go`.

**Pipeline (parsed -> compiled)**:
`Modules.Read` / `Modules.Parse` builds a typed AST (`Node` interface: `*Module`, `*Container`, `*Leaf`, etc.). `Modules.Process()` (`modules.go:303-386`) runs:
1. `ms.process()`: resolve `include`/`import` recursively -> `resolveIdentities()` -> `typeDict.resolveTypedefs()`.
2. `ToEntry(m)` for every module and submodule (expands `uses`, builds `*Entry` trees, caches in `entryCache`).
3. Fixpoint loop calling `ToEntry(m).Augment(false)` across all modules/submodules until no further augments succeed (handling cross-module augment chains).
4. `ToEntry(m).FixChoice()` inserting implicit `CaseEntry` nodes for shorthand statements under `ChoiceEntry`.
5. Second `Augment(true)` pass to collect errors for unresolved augments.
6. `ApplyDeviate(...)` across all modules/submodules.

**Tree representation & memory per node**:
A single uniform `Entry` struct holds fields for every node kind (`entry.go:88-146`):
```go
// openconfig/goyang pkg/yang/entry.go:88-146 (abridged)
type Entry struct {
    Parent      *Entry
    Node        Node                    // retained AST node
    Name        string
    Description string
    Default     []string
    Units       string
    Errors      []error
    Kind        EntryKind               // LeafEntry, DirectoryEntry, CaseEntry, ChoiceEntry, ...
    Config      TriState
    Prefix      *Value
    Mandatory   TriState
    Dir         map[string]*Entry       // non-nil for directory nodes
    Key         string
    Type        *YangType               // non-nil for leaf/leaf-list
    Exts        []*Statement
    ListAttr    *ListAttr               // non-nil for list/leaf-list
    RPC         *RPCEntry
    Identities  []*Identity
    Augments    []*Entry
    Augmented   []*Entry
    Deviations  []*DeviatedEntry
    Deviate     map[deviationType][]*Entry
    Uses        []*UsesStmt
    Extra       map[string][]interface{}
    Annotation  map[string]interface{}
    namespace   *Value
}
```
- **Memory per node**: Struct header alone is ~350–400 B on 64-bit Go, and `newLeaf` / `newDirectory` (`entry.go:324-343`) **unconditionally allocate** `Extra: map[string][]interface{}{}` on every node (plus `Dir: make(map[string]*Entry)` on every directory), while also pinning the entire AST (`Node`) and `Modules.entryCache`. Empirical RSS was not measured.

**Prefix & module-qualified lookup**:
`Entry.Find(name string)` (`entry.go:1345-1418`) resolves a `prefix:` **only on the first segment of an absolute path** (`FindModuleByPrefix(contextNode, prefix)` -> `ToEntry(m)`). For every path segment during traversal, it **strips the prefix** and looks up by local name alone:
```go
// openconfig/goyang pkg/yang/entry.go:1406-1416
default:
    _, part = getPrefix(part)
    switch part {
    case ".":
    case "", "..":
        return nil
    default:
        e = e.Dir[part]
    }
```
Because `Dir` is `map[string]*Entry` keyed solely by local name, two modules augmenting the same parent container with identically named children collide (`duplicate key` error in `Entry.add`, `entry.go:417-425`). Namespace ownership is computed lazily by `Entry.Namespace()` (`entry.go:1436-1459`), walking `Parent` up until an augment-set `e.namespace` or root module namespace is found; `InstantiatingModule()` maps that namespace back to a module name via `Modules.FindModuleByNamespace`.

**Choice/case handling**:
`FixChoice()` (`entry.go:1298-1326`) wraps shorthand children in synthetic `CaseEntry` nodes. `ChoiceEntry` and `CaseEntry` remain in `Entry.Dir`; `Entry.Find` does **not** skip them, pushing choice/case flattening onto downstream consumers (such as `ygot`).

**Immutability, concurrency, and error reporting**:
- `Modules` has mutexes `nsMu` (for `byNS`) and `entryCacheMu` (for `entryCache`), `modules.go:31-36`. However, `Entry` exposes mutable exported fields (`Dir`, `Annotation`, `Errors`) and `Find` can lazily mutate `e.RPC.Input`/`Output` (`entry.go:1388-1404`) or call `e.addError(...)` (`entry.go:1362`). Thus `Entry.Find` is **not** strictly race-free on error/RPC paths!
- Errors are attached to `Entry.Errors []error` during `ToEntry`/`Augment` and gathered/deduplicated/sorted by `Entry.GetErrors()` (`entry.go:400-414`), returning `[]error` from `Modules.Process()`.

---

### 5. openconfig/ygot (Go)

**Primary sources**: `https://github.com/openconfig/ygot/blob/master/docs/design.md`, `ygen/codegen.go`, `ygen/ir.go`, `yangschema/yangschema.go`, `ygot/types.go`, `ytypes/validate.go`, `util/yang.go`.

**Pipeline (parsed -> compiled -> Go code)**:
`ygot` builds on `goyang`'s `*yang.Entry` tree rather than implementing its own YANG parser:
1. `ygen` runs `goyang` (`Modules.Process()` -> `*yang.Entry`), builds a leaf-only `yangschema.Tree` (wrapping `openconfig/gnmi/ctree.Tree`, `yangschema/yangschema.go:28-64`) for leafref resolution, and walks entries (`findMappableEntities`, `ygen/codegen.go`) to emit a language-agnostic Intermediate Representation (`ygen.IR`: `Directories map[string]*ParsedDirectory`, `Enums map[string]*EnumeratedYANGType`, `ygen/ir.go:289-435`).
2. Language mappers generate typed Go structs implementing `ygot.GoStruct` / `ygot.ValidatedGoStruct` with `path:"..."` struct tags (`ygot/types.go`).
3. Crucially, `IR.SchemaTree(inclDescriptions bool)` (`ygen/ir.go:365-374`) serializes a stripped root `*yang.Entry` tree to JSON (gzipped into generated Go code), which at runtime is unpacked into `ytypes.Schema { Root ygot.GoStruct, SchemaTree map[string]*yang.Entry, Unmarshal UnmarshalFunc }` (`ytypes/types.go`).

**Choice/case handling & lookup**:
- `ygen` flattens `choice` and `case` out of generated Go structs (`ygen/codegen.go`: *"Don't map for a choice or case node itself, and rather skip over it"*), and `util.FindFirstNonChoiceOrCase(e *yang.Entry)` (`util/yang.go`) recursively skips `ChoiceEntry`/`CaseEntry` both at codegen time and at runtime during `ytypes` validation/unmarshaling.
- `yangschema.Tree.ResolveLeafrefTarget` explicitly strips prefixes (`removeXPATHNamespaces`, `yangschema/yangschema.go:151-169`), and `ytypes` frequently uses `util.StripModulePrefixes`. Namespace ownership for RFC 7951 JSON is captured in `ParsedDirectory.BelongingModule` (vs `DefiningModule` and `RootElementModule`, `ygen/ir.go:411-435`) and emitted as `ΛBelongingModule() string` on every generated struct.

**Immutability, concurrency, memory, and error reporting**:
- Generated `GoStruct`s have zero per-instance schema-node overhead (schema lives once in `SchemaTree`, with descriptions optionally stripped to cut binary/memory size). `SchemaTree` is read-only after init; `GoStruct` instances are plain mutable structs.
- Errors use `util.Errors` (`[]error`) so `ytypes.Validate` and `ygen` report multiple validation failures per pass (`ytypes/validate.go`).

---

### 6. sdcio/yang-parser (Go, local `/home/mava/projects/yang-parser`)

**Primary sources**: `/home/mava/projects/yang-parser/compile/compile.go`, `/home/mava/projects/yang-parser/schema/{tree,errors,walk,filtered_tree}.go`.

**Pipeline (parsed -> compiled)**:
`parse` produces `*parse.Tree` / `*parse.Module`. `compileInternal()` (`compile/compile.go:2659-2708`) executes:
1. `Compiler.ExpandModules()`: attach submodules -> verify/process includes -> topological sort (`tsort`) of imports -> check features & identities -> cycle-check groupings -> expand `uses` & `augment` in topo order -> apply `deviation`s (`compile.go:608-692`).
2. `Compiler.BuildModules()`: convert each expanded parse module into a compiled `schema.Model`, compiling `when`/`must` XPath expressions into bytecode VMs (`*xpath.Machine`).
3. `schema.NewModelSet(modules, submodules)`: merge all compiled modules' top-level children into a single root `schema.ModelSet` (`schema/tree.go:313-339`).
4. Optional post-compile `FindOrWalk` pass validating XPath paths to produce `[]xutils.Warning` (`compile.go:2690-2705`).

**Tree representation & memory per node**:
Sealed Go interfaces per node kind (`Node`, `Tree`, `Model`, `ModelSet`, `Container`, `List`, `ListEntry`, `Leaf`, `LeafValue`, `LeafList`, `Choice`, `Case`, `Rpc`, `Notification`, plus Vyatta/DANOS `OpdCommand`/`OpdArgument`/`OpdOption`), backed by unexported structs embedding `*node` (`schema/tree.go:341-2025`):
```go
// /home/mava/projects/yang-parser/schema/tree.go:341-375 (abridged)
type Node interface {
    Child(string) Node
    Descendant([]string) Node
    Validate(ValidateCtx, []string, []string) error
    Children() []Node
    Choices() []Node
    Name() string
    Namespace() string
    Module() string
    Whens() []WhenContext
    Musts() []MustContext
    Type() Type
    Config() bool
    Mandatory() bool
    // ...
}
```
- **Memory per node**: Every constructor (`NewContainer`, `NewLeaf`, `NewLeafList`, etc.) calls `makenode()` (`tree.go:475-480`), which **eagerly allocates two maps** (`children: make(map[string]Node)` and `defChildren: make(map[string]Node)`) **even on `Leaf` and `LeafList` nodes** that have no children. On the plus side, `parse.Tree`s can be discarded after `CompileDir` (unless `CompileDirKeepMods` is used).

**Prefix & module-qualified lookup**:
`Node.Child(name string)` and `Descendant([]string)` look up `n.children[name]` by **local name only** (`tree.go:257, 964, 1155`). `ModelSet` merges all modules into one `children map[string]Node`, rejecting same-named top-level nodes across different modules with `"redefinition of name " + name` (`tree.go:529-534`). Note also an unusual quirk: `list.Child(anyKey)` returns a synthetic `ListEntry` (`tree.go:1117-1119`), and `leaf.Child(val)` returns a synthetic `&leafValue{...}` (`tree.go:1290-1292`), designed for CLI/path-token validation.

**Choice/case handling**:
`node.addChildren` (`tree.go:565-637`) uses a **dual representation**:
```go
// /home/mava/projects/yang-parser/schema/tree.go:631-637
func (n *node) addChildren(children []Node) error {
    return n.addChildrenWithActionChain(children,
        addChoiceToChoices,                    // keeps Choice in n.choices []Node
        includeChildrenOf(choiceNode, caseNode), // flattens case data children into n.children
        addToChildrenExcluding(choiceNode),    // adds normal children to n.children
    )
}
```
Thus `Child(name)` and `Children()` expose the flattened data view directly, while `Choices()` retains the `Choice` -> `Case` hierarchy for mutual-exclusion / default-case / mandatory-choice checks!

**Immutability, concurrency, and error reporting**:
- Compiled structs are unexported and effectively immutable post-compile (save exported `Desc`/`Ref` fields on embedded `node`). Concurrent read safety of `xpath.Machine` execution was not fully verified.
- Compilation uses **`panic`/`recover` fail-fast** error reporting (`c.error(node, err)` panics with `node.ErrorContext()` + error, caught by `defer c.recover(&err)`, `compile.go:273-286`), returning only the **first** error per compile (though XPath path checks accumulate `[]xutils.Warning`). Runtime data validation returns structured NETCONF/RFC 6241 errors via `github.com/danos/mgmterror` (`schema/errors.go`).

---

### 7. freeconf/yang (Go)

**Primary sources**: `https://raw.githubusercontent.com/freeconf/yang/master/meta/{meta,core,core_gen,find,compile}.go`.

**Pipeline (parsed -> compiled)**:
`parser` (hand-written lexer + `goyacc` LALR(1) grammar) constructs `meta.*` structs directly. `meta.Compile(root *Module)` (`meta/compile.go:13-24`) calls `resolve(root)` (loads submodules/imports, expands `uses`, applies `augment`s and `deviation`s) and then walks the same structs in place to inherit `config`, compile types/typedefs/leafrefs/identities/enums/bits, resolve list keys (`keyMeta []Leafable`), and bind extension definitions.

**Tree representation & memory per node**:
Distinct concrete structs (`*Module`, `*Container`, `*List`, `*Leaf`, `*LeafList`, `*Choice`, `*ChoiceCase`, `*Rpc`, `*Notification`, `*Any`, `meta/core.go`) composed with fine-grained capability interfaces (`Meta`, `Identifiable`, `Describable`, `Definition`, `HasDataDefinitions`, `HasConfig`, `HasMandatory`, `HasType`, `Leafable`, `HasMinMax`, etc., `meta/meta.go`):
```go
// freeconf/yang meta/meta.go:57-94
type Definition interface {
    Meta
    Identifiable
    setParent(p Meta)
    getOriginalParent() Definition
}
type HasDefinitions interface {
    Definition
    Definition(ident string) Definition
}
type HasDataDefinitions interface {
    HasDefinitions
    DataDefinitions() []Definition
    // ...
}
```
- **Memory per node**: `*Leaf` has no child slice or map (`core.go:325-345`); container-like types store both `dataDefs []Definition` (preserving declaration order) and lazily allocated `dataDefsIndex map[string]Definition` (`core_gen.go:79-87`). However, because parsed and compiled trees are the same objects, `typedefs`, `groupings`, `augments`, and `deviations` remain attached on compiled structs.

**Prefix & module-qualified lookup**:
`meta.Find(p Meta, path string)` (`meta/find.go:5-40`) supports `/`, `../`, and `prefix:ident` — **but only resolves `prefix:` when `p` is a `*Module`** (`ModuleByPrefix(prefix)`), dropping the prefix on non-module nodes and falling back to `hd.Definition(ident)` (local-name map lookup):
```go
// freeconf/yang meta/find.go:20-35
if colon := strings.IndexRune(path, ':'); colon > 0 {
    ident := path[colon+1:]
    if _, isModule := p.(*Module); isModule {
        prefix := path[:colon]
        mod, err := RootModule(p).ModuleByPrefix(prefix)
        if err != nil {
            return nil
        }
        p = mod
    }
    return Find(p, ident)
}
```

**Choice/case handling**:
Like `sdcio/yang-parser`, `freeconf/yang` uses a **dual index** (`core_gen.go:60-76, 699-715`): `*Choice` is appended to `dataDefs []Definition` (preserving the schema hierarchy), while `addDataDefinitionWithoutOwning` also indexes every case's data children into the parent's `dataDefsIndex[ident]` map (and indexes the `*Choice` itself too!). Thus `Definition(ident)` finds both flattened data children and the choice node by name.

**Immutability, concurrency, and error reporting**:
- After `meta.Compile` finishes, struct fields are unexported and accessed via read-only getters (no internal locks; post-compile concurrency safety for pure reads appears sound by inspection, though not explicitly documented by the project).
- `meta.Compile` is **fail-fast**: returns the first `error` encountered, formatted with `SchemaPath(node)` (no line/column source positions in compile errors, `compile.go:88-358`).

---

### 8. trislu/yrepo (Pure Rust, v0.7.3)

**Primary sources**: `https://docs.rs/yrepo/latest/src/yrepo/{library,schema,diag}.rs.html`, `https://crates.io/crates/yrepo`.

**Pipeline (parsed -> compiled)**:
Explicit two-tier architecture designed for LSPs and validators:
- `Repository` holds mutable workspace documents (`upsert(url, text)` / `remove(url)`), exposing a tree-sitter-free syntax statement tree (`Repository::statement(url)`).
- `Repository::compile()` produces an `Outcome { library: Option<Arc<Library>>, diagnostics: Vec<Diagnostic> }` (`library.rs:19-22`). `Library` is a completely immutable compiled snapshot with folded submodules, expanded groupings, materialized shorthand cases, implicit RPC `input`/`output`, applied cross-module augments/deviations, and resolved type facets.

**Tree representation & memory per node**:
Each `ModuleRecord` owns a flat arena `Vec<SchemaNode>` indexed by `pub type NodeId = usize` (`schema.rs:11, 74-109`):
```rust
// yrepo src/schema.rs:73-91 (abridged)
#[derive(Clone)]
pub struct SchemaNode {
    pub(crate) kind: NodeKind,
    pub(crate) name: String,
    pub(crate) parent: Option<NodeId>,
    pub(crate) children: Vec<NodeId>,
    pub(crate) defining: Location,
    pub(crate) used_from: Option<Location>,
    pub(crate) origin_module: Arc<str>,   // grouping's defining module
    pub(crate) instance_module: Arc<str>, // namespace owner in instance data (RFC 7950 §7.13)
    // ... config, mandatory, presence, default, keys, type_name, facets, removed ...
}
```
- **Memory**: Contiguous `Vec<SchemaNode>` eliminates per-node pointer indirection and per-node hash maps, and shares module names via `Arc<str>`. Uniform `SchemaNode` slots carry all optional fields (~20 fields; exact `size_of::<SchemaNode>()` not empirically measured).

**Prefix & module-qualified lookup**:
`yrepo` cleanly separates **origin module** (where a grouping was defined) from **instance module** (whose XML/JSON namespace owns the node in instance data per RFC 7950 §7.13, `schema.rs:83-90`), and separates **schema-nodeid lookup** from **instance-data lookup**:
- `Library::prefix_to_module(module, prefix)` resolves prefixes in `module`'s import scope (`library.rs:182-185`).
- `Library::resolve_abs_schema_node_id(module, path)` resolves schema paths (walking `node.children()`, including `choice`/`case`, `library.rs:194-238`).
- `ModuleRecord::data_child(id, name)` matches local name only, while `Library::data_child(module, id, ns, name)` matches **both local name and `instance_module`'s namespace** so callers can distinguish *"wrong namespace"* from *"unknown node"* (`library.rs:251-274`)!

**Choice/case handling**:
`Choice`, `Case`, `Input`, and `Output` remain real nodes in the arena (`NodeKind::is_wrapper()`, `schema.rs:60-69`). `ModuleRecord::data_children(id) -> Vec<NodeId>` and `Library::data_child(...)` transparently collapse `choice`/`case` wrappers while excluding `rpc`/`action`/`notification`/`input`/`output`.

**Immutability, concurrency, and error reporting**:
- `Library` is immutable and wrapped in `Arc<Library>` ("Cheap to clone/snapshot (`Arc`). All lookups are read-only", `library.rs:3`). Naturally `Send + Sync` with zero locking on reads.
- User-content errors are **never** fatal `Err`: every syntax/resolution/schema issue is emitted as a `Diagnostic { url, range: Option<Range<usize>>, severity, code: DiagnosticCode, message }` (`diag.rs:102-112`) with 19 machine-readable `DiagnosticCode` variants.

---

### 9. zebra-rs/libyang (Pure Rust, crates.io `libyang` v2.5.0)

**Primary sources**: `https://docs.rs/crate/libyang/2.5.0/source/README.md`, `https://docs.rs/crate/libyang/2.4.0/source/tests/{choice_flatten,augment,leafref_path}.rs`, `https://raw.githubusercontent.com/zebra-rs/libyang/main/src/store/entry.rs`.

**Pipeline & API shape**:
Four-stage pure-Rust pipeline (`parol`-generated RFC 7950 parser -> `yang()` AST `Node` -> `YangStore::read_with_resolve()` + `identity_resolve()` -> `to_entry(&store, module) -> Rc<Entry>`):
```rust
// zebra-rs/libyang README.md
let mut store = YangStore::new();
store.add_path("yang");
store.read_with_resolve("ietf-bgp").expect("parse and resolve");
store.identity_resolve();
let module = store.find_module("ietf-bgp").expect("module found");
let entry = to_entry(&store, module);
for diagnostic in store.take_diagnostics() {
    eprintln!("warning: {diagnostic}");
}
```
- **Tree representation & choice/case**: Uniform `Entry` wrapped in `Rc<Entry>` with `RefCell`-wrapped `dir`, `parent`, `choice`, `case`, and `choice_defs` (`entry.rs:30-59`). Flattens `choice`/`case` children directly into the parent's `dir` while tagging each flattened child with `choice` and `case` names (`tests/choice_flatten.rs:42-50`) and storing `choice_defs` on the parent so later augments can still target an empty choice!
- **Concurrency & errors**: Uses `Rc` + `RefCell`, so `Entry` trees are strictly single-threaded (`!Send`, `!Sync`). Fatal parse/IO issues return `#[non_exhaustive] YangError`; malformed augments do not abort the build and are drained via `store.take_diagnostics()`.

---

## Lessons for a Pure-Go YANG Compiler

Synthesizing the strongest patterns (and avoiding the documented pitfalls) across all nine projects:

1. **Strictly separate the parsed AST from the compiled schema tree** (`libyang`, `yrepo`, `sdcio/yang-parser`).
   - Keep the raw statement AST discardable after compilation (or optionally retainable behind a build option like `LY_CTX_SET_PRIV_PARSED` / `CompileDirKeepMods`). Do **not** mutate the AST in place (`pyang`, `freeconf/yang`) and do **not** pin the entire AST inside every compiled node by default (`goyang`).
2. **Make the compiled schema tree immutable after `Compile()`** (`yrepo`'s `Arc<Library>`, `libyang`'s read-only `const ly_ctx`).
   - Expose unexported struct fields behind read-only methods (or a frozen snapshot type `*Schema`) with **zero lazy mutation** on lookup/read paths (avoiding `goyang`'s `Entry.Find` mutating `RPC.Input`/`Errors`). In Go, an immutable compiled tree is trivially safe for unlimited concurrent goroutine readers with zero locks.
3. **Avoid per-node `map` allocations on leaves, and watch node memory footprint** (`libyang` vs `goyang`/`sdcio/yang-parser`).
   - Eagerly allocating `map[string]...` on every leaf (as in `goyang`'s `Extra` map and `sdcio/yang-parser`'s `makenode()` allocating both `children` and `defChildren`) wastes hundreds of bytes and GC pointers per leaf across large vendor models (like SR Linux or OpenConfig with tens of thousands of nodes).
   - Either use **distinct concrete node types** behind a sealed `Node` interface (`Leaf` carries no child map/slice; `Container`/`List` carry child storage), or use **compact arena-indexed structs** (`[]Node` + `NodeID uint32`) with interned strings (`unique.Handle[string]` in Go 1.23+ or a compiler-scoped string interner, inspired by `libyang`'s `ly_dict`).
   - For containers with few children, a sorted slice (or small-slice + optional index map above a threshold, or intrusive sibling/arena indices) dramatically cuts GC overhead compared to allocating a Go `hmap` per container.
4. **Key children by `(module/namespace, localName)` — never local name alone** (`libyang`, `pyang`, `yrepo` vs `goyang`, `sdcio/yang-parser`, `freeconf/yang`).
   - Per RFC 7950 §7.17 and §7.13, two modules may legally augment the same container with children sharing the same local name in different namespaces, and grouping-instantiated nodes take the **using** module's namespace (`instance_module`), not the grouping's defining module (`origin_module`).
   - Provide **both** module/namespace-qualified lookup (`Child(moduleOrNS, localName)`) — enabling callers to distinguish *"unknown node"* from *"wrong namespace"* as `yrepo` does — and a convenience unqualified lookup that detects ambiguity rather than silently overwriting or returning the wrong node.
   - For string path lookup APIs, prefer **RFC 7951 module-name qualification** (`/module-name:node/child`, as in `libyang`'s `lys_find_path`) over local module prefixes, which are only meaningful relative to a single module's import table.
5. **Preserve `choice` and `case` in the compiled schema, and provide first-class data-view traversal** (`libyang`, `yrepo`, `sdcio/yang-parser`).
   - Pure flattening (`zebra-rs/libyang`) loses nested `choice` structure, `when`/`mandatory`/`default` on `choice`/`case`, and makes post-flattening augments tricky (requiring workarounds like `choice_defs`).
   - Pure preservation without a data-view API (`goyang`, raw `pyang` `i_children`) forces every caller to reimplement `FindFirstNonChoiceOrCase` — and causes bugs when callers forget (as seen in `newschemaserver`).
   - The sweet spot is keeping `Choice` and `Case` (with implicit shorthand cases materialized) as real schema nodes **and** exposing both `SchemaChildren()` (includes `choice`/`case`) and `DataChildren()` / `FindDataChild(ns, name)` (transparently skips `choice`/`case`, like `lys_getnext` / `yrepo::data_children`).
6. **Accumulate structured diagnostics with source spans and `uses`-expansion provenance** (`pyang`, `yrepo`, `libyang` vs fail-fast `sdcio/yang-parser` / `freeconf/yang`).
   - Return structured `[]Diagnostic` (severity, machine-readable code, message, file/line/col span, schema path, and `uses` call-site chain like `pyang`'s `Position.uses_pos`) rather than panicking on the first error or printing to stderr. Allow callers to distinguish hard errors from warnings / lenient vendor deviations.
7. **Support batch module loading with explicit compile and clear implemented-vs-imported semantics** (`libyang`'s `LY_CTX_EXPLICIT_COMPILE` & implemented-vs-imported split, `yrepo`'s `Repository` -> `compile()`).
   - Never force callers into retry loops to satisfy load order (as local `libyang-python/main.py` had to do!). Accept all module sources + search paths into a builder/compiler, resolve the full import/include graph, distinguish implemented modules from import-only dependency modules, and compile in one pass into an immutable `*Schema`.

---

## Unverified Items / Caveats

- **Empirical memory per node (heap RSS)**: Struct sizes for `libyang` (`lysc_node*`) and `goyang` (`Entry`) are calculated directly from verified 64-bit struct definitions in primary headers/source, not empirically benchmarked on a live YANG corpus (e.g., `srl-24.10.1`). Exact `size_of::<SchemaNode>()` in `yrepo` and CPython RSS per `Statement` in `pyang` were not measured.
- **`zebra-rs/libyang` exact generic type annotations in `src/store/entry.rs`**: The raw fetch rendered HTML-stripped generic parameters on lines 36–58 of `entry.rs` (e.g., `RefCell<Vec<Rc >>`); `Rc<Entry>` and `Option<String>` on `dir`/`choice`/`case` were verified directly from `tests/choice_flatten.rs`, while exact type parameters on `parent`, `type_node`, `list_attr`, `choice_cases`, and `choice_defs` were not independently re-fetched as raw text.
- **Post-compile concurrent read safety of `sdcio/yang-parser`'s `xpath.Machine` and `freeconf/yang`**: Verified that compiled schema struct fields are unexported and read-only through public getters, but did not audit every `xpath.Machine` runtime execution path or `freeconf/yang` node browser helper for hidden mutable caches.
- **Other Rust crates noted in search**: `sjtakada/yang-rs` (RFC 7950 parser to `YangStmt` AST) and `tree-sitter-yang` (syntax-only grammar) were found in web searches but do not expose a compiled navigable schema tree, so they were omitted from the compiled-tree comparison.

---

## Sources

### Local Primary Sources
- `/usr/include/libyang/tree_schema.h` (libyang 3.13.5 compiled & parsed schema structs, `lys_getnext`, `lys_find_child`, `lys_find_path`)
- `/usr/include/libyang/context.h` (libyang 3.13.5 context lifecycle, options, module lookup)
- `/usr/include/libyang/log.h` (libyang 3.13.5 `LY_ERR`, `LY_VECODE`, `ly_err_item`, logging options)
- `/usr/include/libyang/dict.h` (libyang 3.13.5 string dictionary `lydict_insert`)
- `/usr/include/libyang/libyang.h` (libyang 3.13.5 sized arrays, intrusive lists, threading limitations)
- `/home/mava/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f/yang3-0.17.0/src/{context.rs,schema.rs,iter.rs,error.rs}` (`holo-routing/yang3` v0.17.0)
- `/home/mava/projects/newschemaserver/.venv/lib/python3.12/site-packages/pyang/{context.py,statements.py,util.py,error.py}` (`pyang` primary source)
- `/home/mava/projects/yang-parser/{go.mod,README.md,compile/compile.go,schema/tree.go,schema/errors.go,schema/walk.go,schema/filtered_tree.go}` (`github.com/sdcio/yang-parser`)
- `/home/mava/projects/libyang-rust/{Cargo.toml,src/main.rs}` (local Rust libyang3 loader prototype)
- `/home/mava/projects/libyang-python/main.py` (local Python libyang loader/walker prototype)
- `/home/mava/projects/newschemaserver/src/newschemaserver/{store.py,yang_index.py,service.py}` (local pyang-backed gRPC schema server)

### Online Primary Sources
- **openconfig/goyang**:
  - https://github.com/openconfig/goyang/blob/master/pkg/yang/entry.go
  - https://raw.githubusercontent.com/openconfig/goyang/master/pkg/yang/modules.go
  - https://pkg.go.dev/github.com/openconfig/goyang/pkg/yang
- **openconfig/ygot**:
  - https://github.com/openconfig/ygot/blob/master/docs/design.md
  - https://github.com/openconfig/ygot/blob/master/ygot/types.go
  - https://github.com/openconfig/ygot/blob/master/ygen/codegen.go
  - https://raw.githubusercontent.com/openconfig/ygot/master/ygen/ir.go
  - https://raw.githubusercontent.com/openconfig/ygot/master/yangschema/yangschema.go
  - https://github.com/openconfig/ygot/blob/master/ytypes/validate.go
  - https://github.com/openconfig/ygot/blob/master/util/yang.go
- **freeconf/yang**:
  - https://raw.githubusercontent.com/freeconf/yang/master/meta/meta.go
  - https://raw.githubusercontent.com/freeconf/yang/master/meta/core.go
  - https://raw.githubusercontent.com/freeconf/yang/master/meta/core_gen.go
  - https://raw.githubusercontent.com/freeconf/yang/master/meta/find.go
  - https://raw.githubusercontent.com/freeconf/yang/master/meta/compile.go
- **CESNET/libyang-python**:
  - https://raw.githubusercontent.com/CESNET/libyang-python/master/libyang/context.py
  - https://raw.githubusercontent.com/CESNET/libyang-python/master/libyang/schema.py
- **trislu/yrepo** (pure Rust):
  - https://crates.io/crates/yrepo
  - https://docs.rs/yrepo/latest/src/yrepo/library.rs.html
  - https://docs.rs/yrepo/latest/src/yrepo/schema.rs.html
  - https://docs.rs/yrepo/latest/src/yrepo/diag.rs.html
- **zebra-rs/libyang** (pure Rust `libyang` crate v2.5.0):
  - https://github.com/zebra-rs/libyang
  - https://docs.rs/crate/libyang/2.5.0/source/README.md
  - https://raw.githubusercontent.com/zebra-rs/libyang/main/src/store/entry.rs
  - https://docs.rs/crate/libyang/2.4.0/source/tests/choice_flatten.rs
  - https://docs.rs/crate/libyang/2.4.0/source/tests/augment.rs
