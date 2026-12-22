# 04: Full YANG 1.0 and 1.1 grammar

**Spec:** [yang-go v1](../spec.md)

**What to build:** Every statement in RFC 6020 and RFC 7950 is parsed and checked against the grammar of the version its module declares. Statements whose meaning is added by later tickets are accepted and kept, not rejected.

**Blocked by:** 01 (First module, end to end)

**Status:** ready-for-agent

- [ ] Quoting, string concatenation, indentation trimming, comments and escapes follow each version's rules
- [ ] Substatement names, cardinality and argument syntax are checked per version
- [ ] The verified errata listed in the decision map that affect parsing have fixtures
- [ ] A prefixed extension statement is accepted wherever the RFC allows it
- [ ] Fixtures under both policies cover `Yang10UnknownStringEscape`, `CanonicalStatementOrder` and `RevisionStatementOrder`
- [ ] If a grammar violation needs a new diagnostic code, it is added to the architecture and API documents
