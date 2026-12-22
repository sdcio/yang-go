# XSD 1.0 Regular Expressions (RFC 7950 §9.4.5) vs Go RE2 (`regexp`)

*Researched against primary sources on 2026-12-21: [RFC 7950](https://www.rfc-editor.org/rfc/rfc7950.txt), [W3C XML Schema Part 2: Datatypes Second Edition (XSD 1.0)](https://www.w3.org/TR/xmlschema-2/), [W3C XML 1.0 Second Edition](https://www.w3.org/TR/2000/REC-xml-20001006), Go 1.22.2 `regexp/syntax` and `unicode` source, and upstream/local YANG implementations (`CESNET/libyang`, `mbj4668/pyang`, `openconfig/goyang`, local `yang-parser`, `libyang-rust`, `libyang-python`).*

> **Spec-numbering note:** RFC 7950 §9.4.5 (`pattern`) and §10.2.1 (`re-match()`) normatively reference `[XSD-TYPES]`, which §18.1 identifies as **XML Schema Part 2: Datatypes Second Edition** (`REC-xmlschema-2-20041028`, i.e., **XSD 1.0**). In XSD 1.0 (`w3.org/TR/xmlschema-2/`), Regular Expressions is **Appendix F** (Appendix G is the non-normative Glossary). Regular Expressions moved to **Appendix G** in [XSD 1.1 Part 2](https://www.w3.org/TR/xmlschema11-2/) (which also changed `\i`/`\c` to XML 1.0 5th Edition `NameStartChar`/`NameChar`). All normative claims below follow XSD 1.0 Appendix F as required by RFC 7950.

---

## Summary

**Yes — formally, every XSD 1.0 regular expression denotes a regular language over Unicode code points and can be translated into an exact equivalent Go RE2 (`regexp`) expression, *except* when hitting Go RE2's compile-time size/repetition limits.** XSD 1.0 has no backreferences, lookarounds, or recursion, and every XSD character-class feature that RE2 lacks (`\p{Is...}` Unicode blocks, arbitrarily nested `[a-z-[d-f]]` character-class subtraction, `\i`/`\c`, Unicode `\d`/`\w`, strict 4-char `\s`, `Cn`, and `C` excluding `Cs`) evaluates to a finite set of Unicode code-point intervals that a dedicated XSD parser + interval-algebra translator can compile into flat RE2 rune classes wrapped in `\A(?:...)\z`.

However, **passing raw or naively patched XSD patterns to `regexp.Compile` is fundamentally broken** — RE2 differs silently on anchoring, `^`/`$`, `.`, `\d`, `\w`, `\s`, `\p{C}`, and `[a-z-[d-f]]`, and rejects `\p{Is...}`, `\p{Cn}`, `\i`, and `\c`. The **only genuinely untranslatable / uncompilable XSD constructs in Go RE2** are expressions whose counted repetitions exceed RE2's NFA unrolling limits (`min > 1000` or `max > 1000` directly, or factored/nested repeats exceeding Go's `maxSize` ≈ 3.35M NFA instructions, `maxHeight = 1000`, or `maxRunes` ≈ 33.5M).

Existing YANG tools split sharply: `pyang` delegates to `libxml2`'s native XSD regex engine via `lxml`; `libyang` translates a partial subset (anchoring, `^`/`$`, `]`, positive `\p{Is...}` blocks) to PCRE2; `openconfig/goyang` does **not** compile or validate XSD `pattern` at all (only `openconfig-extensions:posix-pattern`); and local `yang-parser` only anchors `^(...)$` and string-replaces `\p{IsBasicLatin}`.

---

## XSD 1.0 Appendix F vs Go RE2 (`regexp`) — Construct Comparison & Translation Feasibility

| Construct | XSD 1.0 Appendix F Semantics (Normative via RFC 7950 §9.4.5) | Go RE2 (`regexp.Compile` / `syntax.Perl`) Behavior | Exact Translation to RE2? |
| :--- | :--- | :--- | :--- |
| **Implicit full-string anchoring** | Implicitly anchored at head and tail; pattern must match the entire string (Appendix F). | Unanchored substring match by default. | **Exact.** Wrap translated body in `\A(?:<expr>)\z`. (`(?:...)` prevents top-level `a\|b` from splitting the anchors.) |
| **`^` and `$` outside `[...]`** | Ordinary literal characters — NOT in `Char`'s excluded metacharacter set (`[^.\?*+()\|#x5B#x5D]`, prod. `[10]`). `\$` is not even a valid `SingleCharEsc` (`[24]`). | Anchors: `OpBeginText` (`\A`) and `OpEndText` (`\z`) under default `OneLine` (`parse.go:955-968`); line anchors under `(?m)`. | **Exact.** Escape unescaped `^` and `$` outside `[...]` to `\^` and `\$` (and reject `\$` in strict XSD mode). |
| **Wildcard `.`** | `[^\n\r]` — any XML char except `#x0A` (LF) and `#x0D` (CR) (`[37a]`). | `OpAnyCharNotNL` by default (`DotNL = false`, `parse.go:970-975`) — excludes **only `\n`**, **matches `\r`**! | **Exact.** Translate `.` outside `[...]` to `[^\n\r]` (or XML `Char \ {\n, \r}`). |
| **Unicode block escapes (`\p{IsBasicLatin}`, `\P{Is...}`)** | `\p{Is<Block>}` and `\P{Is<Block>}` (`[36]`). 84 distinct Unicode 3.1 block names (excluding the 3 surrogate blocks). `Specials` is disjoint: `#xFEFF` and `#xFFF0–#xFFFD`. Newer Unicode blocks encouraged. | **Unsupported.** `unicodeTable()` (`parse.go:1648-1660`) only checks `unicode.Categories`, `unicode.Scripts`, and `"Any"`. Fails with `ErrInvalidCharRange`. | **Exact.** Map each block name via a static table to exact rune interval(s) (handling disjoint `Specials` without `\|`), resolved through interval algebra for both `\p{Is...}` and `\P{Is...}` inside or outside `[...]`. |
| **Unicode category escapes (`\p{...}`, `\P{...}`)** | Braces required (`[25]-[35]`). Categories: `L, Lu..Lo, M, Mn..Me, N, Nd..No, P, Pc..Po, Z, Zs..Zp, S, Sm..So, C, Cc, Cf, Co, Cn`. **Excludes `Cs`** (surrogates); **`C` includes `Cn`**. No Unicode scripts (`\p{Greek}` invalid; block is `\p{IsGreek}`). | Supports `\p{Name}`, unbraced `\pL`, `\p{^Name}`, scripts (`unicode.Scripts`), and `"Any"`. **`Cn` is absent** from `unicode.Categories` (`tables.go:9-46`), so `\p{Cn}` fails! **`Cs` IS present** and included in `unicode.C`, while `Cn` is missing from `unicode.C`. | **Exact** (for a given Unicode edition). Compute `Cn` as complement of all assigned categories (excluding surrogates); emit XSD `\p{C}` as `Cc ∪ Cf ∪ Co ∪ Cn` (excluding `Cs`); reject `\p{Cs}`, scripts, `"Any"`, unbraced `\pL`, and `\p{^...}` in strict mode. |
| **Character-class subtraction (`[a-z-[d-f]]`)** | `(posCharGroup \| negCharGroup) '-' charClassExpr` (`[16]`), identifying set difference `C(G) \ C(C)`. Recursively nestable (`[a-z-[d-f-[e]]]`, `[\i-[:]]`). | **Unsupported.** `parseClass()` (`parse.go:1738-1830`) parses `-` and `[` as literal class members and closes at the first `]`, leaving a stray literal `]` — **silently wrong!** | **Exact.** Evaluate every `charClassExpr` (ranges, escapes, negations, nested subtractions) into a canonical sorted slice of disjoint rune intervals `[lo, hi]` using set union, complement, and difference, then emit a flat RE2 class `[\x{...}-\x{...}...]`. |
| **`\i`, `\I`, `\c`, `\C`** | XML 1.0 2nd Ed name chars (`[37]`): `\i` = `Letter \| '_' \| ':'` (`REC-xml-20001006` `[84]-[86]`); `\c` = `NameChar` (`Letter \| Digit \| '.' \| '-' \| '_' \| ':' \| CombiningChar \| Extender`, `[4]`, `[84]-[89]`); `\I = [^\i]`, `\C = [^\c]`. | **Unsupported.** `\i`, `\I`, `\c`, and `\C` all fail with `ErrInvalidEscape` (`parse.go:1029-1031, 1450-1562`). | **Exact.** Encode XML 1.0 2nd Ed `Letter`/`NameChar` tables as static rune-interval tables and expand via interval algebra. |
| **`\d` and `\D`** | `\d` = `\p{Nd}` (all Unicode decimal digits); `\D` = `[^\d]` (`\P{Nd}`). | **ASCII-only:** `\d` = `[0-9]`, `\D` = `[^0-9]` (`perl_groups.go:10-12`). | **Exact.** Translate `\d` → `\p{Nd}` and `\D` → `\P{Nd}` (or resolve via interval algebra). |
| **`\w` and `\W`** | `\w` = `[#x0000-#x10FFFF]-[\p{P}\p{Z}\p{C}]` (= `L ∪ M ∪ N ∪ S`). **Excludes `_`** (`Pc` punctuation!) and **includes marks & symbols** (`+`, `$`, combining marks). `\W` = `[^\w]`. | **ASCII-only:** `\w` = `[0-9A-Za-z_]` (includes `_`, excludes non-ASCII letters/digits/marks/symbols); `\W` = `[^0-9A-Za-z_]` (`perl_groups.go:20-25`). | **Exact.** Translate `\w` → `[\p{L}\p{M}\p{N}\p{S}]` and `\W` → complement (via interval algebra, matching XSD `C` with `Cn` and without `Cs`). |
| **`\s` and `\S`** | Strictly 4 characters: `[#x20\t\n\r]` (space, HT, LF, CR). Excludes `\f` and `\v`. `\S` = `[^\s]`. | **5 characters:** `[\t\n\f\r ]` — includes form feed `\f` (`0x0C`) (`perl_groups.go:14-18`). | **Exact.** Translate `\s` → `[ \t\n\r]` and `\S` → `[^ \t\n\r]`. |
| **Counted quantifiers `{n}`, `{n,}`, `{n,m}`** | `QuantExact ::= [0-9]+` (`[4]-[8]`) with **no syntactic upper bound** (`n <= m`). No `{,m}`, no lazy `+?`/`*?`/`{n,m}?`. | Hard parser error `ErrInvalidRepeatSize` if `min > 1000` or `max > 1000` (`parse.go:1006`, `doc.go:51-53`). Also enforces `maxSize ≈ 3.35M` unrolled NFA instructions (`parse.go:101-104`) and `maxHeight = 1000`. Supports lazy `*?`. | **Partial / Bounded.** Moderate counts (e.g. `{0,4096}`) can be split/factored into `<= 1000` chunks (e.g., `x{1000}x{1000}...`), **but arbitrarily large or nested counts exceed RE2's `maxSize` limit and cannot compile.** Reject lazy `?` in strict XSD parsing. |
| **Grouping `(...)`** | Plain `(` `regExp` `)` only (`[9]`). No `(?:...)`, no `(?i)` flags, no named captures. | `(re)` creates a capture group; `(?flags:re)` and `(?P<name>re)` change flags or capture. | **Exact.** Translate XSD `(...)` to non-capturing `(?:...)`; reject `(?...)` in strict XSD parsing. |
| **Single-char escapes & punctuation rules** | Only 17 escapes in `SingleCharEsc` (`[24]`): `\n \r \t \\ \| \. \- \^ \? \* \+ \{ \} \( \) \[ \]`. Unescaped `]` outside `[...]` forbidden (`[10]`); unescaped `[` or `]` inside `[...]` forbidden (`[21]-[22]`); unescaped `-` inside `[...]` only valid at start/end or as range/subtraction. No POSIX `[:alpha:]`. | Accepts `\a`, `\f`, `\v`, octal `\123`, hex `\x7F`/`\x{...}`, `\Q...\E`, `\A`, `\z`, `\b`, `\B`, any escaped ASCII punctuation (`\/`, `\$`, `\_`). Allows literal `]` outside `[...]`, `[]a]`, `-` anywhere in `[...]`, and `[[:alpha:]]` POSIX classes (`parse.go:1450-1820`). | **Exact** when parsed by a dedicated XSD parser (never pass raw input to `regexp.Compile`), escaping literal characters as needed for RE2 (e.g., escaping `[` inside `[...]` so `[[:alpha:]]` isn't misparsed as a POSIX class). |
| **Complement universe (XML `Char` vs all runes)** | Negations `[^...]`, `\P`, `\I`, `\C`, `\D`, `\W`, `\S`, `.` range over XML 1.0 `Char`: `#x9 \| #xA \| #xD \| [#x20-#xD7FF] \| [#xE000-#xFFFD] \| [#x10000-#x10FFFF]` (excludes most C0 controls, surrogates, `#xFFFE–#xFFFF`). | `appendNegatedClass` complements over all runes `[0x0000, 0x10FFFF]` (`parse.go:1974-1987`). | **Exact.** In YANG 1.1 (RFC 7950 §9.4), legal `string` values already exclude C0 controls (except HT/LF/CR), surrogates, and Unicode noncharacters; if matching arbitrary Go strings, intersect complemented intervals with XML 1.0 `Char` (or `yang-string`). |
| **YANG `modifier invert-match` & multiple `pattern`s** | RFC 7950 §9.4.5: multiple `pattern`s on a type and its base types are ANDed. §9.4.6: `modifier invert-match` requires the string *not* to match that pattern. | Single regex engine has no negation of full expressions. | **Exact (outside regex).** Compile each `pattern` independently into a `*regexp.Regexp` + `inverted bool`; check `re.MatchString(s) != p.inverted` for all patterns. |

---

## What Is Untranslatable (or Fundamentally Limited) in Go RE2

1. **Large or nested counted repetitions (`{n,m}` exceeding RE2 limits):**
   - Go's `regexp/syntax` rejects any single `{min,max}` with `min > 1000` or `max > 1000` (`parse.go:1006`, `ErrInvalidRepeatSize`).
   - Unlike PCRE2 or a counting-NFA engine, Go's RE2 VM has no runtime counter instruction; `simplify.go` unrolls `x{n,m}` into explicit NFA states, capped at `maxSize = (128 << 20) / 40 = 3,355,443` instructions (`parse.go:101-104`) and `maxHeight = 1000` (`parse.go:93`).
   - Splitting/factoring (e.g. `a{0,4096}` → `a{0,1000}a{0,1000}a{0,1000}a{0,1000}a{0,96}`) rescues realistic bounded lengths (e.g. 1001–65535 on simple atoms), **but** valid XSD patterns such as `.{1,10000000}` or `(a{500}){500}` remain **uncompilable in Go RE2** (`ErrLarge`).
2. **Pathological character-class expansion (`maxRunes`):**
   - Go caps total runes across all character-class nodes in a single expression at `maxRunes = (128 << 20) / 4 = 33,554,432` (`parse.go:121-123`). A single expanded `\i` or `\c` or `\p{C}` class has only a few hundred to ~1,300 interval endpoints, so normal patterns never approach this, but adversarial patterns repeating tens of thousands of distinct complex classes would fail with `ErrLarge`.
3. **Unicode version pinning:**
   - Go's `unicode` package compiles in one fixed Unicode version per Go toolchain (`unicode.Version`, e.g. `"15.0.0"` in Go 1.22.2), whereas XSD 1.0 was published against Unicode 3.1.0. XSD 1.0 Appendix F.1.1 explicitly *encourages* supporting newer Unicode versions, so using Go's `unicode` tables is spec-compliant, though `Cn` and category boundaries differ slightly from Unicode 3.1.0 (and newer Unicode blocks like `GreekandCoptic` renamed older 3.1 names like `Greek` — a table should include the 84 XSD 1.0 names and optionally alias newer Unicode block names).
4. **No expressive-power gap:**
   - Aside from the resource limits above, **no XSD 1.0 regex construct is mathematically untranslatable to RE2**. Every feature in XSD 1.0 Appendix F produces a regular language representable in RE2.

---

## How Existing YANG Tools Handle `pattern`

### 1. `libyang` (`CESNET/libyang`, C, `master`)
- **Engine:** **PCRE2** (`pcre2_compile` / `pcre2_match` in `src/ly_common.c:893-1165`), plus POSIX ERE (`regcomp(..., REG_EXTENDED)` in `src/ly_common.c:674-720`) when a module uses `openconfig-extensions:regexp-posix` or a type uses `openconfig-extensions:posix-pattern` (`src/schema_compile_type.c:680-750`, `src/plugins_exts/openconfig.c:34-155`).
- **XSD-to-PCRE2 translation (`ly_pat_compile_xmlschema` in `src/ly_common.c:893-1018`):**
  - Anchors using PCRE2 compile/match flags `PCRE2_UTF | PCRE2_UCP | PCRE2_DOLLAR_ENDONLY | PCRE2_NO_AUTO_CAPTURE | PCRE2_ANCHORED | PCRE2_ENDANCHORED` (falling back to appending `$` on PCRE2 < 10.30).
  - Escapes unescaped `^` and `$` outside `[...]` to `\^` and `\$`.
  - Rejects unescaped `]` outside `[...]` (which PCRE2 would otherwise accept literally).
  - Translates `\p{Is<Block>}` via a hardcoded 84-entry table `ublock2urange` (`ly_pat_compile_xmlschema_chblocks_xmlschema2perl`, `src/ly_common.c:731-881`), stripping outer `[` `]` when already inside `[...]`.
  - Handles `modifier invert-match` via a `lysc_pattern.inverted` bitfield evaluated outside PCRE2 (`src/plugins_types.c:431`).
  - Reuses the same `ly_pat_match` for YANG 1.1 XPath `re-match()` (`src/xpath.c`).
- **Known gaps / bugs in `libyang`'s translation:**
  - **Does NOT translate `\P{Is...}`** (only searches for `\\p{Is`, `src/ly_common.c:827`).
  - **Does NOT translate character-class subtraction** `[a-z-[d-f]]` (passed raw to PCRE2).
  - **Does NOT translate `\i`, `\I`, `\c`, `\C`** (rejected by PCRE2).
  - **Relies on PCRE2 `PCRE2_UCP` semantics** for `\w` (includes `_`, omits `\p{M}`/`\p{S}`), `\s` (matches Unicode whitespace, not just `[#x20\t\n\r]`), and `.` (matches `\r` under default LF newline mode).
  - `ublock2urange` currently defines `Specials` as `"[\\x{FEFF}|\\x{FFF0}-\\x{FFFD}]"` (`src/ly_common.c:817`), which includes a literal `|` inside `[...]`.

### 2. `pyang` (`mbj4668/pyang`, Python, `master`)
- **Engine:** Delegates directly to **`libxml2`'s native XSD validator via `lxml.etree.XMLSchema`** (`XSDPattern` in `pyang/types.py:599-665`).
- **How it works:** Constructs a minimal in-memory XSD schema document with `<xs:pattern value="..."/>`, compiles it with `lxml.etree.XMLSchema(etree=...)` (catching `XMLSchemaParseError` → `PATTERN_ERROR`), and validates values by setting element text and calling `self.schema.validate(self._avalue) is not self.invert_match`.
- **History / takeaway:** In June 2020, PR #635 briefly replaced `lxml` XSD validation with Python's `re` module; it immediately broke standard models using `\p{IsBasicLatin}` (Issue #645) and was reverted days later (PR #649), with maintainer Martin Björklund stating: *"we MUST use xsd regexp engine. We cannot use builtin re."*
- **Fidelity:** Highest XSD 1.0 conformance among major tools (native XSD 1.0 engine, handles blocks, subtraction, `\i`/`\c`, `invert-match`), at the cost of a C (`libxml2`) dependency and XML DOM wrapper overhead.

### 3. `openconfig/goyang` (Go, `master`)
- **Engine:** **None for XSD `pattern`**; Go `regexp/syntax` (`syntax.POSIX`) only for `openconfig-extensions:posix-pattern`.
- **How it works (`pkg/yang/types.go:363-404`, `pkg/yang/yangtype.go:251-252`):**
  - Explicitly skips checking or compiling standard `pattern` statements — source comment at `pkg/yang/types.go:373`: *"These patterns are not checked because there is no support for W3C regexes by Go."* It only copies raw pattern strings into `YangType.Pattern []string`.
  - **Drops `modifier invert-match` during type resolution:** `Pattern.Modifier` is parsed in the AST (`pkg/yang/yang.go:1060`), but `YangType.Pattern` flattens patterns to `[]string`, losing the modifier (tracked in open issue #271).
  - Parses `openconfig-extensions:posix-pattern` separately, validates them with `syntax.Parse(p, syntax.POSIX)`, and stores them in `YangType.POSIXPattern []string`.

### 4. Local `/home/mava/projects/yang-parser` (Go)
- **Engine:** Go's `regexp.Compile` (`parse/arg.go:98-100, 410-440`).
- **How it works:**
  - Performs a single literal string replacement: `\p{IsBasicLatin}` → `[\x{0000}-\x{007F}]` (`patternReplacements` map, `parse/arg.go:98-100`).
  - Wraps in `^(` + `s` + `)$` and compiles with `regexp.Compile(s)` (`parse/arg.go:420-431`).
  - Evaluates all base + derived patterns in `ystring.Validate()` (`schema/types.go:726-739`).
- **Gaps:** Does not escape literal `^`/`$` inside patterns, breaks on `[\p{IsBasicLatin}]` (inserts nested `[` `]`), omits the other 83 Unicode blocks, omits `\P{Is...}`, class subtraction, `\i`/`\c`, Unicode `\d`/`\w`, strict `\s`, `.` vs `\r`, `Cn`/`C`, and does not parse `modifier invert-match` (YANG 1.0 only).

### 5. Local `/home/mava/projects/libyang-rust` and `/home/mava/projects/libyang-python`
- **No independent pattern handling.** Both are thin demo/driver scripts (`libyang-rust/src/main.rs` using crate `yang3 = "0.17"`; `libyang-python/main.py` using Python `libyang` bindings alongside packaged `libyang3` 3.13.5 `.deb` files) that delegate all YANG schema loading, pattern compilation, and validation to C `libyang`.

---

## Recommendation

**Build a small, pure-Go XSD 1.0 regex parser + rune-interval translator (`xsd2re2`) targeting Go's `regexp` (`RE2`), keeping the original XSD expression and `invert-match` flag on the compiled pattern type.**

**Justification:**
1. **Exact semantics with zero CGO dependencies:** Because XSD 1.0 regexes are strictly regular languages, a ~400–600 LOC recursive-descent XSD parser + rune-interval set-algebra emitter achieves **exact XSD 1.0 Appendix F semantics** on Go's linear-time, ReDoS-proof `regexp` engine — covering anchoring, literal `^`/`$`, `.`, all 84 Unicode blocks (`\p{Is...}` and `\P{Is...}`), `Cn`/`C` (excluding `Cs`), arbitrarily nested character-class subtraction `[a-z-[d-f]]`, XML 1.0 `\i`/`\c`, and Unicode `\d`/`\w`/`\s` — surpassing even `libyang`'s PCRE2 translator.
2. **Handle RE2's `{n,m} > 1000` limit cleanly:** Factor bounded repeats with `min` or `max > 1000` into `<= 1000` chunks up to a safe NFA budget, and return a clear, structured compile/diagnostic error if a pattern genuinely exceeds RE2's `maxSize` limit (which is vanishingly rare in real YANG models; YANG `length` handles large length bounds separately).
3. **Keep `modifier invert-match` and dialect handling outside the regex:** Store `{Raw string, Inverted bool, Dialect PatternDialect, Compiled *regexp.Regexp}` on the compiled schema pattern, evaluating `re.MatchString(s) != p.Inverted` for every pattern (ANDed across base and derived types). Supporting an opt-in POSIX ERE mode (`regexp.CompilePOSIX` or unanchored RE2) for `openconfig-extensions:regexp-posix` / `posix-pattern` — plus an optional vendor-leniency toggle for common real-world authoring mistakes like `^...$` or `\/` — fits naturally alongside the strict XSD 1.0 default without polluting strict mode.

---

## Verification Notes / Gaps

- **Go stdlib version:** Verified directly against the locally installed **Go 1.22.2** source (`/usr/lib/go-1.22/src/regexp/syntax/` and `/usr/lib/go-1.22/src/unicode/tables.go`, Unicode `15.0.0`). Go 1.23+ stdlib source was not inspected; newer Go toolchains update `unicode.Version`, though RE2's syntax rules and limits (`1000` repeat cap, `unicode.Categories` / `unicode.Scripts` lookup) are long-standing RE2 design invariants.
- **`pyang` XML template & `libxml2` internals:** `WebFetch` stripped raw XML tags inside `XSDPattern.SCHEMA` and `XSDPattern.AVALUE` in `pyang/types.py:599-625`, though the surrounding `lxml.etree.XMLSchema` compilation and validation code was read directly from raw GitHub source. `libxml2`'s internal C XSD regex engine (`xmlregexp.c`) was not audited for edge-case deviations from XSD 1.0 Appendix F.
- **Local `libyang` 3.13.5 binaries vs `master`:** Upstream `CESNET/libyang` `master` source was read directly on GitHub; the packaged `libyang3_3.13.5-2_amd64.deb` binary in `/home/mava/projects/libyang-python` was not disassembled to verify which 2026 `master` commits (e.g., `openconfig-extensions` support and Unicode block fixes #2507/#2510) are present in 3.13.5.

---

## Sources

- **RFC 7950** (*The YANG 1.1 Data Modeling Language*, §§9.4, 9.4.5, 9.4.6, 10.2.1, 18.1): https://www.rfc-editor.org/rfc/rfc7950.txt
- **W3C XML Schema Part 2: Datatypes Second Edition (XSD 1.0, `REC-xmlschema-2-20041028`, Appendix F & H)**: https://www.w3.org/TR/xmlschema-2/
- **W3C XML Schema 1.1 Part 2: Datatypes (Appendix G, for XSD 1.0 vs 1.1 comparison)**: https://www.w3.org/TR/xmlschema11-2/
- **W3C XML 1.0 Second Edition (`REC-xml-20001006`, Productions `[2]`, `[4]`, `[84]–[89]`)**: https://www.w3.org/TR/2000/REC-xml-20001006
- **Go 1.22.2 Standard Library (`regexp`, `regexp/syntax`, `unicode`)**:
  - `/usr/lib/go-1.22/src/regexp/regexp.go`
  - `/usr/lib/go-1.22/src/regexp/syntax/doc.go`
  - `/usr/lib/go-1.22/src/regexp/syntax/parse.go`
  - `/usr/lib/go-1.22/src/regexp/syntax/perl_groups.go`
  - `/usr/lib/go-1.22/src/unicode/tables.go`
- **`CESNET/libyang` (`master`)**:
  - `src/ly_common.c`: https://raw.githubusercontent.com/CESNET/libyang/master/src/ly_common.c
  - `src/schema_compile_type.c`: https://raw.githubusercontent.com/CESNET/libyang/master/src/schema_compile_type.c
  - `src/plugins_types.c`: https://raw.githubusercontent.com/CESNET/libyang/master/src/plugins_types.c
  - `src/plugins_types/string.c`: https://raw.githubusercontent.com/CESNET/libyang/master/src/plugins_types/string.c
  - `src/plugins_exts/openconfig.c`: https://raw.githubusercontent.com/CESNET/libyang/master/src/plugins_exts/openconfig.c
  - `src/parser_yang.c`: https://github.com/CESNET/libyang/blob/master/src/parser_yang.c
  - `src/tree_schema.h`: https://github.com/CESNET/libyang/blob/master/src/tree_schema.h
  - Issues [#2493](https://github.com/CESNET/libyang/issues/2493), [#2507](https://github.com/CESNET/libyang/issues/2507), [#2510](https://github.com/CESNET/libyang/issues/2510)
- **`mbj4668/pyang` (`master`)**:
  - `pyang/types.py`: https://raw.githubusercontent.com/mbj4668/pyang/master/pyang/types.py
  - `pyang/statements.py`: https://github.com/mbj4668/pyang/blob/master/pyang/statements.py
  - Issue [#645](https://github.com/mbj4668/pyang/issues/645) & PR [#635](https://github.com/mbj4668/pyang/pull/635) / [#649](https://github.com/mbj4668/pyang/pull/649)
- **`openconfig/goyang` (`master`)**:
  - `pkg/yang/types.go`: https://raw.githubusercontent.com/openconfig/goyang/master/pkg/yang/types.go
  - `pkg/yang/yangtype.go`: https://raw.githubusercontent.com/openconfig/goyang/master/pkg/yang/yangtype.go
  - `pkg/yang/yang.go`: https://raw.githubusercontent.com/openconfig/goyang/master/pkg/yang/yang.go
  - Issue [#271](https://github.com/openconfig/goyang/issues/271)
- **Local Repositories**:
  - `/home/mava/projects/yang-parser/parse/arg.go`
  - `/home/mava/projects/yang-parser/compile/compile.go`
  - `/home/mava/projects/yang-parser/schema/types.go`
  - `/home/mava/projects/libyang-rust/src/main.rs` & `/home/mava/projects/libyang-rust/Cargo.toml`
  - `/home/mava/projects/libyang-python/main.py`
