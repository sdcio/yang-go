# goyang Fork Behaviors (`sdcio/goyang v1.6.2-2`) vs Upstream (`openconfig/goyang`) and `schema-server` Dependencies

## Summary

`github.com/sdcio/schema-server` (`go.mod:5,17`) requires `github.com/openconfig/goyang v1.6.0` and replaces it with `github.com/sdcio/goyang v1.6.2-2` (commit `ba81f1d0a1b5cb124fcb984a14787ebc3ff319f2`, branched off upstream `v1.6.2` / `4bf67cb`). The fork adds seven compiler/AST behaviors that upstream `openconfig/goyang` (`v1.6.0` and current `master` at `2bd774f`) either lacks or only partially adopted later:

1. **`uses`/`refine` application** (defaults for `leaf`/`leaf-list`/`choice`, `description`, `mandatory`, `presence`, `min-elements`/`max-elements`, `must`/`if-feature`/`reference`, extensions) — completely ignored upstream, though the fork contains a `refine.Reference` vs `refine.Config` bug and shares `*ListAttr` across `uses`.
2. **`augment` inside `uses` (`uses-augment`) and multiple augments per `uses`** (YANG 1.1 cardinality `0..n`) — completely ignored upstream (and `0..1` parse limit).
3. **YANG 1.1 nested `choice` inside `choice`** — parse error upstream.
4. **Eager shorthand `choice`/`case` wrapping during `ToEntry`** (covering all 7 YANG 1.1 shorthand node kinds) so `uses`/`refine` and `uses`/`augment` can address implicit `case` nodes before `Modules.Process()` calls `FixChoice()`.
5. **`Modules.Process()` error-return behavior** — `v1.6.2-2` reverted an intermediate `v1.6.0-2` post-augment `GetErrors()` check (leaving an unreachable `if len(errs) > 0` guard) so `schema-server` does not abort on `Entry.merge()` duplicate-node errors during augment application.
6. **`must` substatements on RPC `input`/`output`** (RFC 7950 §7.14.2–7.14.3) — parse error upstream.
7. **`must` statement deviations (`add`/`replace`/`delete`) and deep-copying `Entry.Extra` in `Entry.dup()`** — missing in upstream `v1.6.0`, later merged into upstream `master` via PR #278 (`3440678`).

In addition, `schema-server` carries substantial application-level workarounds in `pkg/schema/{references,object,expand,container,leaf}.go` and `pkg/store/persiststore/persiststore.go` to compensate for goyang's choice/case-bearing `Entry` tree, lack of leafref resolution, lack of a unified multi-module root, lack of `Presence` / `invert-match` fields, and prefix-insensitive `Entry.Dir`.

---

## Behavior Matrix: Upstream vs `sdcio/goyang v1.6.2-2` vs `schema-server`

