# 04: Full YANG 1.0 and 1.1 grammar

**Spec:** [yang-go v1](../spec.md)

**What to build:** Every statement in RFC 6020 and RFC 7950 is parsed and checked against the grammar of the version its module declares. Statements whose meaning is added by later tickets are accepted and kept, not rejected.

**Blocked by:** 01 (First module, end to end)

**Status:** ready-for-agent

- [x] Quoting, string concatenation, indentation trimming, comments and escapes follow each version's rules
- [x] Substatement names, cardinality and argument syntax are checked per version
- [x] The verified errata listed in the decision map that affect parsing have fixtures
- [x] A prefixed extension statement is accepted wherever the RFC allows it
- [x] Fixtures under both policies cover `Yang10UnknownStringEscape`, `CanonicalStatementOrder` and `RevisionStatementOrder`
- [x] If a grammar violation needs a new diagnostic code, it is added to the architecture and API documents
