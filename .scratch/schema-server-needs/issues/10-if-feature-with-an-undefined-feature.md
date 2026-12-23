# If-feature with an undefined feature

Status: resolved
Blocked by: none

## What

`ipi-bgnos-update-notifications.yang` line 60 in OcNOS SP 7.0.0 has `if-feature feature-list:HAVE_BGNOS_CUSTOM`, but `feature-list` has no such feature. This is `UnknownFeature` under both policies, and there is no schema.

Under `Tolerant`, report a warning and keep the node. The expression stays available as written.

## Done when

- The OcNOS set of the example in config-server compiles under `Tolerant` with one such warning, and the notification is in the schema.
- `Strict` still gives `UnknownFeature`.
- It works for everything that can have an `if-feature`, in both YANG versions.
- A view has a defined meaning for such a condition.

## Comments

- The warning is the new code `IfFeatureUndefined`, which only `Tolerant` has. `UnknownFeature` stays a code that no override can lower. The rules are in architecture §4.4 and §5.
- In a view the feature is not enabled, whatever the `FeatureSet` says. So `not HAVE_BGNOS_CUSTOM` would be true.
- `FeatureRef` names the module that lacks the feature. The module does not list it.
- In a YANG 1.0 file, a feature of a submodule that the file does not include stays `UnknownFeature`. It is defined, so this is another fault, and no known model has it.
- In an unused grouping this is now `IfFeatureUndefined` instead of `FaultInUnusedGrouping`, like every code that `Tolerant` accepts anyway.
- Checked with that set. `Strict` does not get as far as this `if-feature`: it stops at the imports of missing revisions, also that of `feature-list`.
