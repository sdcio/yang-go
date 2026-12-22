# 06: Types and typedefs

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can read the Effective Type of any leaf and also see each typedef level as written, including typedefs from other modules.

**Blocked by:** 03 (Multi-module Schema Sets)

**Status:** ready-for-agent

- [ ] All builtin types are supported; leafref and identityref may be parsed without being resolved yet
- [ ] Range, length, enum, bits, fraction digits and union members are available per level and merged in the Effective Type
- [ ] Range bounds are exact for 64-bit integers and decimal64, and `min`/`max` are resolved
- [ ] Enum values and bit positions are assigned automatically as the RFC describes
- [ ] A derived type that widens its base restriction is an error
- [ ] Typedef names follow lexical scope, across nested nodes, submodules and imports; circular typedefs are errors
- [ ] Leaves and leaf-lists inherit units and defaults from their typedef
- [ ] Fixtures cover `UnknownType` and, under both policies, `TypedefInUnincludedSubmodule`
