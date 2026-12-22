# 05: Error recovery and severity overrides

**Spec:** [yang-go v1](../spec.md)

**What to build:** A model author sees all the problems in a set after one run, and a caller can change the severity of an individual code. No input can crash the compiler.

**Blocked by:** 04 (Full YANG 1.0 and 1.1 grammar)

**Status:** ready-for-agent

- [ ] Several independent syntax and grammar errors, in one file and across files, are reported in one run
- [ ] A broken file or subtree does not hide problems elsewhere or cause misleading follow-on errors
- [ ] Diagnostics have the same order on every run, including with parallel parsing
- [ ] Per-code overrides can raise or lower severity
- [ ] Codes for failures where the structure would have to be guessed cannot be lowered below error; the API documentation says so
- [ ] A fuzz test of the compilation seam finds no panic, and any failing input found is kept as a regression fixture
