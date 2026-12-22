# 21: Performance and final checks

**Spec:** [yang-go v1](../spec.md)

**What to build:** The library meets its performance targets or clearly reports the gap, and v1 is shown to be complete.

**Blocked by:** 19 (Standard models under Strict), 20 (Vendor models under Tolerant)

**Status:** ready-for-agent

- [ ] Benchmarks cover compile time, allocations, live heap, path lookup, child lookup and view iteration
- [ ] SR Linux compiles in under 1 second with under 100 MB of live heap, or the measured gap and its cause are reported for a human decision
- [ ] By default no source statements or intermediate structures stay reachable after compilation
- [ ] Large branches use an index for lookup
- [ ] Concurrent reads of one schema and several views pass under the race detector
- [ ] Every diagnostic code has a fixture under both policies, enforced by a test
- [ ] The public API matches the API document, and golden results are unchanged by the optimisations