| Behavior | Upstream `openconfig/goyang` (`v1.6.0` / `master@2bd774f`) | `sdcio/goyang v1.6.2-2` (`ba81f1d`) | `schema-server` Dependency & Notes |
| --- | --- | --- | --- |
| **`uses` / `refine`: `default`** (`leaf`, `leaf-list`, `choice`) | `Refine.Default` is a single `*Value` (`pkg/yang/yang.go:649`); `ToEntry(*Uses)` ignores `s.Refine` entirely (`pkg/yang/entry.go:654-665` in `v1.6.0`). | `Refine.Defaults` is `[]*Value` (`pkg/yang/yang.go:651`, commit `7cc3181`). In `ToEntry(*Uses)` (`pkg/yang/entry.go:706-724`), replaces `refineTarget.Default` on `*Leaf`, `*LeafList`, `*Choice`; allows multiple values only when `refineTarget.ListAttr != nil` (`*LeafList`), rejects `>1` on `*Leaf`/`*Choice`, errors on other node types. | **Direct.** `leaf.go:49` reads `e.SingleDefaultValue()`, `leaf_list.go:36` reads `e.DefaultValues()`, `container.go:78-87` populates `ChildsWithDefaults` (commit `1d16084` first introduced the `sdcio/goyang` replace directive). |
| **`uses` / `refine`: `mandatory`** | Ignored in `ToEntry(*Uses)`. | `pkg/yang/entry.go:743-753` (commits `bfab33c`, `627bd94`): validates target is `*Leaf`, `*AnyData`, `*AnyXML`, or `*Choice` and sets `refineTarget.Mandatory` via `tristateValue`. | **Direct.** `container.go:103` (`getMandatoryChildren`) and `leaf.go:38` (`IsMandatory`) read `e.Mandatory`. |
| **`uses` / `refine`: `presence`** | Ignored in `ToEntry(*Uses)`. (Regular container `presence` goes into `Entry.Extra["presence"]`, `pkg/yang/entry.go:1235`.) | `pkg/yang/entry.go:756-762` (commit `7cc3181`): validates target is `*Container` and overwrites `refineTarget.Extra["presence"] = []interface{}{&Value{Name: refine.Presence.Name}}`. | **Direct.** `container.go:124-134` (`isPresence`) reads `e.Extra["presence"]` and type-asserts `*yang.Value`. |
| **`uses` / `refine`: `min-elements` / `max-elements`** | Ignored in `ToEntry(*Uses)`. | `pkg/yang/entry.go:766-783` (commits `bfab33c`, `627bd94`): requires `refineTarget.ListAttr != nil` (list or leaf-list), sets `ListAttr.MinElements` / `ListAttr.MaxElements` via `semCheckMinElements`/`semCheckMaxElements`. **Fork bug:** `Entry.dup()` does not deep-copy `ListAttr`, so mutating `ListAttr` affects all `uses` of the same grouping (same root cause as upstream issue #284). | **Direct.** `container.go:45-48` and `leaf_list.go:41-44` read `e.ListAttr.MinElements` and `e.ListAttr.MaxElements`. |
| **`uses` / `refine`: `description`, `config`, `reference`, `must`, `if-feature`, extensions** | Ignored in `ToEntry(*Uses)`. | `pkg/yang/entry.go:727-738, 790-797`: replaces `Description`; appends `if-feature`/`must`/`reference` via `addExtraKeywordsToLeafEntry`; replaces `Exts` if non-empty. **Fork bug (`entry.go:733-738`):** checks `if refine.Reference != nil` and calls `tristateValue(refine.Reference)` to set `refineTarget.Config` instead of using `refine.Config` — silently ignores `refine { config ...; }` and breaks on any `refine { reference "..."; }`! | **Direct** for `Description` (`container.go:43`, `leaf.go:47`, `leaf_list.go:39`), `must` (`leaf.go:164-184`), `if-feature` (`leaf.go:186-198`), and `Config` (`container.go:114-122`). New compiler must fix the `refine.Config` vs `refine.Reference` bug. |
| **`augment` on `uses` (`uses-augment`)** | `Uses.Augment` is `*Augment` (`pkg/yang/yang.go:627`), ignored in `ToEntry(*Uses)` (upstream issue #75). | `Uses.Augment` is `[]*Augment` (`pkg/yang/yang.go:629`). `ToEntry(*Uses)` (`pkg/yang/entry.go:684-690`, commit `b73878a`) converts each augment with `ToEntry(x)` and merges into `e.Find(a.Name).merge(nil, a.Namespace(), a)` before applying `s.Refine`. **Fork bug:** panics if `e.Find(a.Name)` returns `nil`. | **Direct.** Required for RFC 8349 (`ietf-ipv4/ipv6-unicast-routing`) and vendor models using `augment` under `uses`; without it, augmented nodes vanish from the schema tree. |
| **Multiple `augment`s per `uses`** | Single `*Augment` field causes parse error on >1 `augment` under `uses` (upstream issues #51, #75). | `Uses.Augment` is `[]*Augment` (commit `dca1bc4`). `pkg/yang/entry.go:677-682, 1269-1294` enforces `len(s.Augment) <= 1` when `determineYangVersion(g) == YANGVersion10`, allowing multiple in YANG 1.1. **Fork quirk:** checks YANG version of the grouping's module `g` rather than the `uses` site `s`. | **Direct.** Needed whenever a YANG 1.1 `uses` has multiple `augment` substatements. |
| **YANG 1.1 `choice` nesting (`choice` inside `choice`)** | `Choice` struct (`pkg/yang/yang.go:481-503`) has no `Choice []*Choice` field; nested shorthand `choice` fails to parse. (`Case.Choice` exists.) | Adds `Choice []*Choice` (`yang:"choice"`) to `Choice` (`pkg/yang/yang.go:491`, commit `ba4b1d6`) and wraps nested choices into implicit `*Case` nodes in `ToEntry` (`pkg/yang/entry.go:924-933`). | **Direct** for parsing YANG 1.1 vendor models with nested `choice` statements. (Note: `schema-server`'s `findChoiceCase` and `processChoice` still only descend one choice/case level.) |
| **Choice/case shorthand fixups** | `ToEntry` inserts shorthand choice children directly under `ChoiceEntry`. `Modules.Process()` calls `Entry.FixChoice()` (`pkg/yang/entry.go:1539-1566`) only *after* top-level augments (`pkg/yang/modules.go:376-381`). Shorthand case nodes do not exist during `ToEntry` or `Augment`. | Adds `convertToCase[T Node]` (`pkg/yang/entry.go:547-558`) in `ToEntry` (`case "choice"`, `entry.go:893-980`, commits `bfab33c`, `ba4b1d6`) to eagerly wrap all 7 YANG 1.1 shorthand node types (`anydata`, `anyxml`, `choice`, `container`, `leaf`, `list`, `leaf-list`) into `*Case` nodes before `ToEntry(a)` runs. `Modules.Process()` still calls `FixChoice()` (`modules.go:380-385`) to cover shorthand nodes added by top-level augments. **Fork quirks:** mutates AST `*Choice` in-place and omits `Source`/`Extensions` on synthesized `*Case`. | **Direct.** Enables `uses`/`refine` and `uses`/`augment` to find implicit case paths during `ToEntry`, and satisfies `schema-server`'s `processChoice()` (`container.go:163-176`) which assumes every child of a `ChoiceEntry` is a `CaseEntry`. |
| **Early return from `Modules.Process()` on error** | Returns early after `ms.process()` (`modules.go:331-333`) and after initial `ToEntry` error collection (`modules.go:342-344`). Does **not** collect `ToEntry(m).GetErrors()` after applied augments — only modules with unapplied augments have `GetErrors()` collected (`modules.go:385-388`). | `v1.6.0-2` (commit `dca1bc4`) added post-augment `GetErrors()` collection + early return before `FixChoice()`. Commit `627bd94` (in `v1.6.2-1`/`v1.6.2-2`) **removed** the post-augment `GetErrors()` loop because it surfaced `Entry.merge()` duplicate-node errors, leaving a dead `if len(errs) > 0 { return errorSort(errs) }` at `pkg/yang/modules.go:374-376`. | **Direct.** `helpers.go:63-72` fails schema loading if `Process()` returns any error. `schema-server` PR #178 (`c4c5ec0`/`181ddad`) explicitly bumped from `v1.6.0-2` to `v1.6.2-2` to stop failing on post-augment `Entry.merge()` duplicate-node collisions. |
| **`must` statement deviations & deep copy of `Entry.Extra`** | Absent in `v1.6.0` (`Entry.dup()` shallow-copied `Extra` slices). **Merged into upstream `master`** in PR #278 (`3440678`, Jul 2025). | Present in `v1.6.2-2` (`ba81f1d`): `ApplyDeviate` appends `must` on `DeviationAdd`/`DeviationReplace` (`entry.go:1441-1443`) and deletes by `Must.Name` on `DeviationDelete` (`entry.go:1503-1525`); `dup()` copies `Extra` slices (`entry.go:1761-1768`). **Shared bug (fork & upstream `master`):** on `DeviationDelete` when `!found`, `appendErr` is called without `continue`, still mutating/indexing `devNodeMust[idx]`. | **Direct.** `leaf.go:164-184`, `container.go:35`, `leaf_list.go:32` extract `e.Extra["must"]`. Deep-copying `Extra` prevents grouping `must`/`presence` mutations from leaking across `uses`. |
| **`must` on RPC `input` / `output`** | `Input` and `Output` structs lack `Must []*Must` (`pkg/yang/yang.go:694-740` in `v1.6.0` & `master`); YANG 1.1 models with `must` in RPC input/output fail to parse. | Adds `Must []*Must` (`yang:"must"`) to `Input` (`pkg/yang/yang.go:709`) and `Output` (`pkg/yang/yang.go:737`, commit `18bc68e`). | **Indirect/parse-level.** Prevents `sc.modules.Read()`/`Process()` from rejecting YANG 1.1 vendor models that include RFC 7950 `must` under RPC `input`/`output`. |
| **`tree.go` default/presence printing** | `Write()` does not print `default` or `presence`. | `tree.go:73-75, 104-114` (commit `7cc3181`) prints `default:` and `presence:`. | **None.** `schema-server` does not import root package `tree.go`. |
| **Post-`v1.6.2-2` fork changes (not yet in `schema-server`'s `go.mod`)** | Upstream `master` lacks `Exts` deviation propagation (issue #309) and drops losing nodes on merge collision. Upstream `master` *does* have negative implicit enum fix (`2bd774f`, PR #317) and `yangentry.ParseWithOptions` (`274b3b5`, `v1.6.3`) which `v1.6.2-2` lacks. | `sdcio/main` PR #4 (`4668a07`/`3f07f90`): `ApplyDeviate` appends `Exts` on `deviate add` and replaces `Exts` on `deviate replace`. Open PR #5 (`794212b`, branch `fix/augment-merge-collision`): adds `Entry.Collisions` & `Entry.Candidates(name)` to retain losing children on augment-merge name collisions (Cisco IOS-XR `um-*` models). | **Future / planned.** Important design inputs for the new compiler (especially extension deviations and multi-module local-name collisions). |

---

## Detailed Notes on Key Fork Behaviors for the New Compiler

1. **Order of operations in `uses` expansion (`ToEntry(*Uses)` in `v1.6.2-2:pkg/yang/entry.go:667-802`)**:
   - Finds grouping via `FindGrouping`, converts grouping via `ToEntry(g).dup()`, applies `s.Augment`, then applies `s.Refine`, then copies extra keywords (`if-feature`, `when`, etc.) from `Uses` onto `e`.
   - Because `convertToCase` runs inside `ToEntry` for `Choice`, shorthand case nodes already exist in `e` when `s.Augment` and `s.Refine` call `e.Find(...)`.
   - **Must fix in new compiler (do not blindly clone fork bugs):**
     - Apply `refine { config ...; }` from `refine.Config`, not `refine.Reference` (`v1.6.2-2:pkg/yang/entry.go:733-738`).
     - Check for `nil` target on `uses`-`augment` (`entry.go:689`) and return a diagnostic instead of panicking.
     - Deep-copy `ListAttr` (and all mutable per-node attributes) when instantiating a grouping so `refine`/`deviate` on `min-elements`/`max-elements` does not leak across `uses` sites (upstream #284).
     - Check YANG version against the `uses`-bearing module (`s`), not the grouping's defining module (`g`) (`entry.go:677`); note that RFC 6020 §7.12 itself actually specifies `augment 0..n` under `uses` (even though goyang issue #51 and commit `dca1bc4` treated YANG 1.0 as `0..1`).
     - Avoid mutating the parsed AST during compilation (unlike `convertToCase` setting `*nodeSlicePtr = nil` in `entry.go:555`), and preserve source/extension metadata on implicit `case` nodes.
     - Fix the `!found` missing `continue` bug in `must` `deviate delete` (`entry.go:1518-1523`).

2. **Duplicate-node collisions during augment merge (`Modules.Process()` in `v1.6.2-2:pkg/yang/modules.go:356-392`)**:
   - In both upstream and `v1.6.2-2`, `Entry.merge()` (`entry.go:1786-1790`) records `"Duplicate node ..."` onto `e.Errors` and drops the colliding child, **but `Process()` never collects `e.Errors` after the augment loop** unless a module still has unapplied augments.
   - `schema-server` depends on real vendor YANG sets with unconditional cross-module local-name collisions (e.g., Cisco IOS-XR `um-*`) still compiling rather than hard-failing `Process()`, while future `schema-server` work (`sdcio/goyang` PR #5) wants colliding children retained and disambiguated by owning module/namespace.

---

## Relevant Open Upstream Issues in `github.com/openconfig/goyang`

Queried live from `https://api.github.com/repos/openconfig/goyang/issues?state=open` (excluding non-compilation housekeeping issues such as Renovate #298, CI/branch/linting #57/#169, `cmp` usage #197, tests #196, `Statement.String()` #193, partial cache #266, `sortedErrors.Less` #72, backslash lexing #71):

| Issue | Status | Title & Compilation Relevance | Link |
| --- | --- | --- | --- |
| **#309** | open | **Allow for deviate add of extensions** — `ApplyDeviate` does not propagate `Exts` on `deviate add`/`replace` (addressed in `sdcio/goyang` PR #4). | [openconfig/goyang#309](https://github.com/openconfig/goyang/issues/309) |
| **#307** | open | **`Modules.Process()` may return non-deterministic errors from not-supported deviations** — Go map iteration order over `d.Deviate` applies `add`/`replace`/`delete`/`not-supported` in random order. | [openconfig/goyang#307](https://github.com/openconfig/goyang/issues/307) |
| **#284** | open | **`min-elements`, `max-elements` and `default` deviations are incorrectly applied to all users of a grouping** — `Entry.dup()` shares `*ListAttr` (and slice backing arrays) across `uses` instantiations. | [openconfig/goyang#284](https://github.com/openconfig/goyang/issues/284) |
| **#271** | open | **Pattern Modifier in `YangType`** — `YangType.Pattern` is `[]string`, discarding YANG 1.1 `modifier invert-match;`. Forces `schema-server` (`leaf.go:119`) to hardcode `Inverted: false`. | [openconfig/goyang#271](https://github.com/openconfig/goyang/issues/271) |
| **#269** | open | **`must` doesn't seem to be supported in deviation** — Remains open in tracker even though PR #278 (`3440678`) merged basic `must` deviation support into `master` (still has the `!found` delete bug). | [openconfig/goyang#269](https://github.com/openconfig/goyang/issues/269) |
| **#265** | open | **goyang complains augment not found** — Cross-submodule augments where submodule 2 augments a node introduced by an augment in submodule 1 fail to resolve. | [openconfig/goyang#265](https://github.com/openconfig/goyang/issues/265) |
| **#239** | open | **typedefs from a submodule not included in a module** — Typedefs defined in a submodule referenced via the parent module's prefix fail to resolve. | [openconfig/goyang#239](https://github.com/openconfig/goyang/issues/239) |
| **#226** | open | **Add support for `presence` field in `Entry`** — `presence` is only stored untyped in `Entry.Extra["presence"]`; `schema-server` (`container.go:124-134`) must inspect `Extra`. | [openconfig/goyang#226](https://github.com/openconfig/goyang/issues/226) |
| **#214** | open | **Cross-Module deviation statement doesn't properly check module prefixes?** — Deviation target path elements without proper prefixes still compile. | [openconfig/goyang#214](https://github.com/openconfig/goyang/issues/214) |
| **#198** | open | **goyang should error out if there are duplicate namespaces among modules** — Currently accepts duplicate module namespaces silently. | [openconfig/goyang#198](https://github.com/openconfig/goyang/issues/198) |
| **#190** | open | **allow multiple `default` substatements for `leaf-list` types (YANG 1.1)** — `deviate` and `refine` lack YANG 1.1 multi-default support upstream (`refine` addressed in `sdcio/goyang v1.6.2-2`). | [openconfig/goyang#190](https://github.com/openconfig/goyang/issues/190) |
| **#189** | open | **Don't process submodule if module doesn't exist** — `Modules.Process()` processes orphan submodules when their `belongs-to` module is absent. | [openconfig/goyang#189](https://github.com/openconfig/goyang/issues/189) |
| **#177** | open | **Input/output nodes for an `action` defined in a grouping have incorrect parents in entry tree** — `Parent` pointers break after `uses`, panicking in `InstantiatingModule()`. | [openconfig/goyang#177](https://github.com/openconfig/goyang/issues/177) |
| **#176** | open | **`Entry.merge` should merge the `Identities` field** — Submodule identities are not merged into the parent module's `Entry.Identities`. | [openconfig/goyang#176](https://github.com/openconfig/goyang/issues/176) |
| **#174** | open | **List of Missing Semantic Checks** — Umbrella tracking semantic validation omitted by goyang's IR builder. | [openconfig/goyang#174](https://github.com/openconfig/goyang/issues/174) |
| **#146** | open | **Cannot replace node with deviate/augment combo** — Because `Augment` runs before `ApplyDeviate` in `Process()`, removing a node with `deviate not-supported` and re-adding it via `augment` collides with `Duplicate node`. | [openconfig/goyang#146](https://github.com/openconfig/goyang/issues/146) |
| **#143** | open | **how to get a `(*yang.Entry).Dir` if the module just augments another module?** — Augment-only modules have empty `Dir` after augmentation merges into target modules. | [openconfig/goyang#143](https://github.com/openconfig/goyang/issues/143) |
| **#96** | open | **Tracking `uses` for Entries** — Design issue around `Entry.Uses` / identifier scoping. | [openconfig/goyang#96](https://github.com/openconfig/goyang/issues/96) |
| **#87** | open | **`(*yang.Entry).Find()` fails to find valid schema node identifiers** — Remote/prefixed schema node identifier paths in deviations/augments fail `Find()`. | [openconfig/goyang#87](https://github.com/openconfig/goyang/issues/87) |
| **#79** | open | **`"notification"` inside `"list"` and `"container"` is not supported** — YANG 1.1 RFC 7950 §7.16 notifications under data nodes fail to parse. | [openconfig/goyang#79](https://github.com/openconfig/goyang/issues/79) |
| **#75** | open | **`"augment"` inside `"uses"` is not supported** — Upstream gap addressed by `sdcio/goyang v1.6.2-2`. | [openconfig/goyang#75](https://github.com/openconfig/goyang/issues/75) |
| **#66** | open | **goyang fails on some model path directory order** — Module/import search depends sensitively on `-path` ordering when duplicate module names/revisions exist. | [openconfig/goyang#66](https://github.com/openconfig/goyang/issues/66) |
| **#51** | open | **Supporting YANG 1.1 changes to sub-statement cardinalities** — Struct fields typed as single pointers instead of slices reject YANG 1.1 `0..n` substatements (e.g., `Uses.Augment`, `Refine.Default`). | [openconfig/goyang#51](https://github.com/openconfig/goyang/issues/51) |
| **#5** | open | **prefix handling is incomplete** — `Entry.Dir` keys ignore module prefixes/namespaces, causing collisions and forcing callers to strip prefixes or disambiguate externally. | [openconfig/goyang#5](https://github.com/openconfig/goyang/issues/5) |

---

## `schema-server` Workarounds

### 1. `pkg/schema/references.go` (Leafref resolution, reverse references, and choice/case stripping)

- **Post-compile leafref resolution & back-reference index (`buildReferencesAnnotation`, `buildReferences`, lines 28–75):** goyang leaves `YangType.Path` as a raw string and builds no reverse references. `schema-server` walks the compiled `Entry` tree (skipping `isState(e)`), normalizes each `leafref` path, resolves it via `sc.GetEntry(pes)`, and writes `refEntry.Annotation["REF_"+e.Path()] = e`.
  - *Implementation quirk (lines 60–73):* When `ce.IsCase() || ce.IsChoice()`, `buildReferences` recurses into `ce.Dir` and then calls `sc.buildReferences(ce)`, visiting choice/case subtrees twice.
- **Relative path normalization skipping `choice`/`case` (`relativeToAbsPath`, lines 150–180; `relativeToAbsPathKeys`, lines 94–148; `buildPathUpFromEntry`, lines 202–224):** Because goyang preserves `ChoiceEntry` and `CaseEntry` as parents in `Entry.Parent` (and includes them in `Entry.Path()`), `schema-server` manually skips `IsChoice() || IsCase()` when:
  - stepping up `..` and prepending ancestor data-tree names (`relativeToAbsPath`, fixed for OcNOS in commit `2a1f260`, tested in `references_test.go:49-87` and `object_test.go:532-596`);
  - resolving `current()` / `..` inside leafref predicate keys (`relativeToAbsPathKeys`, lines 118–146 — note line 145 still emits `ce.Path()` containing choice/case labels, explicitly deferred in commit `2a1f260`);
  - formatting back-reference XPaths for `LeafSchema.Reference` (`buildPathUpFromEntry`, lines 202–224, called from `leaf.go:67`).
  - *Bug in `relativeToAbsPath` (lines 162–164):* `for (ce.IsCase() || ce.IsChoice()) && ce.Parent != nil { ce = ce.Parent.Parent }` skips two levels per iteration, assuming strict choice+case pairs rather than arbitrary nesting.
- **Prefix stripping (`normalizePath`, lines 85–89; `relativeToAbsPathKeys`, lines 130–138):** Strips `prefix:` from every path element because goyang's `Entry.Dir` is keyed by unqualified local name.

### 2. `pkg/schema/object.go` (Unified multi-module root, choice/case flattening, module collision workarounds)

- **Synthetic root & multi-module lookup (`schema.go:68-81`, `object.go:66-168`):** goyang compiles modules into separate per-module `Entry` trees (`ms.Modules`). `schema-server` constructs a synthetic `__root__` `DirectoryEntry` and implements `FindPossibleModulesForPathElement` + `GetEntry` to dispatch both prefixed (`mod:elem`) and unprefixed (`elem`) paths across loaded modules.
- **Imported-module deprioritization (`object.go:138-140`, `pkg/config/schema.go:30`, `pkg/utils/path.go:299`, commit `17ebdfa`):** When an unprefixed top-level container name exists in multiple loaded modules (e.g., vendor module vs imported `ietf-*`/`iana-*` modules), `schema-server` sorts candidate modules so prefixes in `config.DeprioritizedModules` (`"ietf"`, `"iana"`) are tried last, iterating candidates until `getEntry` succeeds. (Repeated in `pkg/store/persiststore/persiststore.go:800-802`.)
- **SONiC module-name / top-level-container collision fallback (`object.go:103-106`, commits `98650ca`, `1983d34`):** When a YANG module shares the same name as its first top-level container (or a caller requests the module itself), `GetEntry` falls back to returning `mods[0]` when `len(mods) == 1 && len(pe) == 1 && mods[0].Name == pe[0]`.
- **Choice/case flattening across all lookup APIs:**
  - `getChildren` (`object.go:369-423`): Recursively flattens `IsChoice() || IsCase()` descendants into the effective data-tree child list.
  - `getEntry` (`object.go:170-211`) and `getEntryCh` (`object.go:522-571`): Walk via `getChildren`, strip `prefix:`, and at `len(pe) == 0` unwrap same-named shorthand choice/case children (`if ee := e.Dir[e.Name]; ee != nil`, lines 180–185, 533–537).
  - `buildPath` (`object.go:254-367`) and `findChoiceCase` (`object.go:574-598`): Explicitly bypass `IsCase()` (citing RFC 7950 §7.9.2), handle same-name implicit choice under container (`object.go:328-333`) and shorthand case (`object.go:323-325`), and scan choice/case entries when `e.Dir[nxt]` misses. (*Limitation:* `findChoiceCase` only descends one choice + one case level, not nested choice-in-choice.)
- **Manual prefix-to-module resolution (`object.go:144-166`):** Inspects `yang.RootNode(e.Node)` and `mod.Import` to resolve module prefixes back to loaded `sc.root.Dir` entries.

### 3. `pkg/schema/expand.go` (Path expansion through choice/case and list key wildcards)

- **Choice/case transparency during path expansion (`getPathElems`, lines 61–74):** Matches `e.IsCase()` and `e.IsChoice()` and recurses into `e.Dir` without emitting a `PathElem`, because goyang keeps choice/case nodes inside `e.Dir`.
- **Config/state inheritance walk (`isState`, defined in `container.go:114-122`, used in `expand.go:79,83,95,99` and `references.go:42`):** Walks `e.Parent` checking `e.Config == yang.TSFalse` rather than calling goyang's `Entry.ReadOnly()` (note `ReadOnly()` also treats `OutputEntry` as read-only).
- **Parent-walk list key wildcarding (`populatePathKeys`, lines 154–179):** Walks `ce = ce.Parent` backward alongside `p.GetElem()[i]` to fill missing list keys with `"*"`. (*Existing bug:* does not skip `IsChoice() || IsCase()` parents, so `ce` drifts out of sync with `p.GetElem()[i]` under choice/case.)

### 4. Adjacent `schema-server` Workarounds Outside Those Three Files

- **`pkg/schema/container.go`:**
  - `isPresence` (`124-134`): Reads untyped `e.Extra["presence"]` (`*yang.Value`) due to upstream issue #226.
  - `getChoiceInfo` / `processChoice` (`136-176`): Reads `e.Dir` for `IsChoice()` and assumes all children of a choice are `CaseEntry` whose `.Dir` holds the data nodes (relies on `convertToCase`/`FixChoice`; only handles 1 level of choice/case).
- **`pkg/schema/leaf.go`:**
  - `getMustStatement` (`164-184`): Reads `e.Extra["must"]` (`*yang.Must`) and normalizes embedded `\n` to `" "` (commit `c6a62d2`).
  - `getIfFeature` (`186-198`): Reads `e.Extra["if-feature"]` (`*yang.Value`).
  - `toSchemaType` (`116-121, 132-155`): Hardcodes `Pattern.Inverted: false` (due to upstream issue #271), maps identityref prefixes via `yang.RootNode(identity)`, and manually resolves `Yleafref` target types via `normalizePath` + `sc.GetEntry`.
- **`pkg/store/persiststore/persiststore.go`:**
  - `addSchemaElem` (`573-608`) and `getEntryPath` (`648-669`): Skip `IsChoice() || IsCase()` when building BadgerDB storage keys.

---

## Unverified / Caveats

- **Unit-test coverage of fork behaviors inside `schema-server`:** `pkg/schema/*_test.go` only contains `object_test.go` (testing `BuildPath`, `getChildren`, and `leafref-under-choice` against `testdata/dummy` and `testdata/srl-latest-yang-models`) and `references_test.go`. There are no dedicated unit tests in `schema-server` exercising `refine`, `uses`-`augment`, nested `choice`, or `must` deviations directly; dependency on those fork behaviors was established from `schema-server`'s `go.mod` replace history (`1d16084`, `181ddad`/`c4c5ec0`), its field reads on `*yang.Entry`, and `sdcio/goyang`'s own tests (`entry_test.go`, `testdata/refine-tests.yang`, `testdata/presence-tests.yang`).
- **Exact vendor YANG models that triggered `v1.6.0-2` → `v1.6.2-2` ("false duplicate node errors"):** Confirmed from `schema-server` commit `181ddad` ("Bump goyang to v1.6.2-2 to fix false duplicate node errors") and `sdcio/goyang` commit `627bd94` ("remove added error checks resulting in duplicate node errors (due to merge function)"), and `sdcio/goyang` PR #5 (`794212b`) cites Cisco IOS-XR `um-*` models; the specific model set that triggered PR #178 in June 2025 is not named in the commit message itself.
- **RFC 6020 §7.12 cardinality of `augment` inside `uses`:** `sdcio/goyang` commit `dca1bc4` (and `openconfig/goyang` issue #51) treat YANG 1.0 `uses` as allowing at most one `augment`; verify against RFC 6020 §7.12 ABNF/table directly before deciding whether the new compiler should reject `>1` `augment` under YANG 1.0 `uses`.

---

## Sources

### Local Repositories (Primary Source Code)
- `/home/mava/projects/schema-server` (HEAD `052eae8`):
  - `go.mod:5,17`, `go.sum:162-163`
  - `pkg/schema/schema.go:43-91, 141-166`
  - `pkg/schema/helpers.go:28-74`
  - `pkg/schema/references.go:28-224`
  - `pkg/schema/references_test.go:49-254`
  - `pkg/schema/object.go:66-598`
  - `pkg/schema/object_test.go:532-596`
  - `pkg/schema/expand.go:28-179`
  - `pkg/schema/container.go:26-176`
  - `pkg/schema/leaf.go:28-198`
  - `pkg/schema/leaf_list.go:22-58`
  - `pkg/config/schema.go:30`, `pkg/utils/path.go:296-299`
  - `pkg/store/persiststore/persiststore.go:573-669, 800-802`
  - Git history commits: `1d16084`, `c4c5ec0`/`181ddad`, `2a1f260`, `17ebdfa`, `98650ca`, `1983d34`, `ae13333`, `34001be`, `c6a62d2`
- `/home/mava/projects/goyang` (remotes `origin` = `openconfig/goyang`, `sdcio` = `sdcio/goyang`):
  - Upstream `v1.6.0` (`9eb429861853c1f2d743138c87f2da95a6fa151e`) and `origin/master` (`2bd774f`)
  - Fork `v1.6.2-2` (`ba81f1d0a1b5cb124fcb984a14787ebc3ff319f2`), `v1.6.0-2` (`2358f95`), `sdcio/main` (`3f07f90`), branch `fix/augment-merge-collision` (`794212b`)
  - Files inspected at exact tags: `pkg/yang/entry.go`, `pkg/yang/modules.go`, `pkg/yang/yang.go`, `pkg/yang/types_builtin.go`, `pkg/yang/entry_test.go`, `tree.go`, `testdata/refine-tests.yang`, `testdata/presence-tests.yang`
  - Fork commits inspected: `b73878a`, `dca1bc4`, `18bc68e`, `bfab33c`, `ba4b1d6`, `627bd94`, `7cc3181`, `dd1443c`, `ba81f1d`, `4668a07`, `794212b`; upstream commit `3440678`

### Remote GitHub Repositories & Issue Trackers
- `https://github.com/sdcio/goyang` — tags (`v1.6.0-1`..`v1.6.2-2`) and PRs [#1](https://github.com/sdcio/goyang/pull/1), [#2](https://github.com/sdcio/goyang/pull/2), [#3](https://github.com/sdcio/goyang/pull/3), [#4](https://github.com/sdcio/goyang/pull/4), [#5](https://github.com/sdcio/goyang/pull/5)
- `https://github.com/openconfig/goyang` — `master` HEAD `2bd774f` and open issues tracker (`https://github.com/openconfig/goyang/issues`, 24 compilation-relevant open issues listed above)
