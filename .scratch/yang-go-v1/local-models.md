# Local YANG models

Where the model sets are on this machine (checked 2026-12-22). Treat them all as read-only. These copies are for local runs; tickets 18 to 20 fetch pinned revisions with `scripts/fetch-models.sh`. The SR Linux set here is not a release: compared with v24.3.1, 8 `srl_nokia` files differ and 2 are missing, while `ietf`, `iana` and `openconfig` are the same.

| Models | Releases | `.yang` files | Path |
|---|---|---|---|
| SR Linux | one set (`srl_nokia`, `ietf`, `iana`, `openconfig`) | 469 | `/home/mava/projects/srl-yang` |
| SR OS | 21.5.R1 | 484 | `/home/mava/.cache/sdc-lite/schemas/sros.nokia.sdcio.dev/21.5.R1` |
| SR OS | 23.7 | 538 | `/home/mava/projects/schema-server/lab/common/yang/sros_23.7` |
| SR OS | 23.10 | 543 | `/home/mava/projects/schema-server/lab/common/yang/sros_23.10` |
| SR OS | 25.7.R1 | 546 | `/home/mava/.cache/sdc-lite/schemas/sros.nokia.sdcio.dev/25.7.R1` |
| Arista EOS | 43 releases, 4.20.2F to 4.31.1F, one `EOS-<release>` directory each | 7,965 | `/home/mava/projects/schema-server/lab/common/yang/yang` |
| Arista EOS | 4.32.0F | 724 | `/home/mava/projects/data-server/lab/common/yang/eos-4.32.0f` |
| Arista EOS | 4.33.0F | 753 | `/home/mava/projects/data-server/lab/common/yang/eos-4.33-0f` |
| Juniper | 14.2 to 24.2, one directory per release | 52,341 | `/home/mava/projects/juniper_yang` |
| Standard (IETF, IANA, IEEE) | `standard` tree of YangModels | 705 | `/home/mava/projects/YangModels/yang-main/standard` |

- The 4.32.0F and 4.33.0F directories contain symlinks and also bundle IETF, OpenConfig and sdcio files. The file counts follow symlinks; without them they are 528 and 550.
- The Arista clone also holds two `WIFI-*` directories, which are not EOS and are not counted.
- The two SR OS sets under `.cache` can disappear when that cache is cleared.
- Do not print the git remote URL of the Arista clone; it has contained an access token.

## Known model faults

Faults in the models themselves, found by an earlier throwaway scan of the Juniper, Arista EOS, SR OS and SR Linux files above. yang-go reports all of them as errors under both policies.

| Fault | Count | Example | Code |
|---|---|---|---|
| Nodes with the same name in different cases | 192 in 96 Juniper files (17.2 to 22.4), all in RPCs | `17.3/17.3R1/junos-es/show-security.yang:5356`, `get-firewall-authentication-users-specific`, first at line 5329 | `DuplicateChildName` |
| A choice and a node inside it with the same name | 4 in 4 Juniper files (17.3), all in RPCs | `17.3/17.3R1/junos-es/clear.yang:12064`, leaf `session-id` in the choice at line 12056 | `DuplicateChildName` |
| Two RPCs with the same name in one module | 55 in 21 Juniper files (17.2 and 17.3) | `17.2/17.2R1/junos-es/clear.yang:2358`, `clear-security-log-hpl-information`, first at line 2355 | `DuplicateChildName` |
| A key that names a missing leaf | 6 in 4 Arista files (4.31.1F, 4.32.0F, 4.33.0F), all in groupings | `EOS-4.31.1F/experimental/eos/models/arista-rcf-rcf-open-config.yang:41`, key `name`; the leaf `name` stands beside the list, not in it | `UnknownChildName` |

- The four examples were confirmed in the source files. The counts were not recounted from the models: they are tallies of the scan's saved output.
- The scan looked at one file at a time and expanded only groupings defined in that file, so faults that need several files are not included.
- Compiling `junos-es` of 17.3R1 gives 8 of these errors: 4 RPCs with a name in use (`clear.yang` 2, `request.yang`, `show-security.yang`), 2 choices with a node of the same name (`clear.yang`, `show-r2cp.yang`) and 2 nodes in different cases (`show-security.yang`). `junos` of 24.2R1.17 has none.
- No module in those three EOS releases uses the groupings with the missing key leaves, so these errors appear only because yang-go also checks unused groupings. It reports all 6.

