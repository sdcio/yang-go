# Deviation without a target

Status: resolved
Blocked by: none

## What

The patch for SR Linux 24.10.1 (`sdcio/srlinux-yang-patch`, branch `v24.10`) has a `deviation` with the step `srl_nokia-netinst:bgp-instance`. The node is there, but `srl_nokia-bgp-evpn` adds it by an augment, so the prefix is wrong. This is `UnknownChildName` under both policies, and there is no schema.

Under `Tolerant`, skip a deviation whose target does not exist and report a warning. The message names the first step that is not found, and says if another module has a node of that name there.

## Done when

- The SR Linux 24.10.1 set of the example in config-server compiles under `Tolerant` with one such warning.
- `Strict` still gives `UnknownChildName`, whatever the overrides.
- Faults of the statement itself, such as a prefix that is not declared, stay errors.
- What needed the skipped deviation is reported on its own.

## Comments

- The warning is the existing code `UnappliedDeviation`. The effect is the same as for a module that is never implemented, and `UnappliedAugment` also has one code for both. The rules are in architecture §5.
- A target in a module that is listed as import-only is a warning too. A deviation *in* such a module stays a `SyntaxError`, because the set is wrong and not the path.
- A deviation of a listed import-only module that has augments of its own was skipped without a diagnostic, also under `Strict`. It is reported now. No conformance set has one.
- The message is the same under both policies, so `Strict` names the step as well.
- The node of the other module is not used instead. That would be a guess, and the deviation could then change a node that the author did not mean.
- Checked with that set: the message names `srl_nokia-bgp-evpn`, and the other warnings are those of before.
