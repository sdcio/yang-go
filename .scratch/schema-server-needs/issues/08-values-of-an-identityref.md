# Values of an identityref

Status: resolved
Blocked by: none

## What

schema-server lists all values of an `identityref`. yang-go can only tell whether one identity is derived from another. The caller therefore builds a global index with weak pointers, because a type does not lead to its schema.

Add `Type.Identities()`, which returns the identities that are derived from every base of the type (RFC 7950 §9.10.2).

## Done when

- It returns identities derived directly and through others, but no base itself.
- It covers all modules of the schema: import-only ones, those that nothing imports, and submodules.
- With several bases, it returns only what is derived from all of them.
- Each revision of a module has its own identities, as with `IsDerivedFrom`.
- The order does not depend on the order of the files.
- Several goroutines can call it at once, and the memory for large models does not grow noticeably.

## Comments

- The method is on the type and not on the identity. A list per base would leave it to the caller to combine several bases, and to know that `IdentityBases` is empty at the level of a typedef. `Identities` is right at every level, and for a leafref it has the values of the target.
- There is no method for a single identity. Nobody asked for one without a type.
- The order is by module name, revision and identity name.
- An identity stores only those derived from it directly. Each call collects and sorts the rest, so there is no lazy state. A caller that needs the list often should keep it.
- With several revisions of a module, a name can come more than once.
- Conditions are not evaluated. `View.IsIdentityEnabled` does that.
