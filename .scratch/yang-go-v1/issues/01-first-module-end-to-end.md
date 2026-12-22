# 01: First module, end to end

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller supplies one small YANG module through an in-memory file system, compiles it, and finds its nodes by path. The module has a header, a container and a leaf of a simple builtin type. If the text has a syntax error, the caller gets no schema and a diagnostic at the exact position. This sets up the Go module (`github.com/sdcio/yang-go`), the public entry point, the diagnostic type, the two policy modes and the test style every later ticket follows.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [x] A module with a container and a leaf compiles, and the leaf is found by its RFC 7951 path
- [x] Found nodes report their name, namespace, module, parent, qualified name and location
- [x] A syntax error returns a nil schema and a `SyntaxError` diagnostic with file, 1-based line and column; columns count Unicode code points
- [x] Both policy modes are accepted; `Strict` is the zero value
- [x] Tests use only the compilation seam and the public API
- [x] The Go module requires Go 1.23 or newer, uses no CGO, and the library writes no logs
