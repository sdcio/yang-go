# 07: Patterns

**Spec:** [yang-go v1](../spec.md)

**What to build:** String patterns match with XSD semantics. The translator turns XSD 1.0 regular expressions into RE2 and is the second agreed test seam.

**Blocked by:** 06 (Types and typedefs)

**Status:** resolved

- [x] Table tests of the translator cover anchoring, `^` and `$` as literals, dot, character-class subtraction, Unicode blocks and categories, and the XSD `\i`, `\c`, `\d`, `\w` and `\s` escapes
- [x] Counted repeats over 1000 are split where possible; a pattern beyond RE2's size limit fails cleanly
- [x] Compiled patterns expose the original and translated text, inverted matching and the error message and tag
- [x] Patterns from every typedef level apply
- [x] Fixtures cover `PatternLenient` under both policies, including a pattern rescued by the retry and one that ends up inactive
