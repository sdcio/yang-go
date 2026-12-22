# 18: First SR Linux run

**Spec:** [yang-go v1](../spec.md)

**What to build:** A maintainer can fetch a pinned SR Linux model set, compile it, and see what fails, how long it takes and how much memory it uses. The point is to find design problems early, so a full pass is not required.

**Blocked by:** 05 (Error recovery and severity overrides), 07 (Patterns), 10 (Augments)

**Status:** ready-for-agent

- [ ] A script fetches the models at a pinned revision; they are not committed
- [ ] The run is opt-in and the default test run needs no network
- [ ] The run never panics, and failures are listed by diagnostic code
- [ ] Each failure is classed as unfinished work, a bug in this library, or a real model quirk
- [ ] A real quirk not covered by the rule table is raised for a human decision, not silently tolerated
- [ ] Compile time, allocations and live heap are measured and recorded with the hardware used
- [ ] If the numbers suggest a performance target is out of reach, the likely cause is recorded as a comment on this ticket
