# 23: Prepare publishing

**Spec:** [yang-go v1](../spec.md)

**What to build:** The repository can be pushed to `github.com/sdcio/yang-go`, which a maintainer creates.

**Blocked by:** None (can start immediately)

**Status:** resolved

- [x] Apache-2.0 licence, with "Copyright 2026 Nokia" in every Go file and script
- [x] README
- [x] CI for pull requests and `main`: build, vet, default tests and race detector
- [x] CI weekly and on demand: conformance run with the pyang comparison
- [x] No paths of a maintainer's machine in the current files

**Decided:**

- The git history is kept as it is, because it explains decisions. Older versions of the files still have the paths.
- No version tag for now. `v1.0.0` waits until `schema-server` runs on the library, because nobody has used the API yet.
- The `schema-server` migration is a separate effort. Its spec goes into that repository and starts from [ticket 14 of the decision map](../../yang-go/issues/14-migration-from-goyang.md).

## Comments

- The workflows have not run on GitHub yet. Their commands were run locally.
