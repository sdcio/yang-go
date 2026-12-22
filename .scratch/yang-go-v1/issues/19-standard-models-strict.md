# 19: Standard models under Strict

**Spec:** [yang-go v1](../spec.md)

**What to build:** Pinned IETF, OpenConfig and RFC 9911 models compile under `Strict` with no errors, and any later change in results is caught.

**Blocked by:** 11 (Deviations), 12 (RPCs, actions and notifications), 14 (Default and require-instance checks), 16 (`when` and `must` expressions), 17 (Extensions and source statements), 18 (First SR Linux run)

**Status:** ready-for-agent

- [ ] The model sets are fetched at pinned revisions
- [ ] The IETF set leaves out drafts and the `ietf-template` module, which are not finished standards; the exclusions are listed with their reasons. IEEE models are not part of this ticket
- [ ] Each set compiles under `Strict` with no error diagnostics; a genuine model error is raised for a human decision and not hidden
- [ ] Golden files record diagnostic codes per module and the structural fingerprint
- [ ] Any added or removed diagnostic or node fails the run, and there is a documented way to update golden files
- [ ] An opt-in comparison with `pyang` checks path, node kind and builtin type; each difference is fixed or explained
