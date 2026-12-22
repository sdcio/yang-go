# Compile-Once Feature Views Instead of Compile-Time Pruning

We evaluate `if-feature` conditions through lightweight immutable `*View` projections over an unfiltered compiled schema rather than pruning disabled nodes during compilation. Compiling a large vendor schema set (such as SR Linux with 265 features and 967 `if-feature` statements) once and projecting arbitrary device feature sets in microseconds avoids recompiling per device, keeps the compiled tree deeply immutable, and ensures callers with no feature set see the full unfiltered schema (distinct from "all features enabled", which would hide `not <feature>` nodes).

## Considered Options

- **Prune at compile time** (the `libyang` / `pyang` model): requires passing a feature set into `Compile()` and recompiling a full schema per distinct device feature profile.
- **Mutate visibility flags on nodes**: breaks concurrency-safe immutability.

## Consequences

- Each distinct `if-feature` expression is interned once per `*Schema`; a `*View` holds only a pointer to `*Schema` plus an evaluated bitset.
- Same-named siblings under the same `(namespace, local)` key that would only be mutually exclusive via `if-feature` still collide as a compile error, preventing silent ambiguity.
