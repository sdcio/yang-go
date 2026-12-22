# 17: Extensions and source statements

**Spec:** [yang-go v1](../spec.md)

**What to build:** A caller can read vendor extensions wherever they were used, and can ask to keep the original source statements.

**Blocked by:** 15 (Features and Feature Views)

**Status:** ready-for-agent

- [ ] Extension definitions are listed on their module
- [ ] Extension uses on nodes, modules, types, identities and features keep their definition, argument, substatements and location
- [ ] An undefined extension, or a missing or unexpected argument, is reported; the undefined case is tolerated under `Tolerant`. Add the codes to the architecture and API documents
- [ ] `sx:structure`, `rc:yang-data` and `md:annotation` are kept as plain extensions and add no nodes
- [ ] Extensions inside a grouping appear on its expanded nodes
- [ ] With retention on, each node returns its source statement; by default it returns nothing
