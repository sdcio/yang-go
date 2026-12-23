# Tolerate a bad key in an unused grouping

Status: resolved
Blocked by: none

## What

`arista-rcf-rcf-open-config.yang` lines 41 and 61 in Arista 4.31.1F name a key leaf that is not in the list, in groupings that nothing uses. `goyang` loads it. Under `Tolerant`, report this as a warning if the grouping is not used. A used grouping keeps the error.

## Done when

- The Arista 4.31.1F set of the example in config-server compiles under `Tolerant` without excluding `arista-rcf`.
- `Strict`, and a used grouping under `Tolerant`, still give an error.

## Comments

- The warning is the new code `FaultInUnusedGrouping`, which only `Tolerant` has. `Strict` keeps `UnknownChildName`. The rules are in architecture §5.
- No other error in an unused grouping was tolerated before. The rule now holds for all errors in the content of such a grouping, not only for keys. The grammar, circles of groupings and local typedefs are checked earlier and stay errors.
- A grouping that only unused groupings use is unused. So is one that only import-only modules use, because their nodes are not in the schema.
- Checked with the set of the example in config-server, with its excludes and the patches of `sdcio/arista-yang-patch`: `arista-rcf` gives two warnings, and there is a schema. The conformance set `eos` has `arista-rcf` again.
- After a review: a fault in a file that several modules share is an error if one of them uses the grouping, whichever comes first. A fault that comes from the place where an import-only module uses an unused grouping is a warning too.
