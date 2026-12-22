Type: grilling
Status: resolved
Blocked by: 09

## Question

What is the conformance test strategy? Decide: which corpora (YangModels, SR Linux, OpenConfig, Juniper, Arista) run in which mode (`Strict` vs `Tolerant`) and what counts as passing; how expected diagnostics are pinned so drift in either direction fails; whether there is differential testing against an oracle (`pyang`, `libyang`, `goyang`); how corpora are pinned/vendored vs fetched; and negative-test coverage per `DiagnosticCode` (ticket 09) including the RFC 9911 common-types baseline.

## Answer

Decided by the user:

- **Corpus tiers (Q1):** three tiers:
  - Tier 1: small hand-written fixtures, one per RFC clause/errata case (tickets 01, 08, 09), run in default `go test`.
  - Tier 2: YangModels (IETF + OpenConfig standard modules, including RFC 9911 common-types modules) must compile in `Strict` with zero `Error` diagnostics.
  - Tier 3: vendor trees (SR Linux `srl_nokia` set as in `schema-server` testdata, Juniper, Arista when available) must compile in `Tolerant`; their `Strict` failures are inventoried, not required to pass.
- **Pass criteria and drift (Q2):** "Pass" means a non-nil schema plus the exact expected diagnostic profile. Each Tier 2/3 corpus set has committed golden snapshots: per-module diagnostic codes (severity + code, no message text) and a structural fingerprint (sorted RFC 7951 data paths with node kind and builtin type). CI fails on drift in either direction — a new error or a golden error that disappears.
- **Differential oracle (Q3):** an opt-in harness (build-tagged `conformance`, not default `go test`) compares Tier 2 node sets — `(DataPath, kind, builtin kind)` — against `pyang` output. No `libyang` (CGO/native dependency) and no `goyang` (known fork bugs, ticket 03). Goldens remain the default gate so `go test ./...` stays pure-Go and self-contained.
- **Corpus pinning (Q4):** Tier 2/3 corpora are external, pinned by explicit commit/revision recorded in the repo (YangModels commit SHA; SR Linux model version), fetched by a dedicated conformance script — never vendored wholesale into this repo. Only Tier 1 fixtures and goldens are committed.
- **Negative coverage (Q5):** every `DiagnosticCode` in ticket 09's table has at least one Tier 1 fixture asserting its severity in both `Strict` and `Tolerant`, driven from the errata/rule list (tickets 01, 09).
