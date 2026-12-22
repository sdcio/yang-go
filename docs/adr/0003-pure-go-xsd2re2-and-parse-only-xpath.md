# Pure-Go `xsd2re2` Pattern Translation and Parse-Only XPath

We translate YANG `pattern` statements eagerly at compile time via an internal pure-Go XSD 1.0-to-RE2 translator (`internal/xsd2re2`) targeting Go's `regexp`, and parse `when`/`must` expressions into an immutable, namespace-bound XPath 1.0 AST (`xpath` subpackage) without static step validation or runtime evaluation. This keeps `yang-go` pure Go with zero CGO dependencies, guarantees linear-time regex matching via RE2, surfaces all pattern and expression diagnostics at compile time, and respects the library boundary where runtime instance-data validation and XPath evaluation live in downstream callers (`data-server`).

## Considered Options

- **CGO binding to `libpcre2` / `libxml2` / `libyang`**: violates the pure-Go, no-CGO constraint and complicates cross-compilation and deployment.
- **Custom XSD regex engine in Go**: high maintenance cost and ReDoS risk for marginal benefit, since every XSD 1.0 pattern translates to RE2 except counted repeats exceeding RE2's compile limits.
- **Bundled XPath evaluator**: pulls instance-data representation into a schema compiler and duplicates `data-server`'s responsibility.

## Consequences

- Untranslatable patterns (e.g. huge counted repeats or non-XSD vendor regexes) fail in `Strict` mode; in `Tolerant` mode, `PatternLenient` retries after stripping `^`/`$` and unescaping `\/`, and marks still-untranslatable patterns inactive with a warning. `Tolerant` also takes `^` and `$` at the ends of a valid pattern as anchors, with a warning, although XSD takes them literally: vendor and OpenConfig models use them that way, and would otherwise reject the values they mean to allow.
- `leafref` paths use a dedicated `LeafrefPath` type rather than the general XPath AST, matching RFC 7950 §9.9.2's tighter grammar and carrying the resolved target directly.
