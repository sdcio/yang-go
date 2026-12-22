# 21: Performance and final checks

**Spec:** [yang-go v1](../spec.md)

**What to build:** The library meets its performance targets or clearly reports the gap, and v1 is shown to be complete.

**Blocked by:** 19 (Standard models under Strict), 20 (Vendor models under Tolerant)

**Status:** resolved

- [x] Benchmarks cover compile time, allocations, live heap, path lookup, child lookup and view iteration
- [x] SR Linux compiles in under 1 second with under 100 MB of live heap, or the measured gap and its cause are reported for a human decision
- [x] By default no source statements or intermediate structures stay reachable after compilation
- [x] Large branches use an index for lookup
- [x] Concurrent reads of one schema and several views pass under the race detector
- [x] Every diagnostic code has a fixture under both policies, enforced by a test
- [x] The public API matches the API document, and golden results are unchanged by the optimisations

## Comments

Measured on an Intel Xeon E5-1660 v3 with SR Linux v24.3.1, 20 runs each:

| | Result | Target |
|---|---|---|
| Compile time | 224 ms `Strict`, 227 ms `Tolerant` | under 1 s |
| Live heap | 18.2 MB | under 100 MB |
| Allocations | 837,000, 88 MB | |
| Compile time and live heap with the source retained | 258 ms, 35.1 MB | |
| `FindDataPath` | 1.9 µs per node | |
| `DataChild` | 116 ns per node, no allocation | |
| `DataChildren` of a view, whole tree | 107 ns per node | |

- No optimisation was needed, so the golden results did not change.
- `TestAPIDocument` compares the API document with the packages. It found that `Diagnostic.Path` was documented but missing; it is there now.