### Reported by yang-go

Found by compiling one release of each vendor as a full set, plus Arista 4.21.0F to 4.23.2F, and confirmed in the source files against the RFC text. They are errors under both policies.

| Fault | Count | Example | Code |
|---|---|---|---|
| An include of a submodule revision that is not shipped | 1 in SR Linux, in each of the 53 releases from v21.3.1 to v26.10.1 | `ietf/ietf-snmp.yang:21` asks for `ietf-snmp-community` at 2014-12-10; the file is at 2015-01-23 | `MissingImport` |
| An import of a module that is not shipped, in order to deviate it | 3 in 3 files of Arista 4.31.1F | `EOS-4.31.1F/release/openconfig/models/not-supported/arista-qos-notsupported-deviations.yang:5`, `openconfig-hercules-qos` | `MissingImport` |
| A leafref path that compares a key with a literal instead of a `current()` path (`path-key-expr` in RFC 6020 §12) | 12 in 6 Arista releases (4.21.0F to 4.21.7M), 2 in each | `EOS-4.21.0F/release/openconfig/models/bgp/arista-bgp-deviations.yang:565` | `SyntaxError` |
| An `if-feature` expression with a space at its end, which `if-feature-expr` in RFC 7950 §14 does not allow | 1 in SR Linux v22.3.2 to v22.6.5, 2 in v25.7.1 to v25.10.3 | v25.10.3 `srl_nokia/models/platform/srl_nokia-platform-tcam.yang:156` | `SyntaxError` |

- Arista 4.31.1F also does not ship `iana-if-type`, `ietf-inet-types`, `ietf-interfaces`, `ietf-netconf`, `ietf-yang-metadata` and `ietf-yang-types`, which its modules import. A Schema Set has to add them from the standard tree as Import-Only Modules.
- Faults that only `Tolerant` accepts: 92 lists without data nodes in Juniper 24.2R1.17 (`junos`, without the `*-with-extensions` copies), 8 augments without nodes in Arista 4.31.1F, and substatements that the grammar does not allow in their kind of `deviate` (`MisplacedDeviateSubstatement`). Of these, 24 are a `type` in `deviate add` or `deviate delete` in 6 Arista releases (4.22.0F to 4.23.1F, 4 in each), such as `EOS-4.22.0F/release/openconfig/models/bgp/arista-bgp-deviations.yang:564`. The other 7, 4 `type` and 3 `mandatory`, are in the `sdcio-deviations` files bundled with Arista 4.33.0F.
- `arista-rpc-netconf` of Arista 4.31.1F augments `edit-config` and `get-config` of `ietf-netconf`. Both augments are `UnappliedAugment` if `ietf-netconf` is an Import-Only Module, so a Schema Set should implement it.
- Also only under `Tolerant`: 3 older revisions of `ietf-datastores` and `ietf-yang-library` in SR Linux up to v24.3.3, if all files are listed as Implemented Modules, and 12 empty augments in v26.10.1.
- Patterns: 446 different ones in SR Linux, SR OS 23.10, Arista (all EOS releases in the clone, and 4.33.0F), Juniper and the standard tree. All are valid XSD. 53 of them, in 948 statements of OpenConfig, SR Linux and SR OS modules, start with `^` or end with `$`, which XSD takes literally. Where the author meant anchors, as in most of them, the pattern rejects the intended values under `Strict`. `Tolerant` takes them as anchors and reports `PatternLenient`. A few patterns also have a `^` or `$` elsewhere, such as `^[+-][0-9]+$|...` in `arista-rpol-deviations`, and still reject intended values.
- Warnings under both policies: 10 patterns with the undefined escape `\*` in the same Juniper 24.2R1.17 set.
- SR OS 25.7.R1 without `nokia-combined` compiles without errors under both policies when only the newest revision of each module is implemented. Its submodules include each other in circles (251 includes in 95 files close one), which YANG 1.1 allows.
