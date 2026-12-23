# yang-go

A compiler for YANG 1.0 (RFC 6020) and YANG 1.1 (RFC 7950) schemas in pure Go. It turns a set of modules into an immutable tree that you can navigate and share between goroutines without locks.

- Typed nodes, looked up by namespace and name or by RFC 7951 path, with and without `choice` and `case`
- Resolved types, identities and leafrefs, including which leaves refer to a leaf
- Features evaluated in views of one schema, without compiling again
- `when` and `must` as parsed XPath expressions, and patterns translated from XSD to Go regular expressions
- Every problem reported with a stable code and its place in the source; the library writes no logs
- No CGO and no dependencies

It does not validate instance data, evaluate XPath, or read YIN. [Architecture §1](docs/architecture.md#1-scope-and-constraints) has the full scope.

There is no release yet, and the API can still change.

## Usage

yang-go needs Go 1.23 or newer.

```bash
go get github.com/sdcio/yang-go@main
```

```go
set, err := yang.DiscoverSchemaSet(os.DirFS("models"), yang.ConformanceImplemented)
if err != nil {
	return err
}
schema, diags := yang.Compile(set, yang.CompileOptions{
	Policy: yang.CompilePolicy{Mode: yang.PolicyTolerant},
})
for _, d := range diags {
	fmt.Printf("%s:%d: %s: %s\n", d.Location.File, d.Location.Line, d.Code, d.Message)
}
if schema == nil {
	return errors.New("the models have errors")
}
node, err := schema.FindDataPath("/example:system/hostname")
```

[example_test.go](yang/example_test.go) is a complete program.

### Strict and Tolerant

`PolicyStrict`, the default, follows the RFCs. `PolicyTolerant` is meant for vendor models: it accepts a [fixed list of known quirks](docs/architecture.md#tolerant-preset-rule-table-error-in-strict-warning-in-tolerant) and reports each as a warning. The severity of single codes can be changed with `CompilePolicy.Overrides`.

### Implemented and import-only modules

A device implements some modules and only uses definitions of others. Only implemented modules add nodes to the tree. `DiscoverSchemaSet` gives all modules the same conformance, which you can change in `SchemaSet.Modules` before compiling. Modules that are only imported need not be listed, if `SchemaSet.SearchPaths` names the directories that have them.

## Documentation

- [API](docs/api.md)
- [Architecture](docs/architecture.md), with the rules behind each diagnostic
- [Glossary](GLOSSARY.md)
- [Decision records](docs/adr)

## Development

```bash
go test ./...
```

The conformance run compiles pinned IETF, OpenConfig, SR Linux, SR OS, Juniper and Arista models and compares the results with recorded ones. It downloads the models first. [Architecture §7](docs/architecture.md#7-conformance-test-strategy) explains how to look into a difference.

```bash
scripts/fetch-models.sh
go test -tags conformance ./internal/conformance
```

## License

[Apache License 2.0](LICENSE)
