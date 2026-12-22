Type: research
Status: resolved
Blocked by:

## Question

RFC 7950 §9.4.5 defines `pattern` as XSD 1.0 regular expressions. What are the semantic differences from Go's RE2 (`regexp`), and can a translation layer make RE2 match XSD semantics exactly? Cover implicit full-string anchoring, Unicode block and category names (`\p{IsBasicLatin}`), character-class subtraction (`[a-z-[d-f]]`), `\i` and `\c`, and the `\d` / `\w` definitions. Report which constructs are untranslatable, and how existing YANG tools (libyang, pyang, goyang, yang-parser) handle `pattern`.

## Answer

Full findings, including the construct table and sources, are in [research/02-xsd-regex-vs-re2.md](../research/02-xsd-regex-vs-re2.md).

- RFC 7950 §9.4.5 normatively cites XSD 1.0 Second Edition Appendix F. RE2 cannot match it directly. The differences are implicit full-string anchoring, `.` excluding `\r`, ASCII-only `\d` and `\w` where XSD uses Unicode, `\s` definitions, and missing `\p{Is...}` blocks, `\p{Cn}`, `[a-z-[d-f]]` subtraction, and `\i` and `\c`.
- Every XSD 1.0 construct can be translated exactly into RE2 by parsing XSD syntax and doing rune-interval set algebra. The exception is counted repeats above RE2's compile limits (`{n,m}` above 1000, or NFA size above about 3.35M instructions).
- Recommendation: a small pure-Go translator (`xsd2re2`) that targets `regexp`. Keep `modifier invert-match` and OpenConfig POSIX patterns outside the regex.
- `pyang` delegates to libxml2 (C dependency). libyang translates a partial subset to PCRE2. `openconfig/goyang` skips XSD pattern validation.
