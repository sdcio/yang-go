Type: research
Status: resolved
Blocked by:

## Question

Which differences between YANG 1.0 (RFC 6020) and YANG 1.1 (RFC 7950) change compiler behavior, and which published RFC 7950 errata alter normative semantics the compiler must implement? Cover at least: quoted-string escaping, single-identifier `if-feature`, single-base `identity`, `leafref` inside `union`, `leaf-list` `default`, and the `version` statement. Cite the RFC section and the errata ID for each claim.

## Answer

Full findings, the difference table, and the errata audit are in [research/01-rfc-errata-and-yang10-vs-11.md](../research/01-rfc-errata-and-yang10-vs-11.md).

- 1.1 makes `yang-version` mandatory. 1.0 and 1.1 modules cannot include each other's submodules, and 1.0 modules cannot import 1.1 modules by revision.
- 1.1 tightens lexical rules: only `\n`, `\t`, `\"` and `\\` escapes in double quotes. Also restricts `yang-char` and drops the 1.0 ban on `xml`-prefixed identifiers.
- 1.1 adds `if-feature` boolean expressions and allows multiple `base` statements on `identity`. It also allows `leafref` and `empty` inside `union`, and adds `require-instance`.
- 1.1 adds `leaf-list` `0..n` defaults and new statements: `action`, `anydata`, and data-node `notification`.
- Verified normative errata that affect compilation: 4794, 5807, 4916, 5489, 5517, 6570.
- Held for document update: 5617 (`deref()` in leafref path), 6031 (`require-instance` on derived types), 9005 (referential integrity).
- Open ABNF ambiguity errata (9391 to 9394, duplicated by 9400 to 9403) affect parser generation, not accepted modules.
