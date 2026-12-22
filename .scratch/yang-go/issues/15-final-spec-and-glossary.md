Type: grilling
Status: resolved
Blocked by: 05, 06, 07, 08, 09, 10, 11, 12, 13, 14

## Question

What is the form of the final specification deliverables, and what must `GLOSSARY.md` cover? Decide: file layout and structure of the final spec (single `docs/spec.md` vs split architecture + Go API docs, and where they live in the repo); whether Go API signatures are written as compilable Go interface/type stubs or prose + code blocks in markdown; the scope of root `GLOSSARY.md` (domain terms only, per `domain-modeling` skill); and whether any ADRs are warranted.

## Answer

Decided by the user:

- **Spec file layout (Q1):** three deliverables at the repo root: `GLOSSARY.md`, `docs/architecture.md`, and `docs/api.md`.
- **Go API format (Q2):** exact Go type, interface, and method signatures in markdown code blocks inside `docs/api.md` — no `.go` stub files inside this map.
- **`GLOSSARY.md` scope (Q3):** strictly domain-only (zero implementation details, per `domain-modeling`), covering **Schema Set**, **Implemented Module**, **Import-Only Module**, **Statement AST**, **Compiled Schema Tree**, **Schema View**, **Data View**, **Feature View**, **Qualified Name**, **Effective Type**, **Leafref Target**, **Reverse Leafref**, **Diagnostic**, **Compile Policy**, and **Extension Instance**, with explicit `_Avoid_` lists.
- **ADRs (Q4):** three concise ADRs under `docs/adr/`:
  1. `0001-compile-once-feature-views.md`
  2. `0002-typed-nodes-and-namespace-keyed-children.md`
  3. `0003-pure-go-xsd2re2-and-parse-only-xpath.md`
