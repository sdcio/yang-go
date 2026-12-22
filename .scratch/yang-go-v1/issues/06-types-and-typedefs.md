# 06: Types and typedefs

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can read the Effective Type of any leaf and also see each typedef level as written, including typedefs from other modules.

**Blocked by:** 03 (Multi-module Schema Sets)

**Status:** ready-for-agent

- [x] All builtin types are supported; leafref and identityref may be parsed without being resolved yet
- [x] Range, length, enum, bits, fraction digits and union members are available per level and merged in the Effective Type
- [x] Range bounds are exact for 64-bit integers and decimal64, and `min`/`max` are resolved
- [x] Enum values and bit positions are assigned automatically as the RFC describes
- [x] A derived type that widens its base restriction is an error
- [x] Typedef names follow lexical scope, across nested nodes, submodules and imports; circular typedefs are errors
- [x] Leaves and leaf-lists inherit units and defaults from their typedef
- [x] Fixtures cover `UnknownType` and, under both policies, `TypedefInUnincludedSubmodule`
