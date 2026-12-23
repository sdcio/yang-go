# 18: First SR Linux run

**Spec:** [yang-go v1](../spec.md)

**What to build:** A maintainer can fetch a pinned SR Linux model set, compile it, and see what fails, how long it takes and how much memory it uses. The point is to find design problems early, so a full pass is not required.

**Blocked by:** 05 (Error recovery and severity overrides), 07 (Patterns), 10 (Augments)

**Status:** resolved

- [x] A script fetches the models at a pinned revision; they are not committed
- [x] The run is opt-in and the default test run needs no network
- [x] The run never panics, and failures are listed by diagnostic code
- [x] Each failure is classed as unfinished work, a bug in this library, or a real model quirk
- [x] A real quirk not covered by the rule table is raised for a human decision, not silently tolerated
- [x] Compile time, allocations and live heap are measured and recorded with the hardware used
- [x] If the numbers suggest a performance target is out of reach, the likely cause is recorded as a comment on this ticket

## Comments

### Tooling

- `scripts/fetch-models.sh` fetches SR Linux v24.3.1 (commit `3c947b32d22f86ea5673b1604ce6543ee0fefa92`, 471 files, 5.8 MB) into `.models/srlinux`. A further set is one more line in the script. [Architecture §7](../../../docs/architecture.md#7-conformance-test-strategy) has the commands.
- v24.3.1 was chosen because it is the release closest to the local copy and has the size that the performance target names. 461 of its files are identical to those of the local copy, which is from May 2024.
- The source is public and was read without credentials. `github.com/nokia/srlinux-yang-models` redirects to the account `nokia-steward`, which was created in August 2026 and is not verified by GitHub. The pinned commit protects against changed content, but see question 3.
- `TestSRLinux` compiles all 420 modules as shipped and lists the findings by code. `TestSRLinuxTree` and the benchmark need a schema, so they leave out `ietf-snmp` and list three older revisions as import-only.

### Failures in v24.3.1

No panic under either policy, also not in the other 52 releases from v21.3.1 to v26.10.1, which were compiled once under `Tolerant`.

| Code | Count | Strict | Tolerant | Class |
|---|---|---|---|---|
| `MissingImport` | 1 | Error | Error | Model quirk, not in the rule table: `ietf-snmp` includes `ietf-snmp-community` by revision 2014-12-10, but the file shipped is 2015-01-23. In all 53 releases. Question 1 |
| `DuplicateImplementedRevision` | 3 | Error | Warning | Model quirk in the rule table: older revisions of `ietf-datastores` (1) and `ietf-yang-library` (2). They come from listing every file as implemented; a caller who lists them as import-only gets no diagnostic |
| `CanonicalStatementOrder` | 235 | Info | Info | Not a failure |

- **Other releases** have one more error under `Tolerant`, also a quirk that is not in the rule table: a space at the end of an `if-feature` expression is a `SyntaxError`, once in v22.3.2 to v22.6.5 and twice in v25.7.1 to v25.10.3. Question 2. The 12 empty augments of v26.10.1 are `EmptyAugment`, which the table covers.
- **Bugs in this library:** none found. The nodes, their kinds and `config` are the same as those of pyang 2.6.1, 24,222 in v24.3.1 and 33,811 in v26.10.1, with `if-feature` and `deviation` statements removed for pyang and without `ietf-snmp` and `ietf-srl-augments`. Every node of v24.3.1 is found by its schema path and its data path.
- **Unfinished work** causes no diagnostic: 5 `deviation` statements, the content of RPCs, actions and notifications, and all `leafref`, `when`, `must`, `default` and `if-feature` semantics are passed over silently. New findings are likely once tickets 11 to 17 check them.
- The `must` at `srl_nokia-if-ip.yang:260` in v24.3.1 has one `..` too many and leaves the tree. pyang reports it; yang-go will not, because location steps are not checked against the tree.

### Measurements

v24.3.1 without `ietf-snmp`, 419 modules, reading the files included (they were in the page cache). Intel Xeon E5-1660 v3 at 3.00 GHz (8 cores, 16 threads), 64 GB, Ubuntu 24.04, Go 1.23.0. Other work was running on the machine, with a load of 3 to 8.

| | Target | Measured | Runs |
|---|---|---|---|
| Compile time, 16 threads | < 1 s | 136 to 145 ms | 40 of 20 compilations each, both policies |
| Compile time, `-cpu 4` | | 198 to 210 ms | 5 of 10 |
| Compile time, `-cpu 1` | | 375 to 392 ms | 5 of 10 |
| Allocated per compilation | | 73 MB in 770,000 allocations | same in all runs |
| Live heap after GC | < 100 MB | 12.4 to 12.6 MB | same 40 |

- The policies do not differ measurably. The local copy gives the same numbers. v26.10.1 (600 files, 9.0 MB) takes 178 to 231 ms and keeps 17.7 MB.
- **No target looks out of reach**, but the numbers will grow with tickets 11 to 17.
- Parsing and grammar checks are 64 % of the CPU time and run in parallel; building the tree is one goroutine. Garbage collection is about 16 %.
- Of the live heap, the nodes are 44 % and strings copied from the source 19 %. The source text itself is not kept.

### Questions for a human

1. `ietf-snmp`: no release returns a schema under `Tolerant` as long as this module is listed, which ticket 20 asks for. Leave the module out of the set, or add a tolerance that takes the shipped revision? Its own revision history does contain 2014-12-10.
2. Space around an `if-feature` expression: keep the error, or add a tolerance with a code of its own? pyang 2.6.1 accepts it silently.
3. Is `nokia-steward` the intended new home of the SR Linux models?

**Answered on 2026-12-23:**

1. Add a tolerance that takes the shipped revision: `IncludeRevisionMismatch`, see [ticket 22](22-last-sr-linux-tolerances.md).
2. Add a tolerance with a code of its own: `IfFeatureWhitespace`, see ticket 22.
3. Yes, `nokia-steward` is the new home.
