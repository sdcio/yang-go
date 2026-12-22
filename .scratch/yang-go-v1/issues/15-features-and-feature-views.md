# 15: Features and Feature Views

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller compiles once and creates a Feature View for each device's set of enabled features.

**Blocked by:** 08 (Identities), 10 (Augments)

**Status:** resolved

- [x] `if-feature` expressions are parsed for both YANG versions and exposed as a boolean AST with the original text
- [x] Without a view, nothing is hidden
- [x] A view filters nodes, enums, bits and identities, and hides the subtree of a hidden node
- [x] Conditions on `uses` and `augment` apply to the nodes they create, and those that a `refine` adds (recorded by ticket 09) to its target
- [x] Features that depend on other features are evaluated correctly; circular dependencies are errors
- [x] A view with every feature enabled hides nodes marked `not` that feature
- [x] View lookups without a parent start at the top level
- [x] Creating a view does not change the schema, and several views can be used at once
