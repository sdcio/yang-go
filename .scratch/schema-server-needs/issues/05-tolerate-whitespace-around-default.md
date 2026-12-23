# Tolerate whitespace around a default

Status: resolved
Blocked by: none

## What

`sonic-asic-sensors.yang` line 27 has the default `"10 "` for an integer. Under `Tolerant`, if a default is invalid but valid without the whitespace around it, use the trimmed value and report a warning. A string type is not affected, because the default is valid there.

## Done when

- The SONiC models compile under `Tolerant`, and the default is `10`.
- `Strict` still gives `InvalidDefault`.

## Comments

- The warning is the new code `DefaultWhitespace`, which only `Tolerant` has. The rules are in architecture §5.
- If the value without the whitespace violates a restriction, it is used too, with both warnings. The ticket left this open.
- Checked with the 144 modules of SONiC 202511, with the IETF RFC modules as a search path. Under `Tolerant` there is a schema, this is the only warning, and the default is `10`. `Strict` reports only `InvalidDefault`. SONiC is not one of the conformance sets.
