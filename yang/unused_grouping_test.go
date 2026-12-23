// Copyright 2026 Nokia
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package yang_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// checkBoth compiles s under both policies and expects exactly the given
// findings: errors under Strict, and under Tolerant warnings if there is a
// schema. It returns the Tolerant schema.
func (s *fileSet) checkBoth(t *testing.T, strict, tolerant []string, valid bool) *yang.Schema {
	t.Helper()
	var result *yang.Schema
	for modeName, mode := range policyModes {
		want, wantSchema := strict, len(strict) == 0
		if mode == yang.PolicyTolerant {
			want, wantSchema = tolerant, valid
		}
		schema, diags := s.compile(mode)
		var got []string
		for _, d := range diags {
			got = append(got, located(d))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: findings = %q, want %q", modeName, got, want)
		}
		if (schema != nil) != wantSchema {
			t.Fatalf("%s: schema = %v, want %v; diagnostics = %+v", modeName, schema != nil, wantSchema, diags)
		}
		if mode == yang.PolicyTolerant {
			result = schema
		}
	}
	return result
}

// badKey is a list whose key names a leaf beside it.
const badKey = `
list l { key "name"; leaf code { type string; } } leaf name { type string; }`

const (
	keyError   = "unknown_child_name key 3:14"
	keyWarning = "fault_in_unused_grouping key 3:14"
)

func TestBadKeyInUnusedGrouping(t *testing.T) {
	for name, tt := range map[string]struct {
		body   string
		unused bool
	}{
		"nothing uses it":                {`container c;`, true},
		"an unused grouping uses it":     {`grouping h { uses g; } container c;`, true},
		"a chain of unused ones uses it": {`grouping h { uses g; } grouping i { container d { uses h; } } container c;`, true},
		"an augment without a target":    {`augment /m:gone { uses g; } container c;`, true},

		"a container uses it":      {`container c { uses g; }`, false},
		"a used grouping uses it":  {`grouping h { uses g; } container c { uses h; }`, false},
		"used and unused ones":     {`grouping h { uses g; } grouping i { uses g; } container c { uses i; }`, false},
		"an augment uses it":       {`container c; augment /m:c { uses g; }`, false},
		"a uses with an augment":   {`grouping h { container d; } container c { uses h { augment d { uses g; } } }`, false},
		"an rpc uses it":           {`rpc r { input { uses g; } } container c;`, false},
		"a notification uses it":   {`notification n { uses g; } container c;`, false},
		"a node that is not there": {`container d { uses g; } container c; deviation /m:d { deviate not-supported; }`, false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				set := newSet().implement("m.yang", module("m", version, `grouping g {`+badKey+` } `+tt.body))
				for modeName, mode := range policyModes {
					want, other, severity := keyError, keyWarning, yang.SeverityError
					if mode == yang.PolicyTolerant && tt.unused {
						want, other, severity = keyWarning, keyError, yang.SeverityWarning
					}
					schema, diags := set.compile(mode)
					found := 0
					for _, d := range diags {
						switch finding(d) {
						case other:
							t.Errorf("%s/%s: %s, want %s", version, modeName, other, want)
						case want:
							found++
							if d.Severity != severity {
								t.Errorf("%s/%s: severity = %v, want %v", version, modeName, d.Severity, severity)
							}
						}
					}
					// Strict removes the node that is not supported, and with it the list.
					removed := mode == yang.PolicyStrict && strings.Contains(tt.body, "not-supported")
					if found != 1 && !removed {
						t.Errorf("%s/%s: diagnostics = %+v, want %s once", version, modeName, diags, want)
					}
					if mode == yang.PolicyTolerant && (schema != nil) != tt.unused {
						t.Errorf("%s: schema = %v; %+v", version, schema != nil, diags)
					}
				}
			}
		})
	}
}

// The nodes of an import-only module do not become part of the schema, and
// neither do the groupings that only they use. The order of the set does not
// matter.
func TestGroupingUsedByImportOnlyModule(t *testing.T) {
	library := module("n", "1.1", `grouping g {`+badKey+` } container c { uses g; }`)
	for name, tt := range map[string]struct {
		body             string
		strict, tolerant string
		valid            bool
	}{
		"import-only alone":  {`import n { prefix n; }`, keyError, keyWarning, true},
		"and an implemented": {`import n { prefix n; } uses n:g;`, keyError, keyError, false},
	} {
		t.Run(name, func(t *testing.T) {
			user := module("m", "1.1", tt.body)
			newSet().implement("m.yang", user).importOnly("n.yang", library).
				checkBoth(t, []string{"n.yang " + tt.strict}, []string{"n.yang " + tt.tolerant}, tt.valid)
			newSet().importOnly("n.yang", library).implement("m.yang", user).
				checkBoth(t, []string{"n.yang " + tt.strict}, []string{"n.yang " + tt.tolerant}, tt.valid)
		})
	}
	// A fault outside a grouping stays, and so does one in a type, which is found once.
	newSet().importOnly("n.yang", module("n", "1.1", strings.TrimSpace(badKey))).
		checkErrors(t, "n.yang unknown_child_name key 2:14")
	const typeFault = `grouping g { leaf a { type t; } } container c { uses g; }`
	newSet().importOnly("n.yang", module("n", "1.1", typeFault)).implement("m.yang", module("m", "1.1", `import n { prefix n; } uses n:g;`)).
		checkErrors(t, "n.yang unknown_type type 2:28")
	newSet().importOnly("n.yang", module("n", "1.1", typeFault)).
		checkBoth(t, []string{"n.yang unknown_type type 2:28"}, []string{"n.yang fault_in_unused_grouping type 2:28"}, true)
}

// Whatever is wrong only with the content of an unused grouping is tolerated in
// the same way.
func TestOtherFaultsInUnusedGroupings(t *testing.T) {
	const tolerated = "m.yang fault_in_unused_grouping "
	for body, at := range map[string][2]string{
		`grouping g { leaf a { type t; } }`:                                                          {"unknown_type", "type 2:28"},
		`grouping g { uses h; }`:                                                                     {"unknown_grouping", "uses 2:19"},
		`grouping g { leaf a { type string; } leaf a { type string; } }`:                             {"duplicate_child_name", "leaf 2:38"},
		`grouping g { leaf a { type int8; default x; } }`:                                            {"invalid_default", "default 2:42"},
		`grouping g { leaf a { type identityref { base b; } } }`:                                     {"unknown_identity", "base 2:47"},
		`grouping g { leaf a { if-feature f; type string; } }`:                                       {"unknown_feature", "if-feature 2:34"},
		`grouping g { choice c { default a; case b; } }`:                                             {"unknown_child_name", "default 2:33"},
		`grouping g { leaf a { type string; default x; mandatory true; } }`:                          {"syntax_error", "default 2:36"},
		`grouping g { uses h { refine b { config true; } } } grouping h { leaf a { type string; } }`: {"unknown_child_name", "refine 2:30"},
		`grouping g { container c { leaf a { type leafref { path "../a"; } } } }`:                    {"leafref_cycle", "path 2:57"},
		`grouping g { container c { must "!"; } }`:                                                   {"syntax_error", "must 2:34"},
	} {
		t.Run(body, func(t *testing.T) {
			schema := newSet().implement("m.yang", module("m", "1.1", body+"\nleaf kept { type string; }")).
				checkBoth(t, []string{"m.yang " + at[0] + " " + at[1]}, []string{tolerated + at[1]}, true)
			mustFind(t, schema, "/m:kept")
		})
	}
	// In YANG 1 a key cannot be empty.
	newSet().implement("m.yang", module("m", "1", `grouping g { list l { key a; leaf a { type empty; } } }`)).
		checkBoth(t, []string{"m.yang syntax_error key 2:27"}, []string{tolerated + "key 2:27"}, true)
	const placed = `grouping g { list l { leaf k { type string; } container c { action a; } } }`
	newSet().implement("m.yang", module("m", "1.1", placed)).
		checkBoth(t, []string{"m.yang syntax_error action 2:61"}, []string{tolerated + "action 2:61"}, true)
	// Whoever uses a grouping can complete it.
	newSet().implement("m.yang", module("m", "1.1", `grouping a { list l { key k; leaf x { type string; } } }
grouping b { uses a { augment l { leaf k { type string; } } } }`)).mustCompile(t)
	// Definitions and the grammar are checked before anything uses them.
	for body, want := range map[string]string{
		`grouping g { leaf a; }`: "syntax_error leaf 2:14",
		`grouping g { typedef t { type gone; } leaf a { type string; } }`: "unknown_type type 2:31",
		`grouping g { uses g; }`:  "syntax_error uses 2:19",
		`grouping g; grouping g;`: "syntax_error grouping 2:22",
	} {
		newSet().implement("m.yang", module("m", "1.1", body)).checkErrors(t, "m.yang "+want)
	}
}

// Known fault in Arista EOS: the key names a leaf beside the list. Nothing uses
// the grouping, and the module has an augment.
func TestUsesChainOfFaultInUnusedGrouping(t *testing.T) {
	set := newSet().implement("m.yang", module("m", "1", `grouping rcf-config {
leaf code { type string; }
}
grouping rcf-config-dir {
list config { key "name"; uses rcf-config; }
leaf name { type string; }
}
grouping outer { uses rcf-config-dir; }
augment "/m:c" { leaf x { type string; } }
container c;`))
	schema := set.checkBoth(t, []string{"m.yang unknown_child_name key 6:19"}, []string{"m.yang fault_in_unused_grouping key 6:19"}, true)
	mustFind(t, schema, "/m:c/x")
	for name, mode := range policyModes {
		if _, diags := set.compile(mode); lines(diags[0].UsesChain) != "m.yang:9" {
			t.Errorf("%s: UsesChain = %+v, want the uses statement", name, diags[0].UsesChain)
		}
	}
}

// The message keeps what the code no longer tells.
func TestMessageOfFaultInUnusedGrouping(t *testing.T) {
	set := oneModule("1.1", `grouping g {`+badKey+` }`)
	_, strict := set.compile(yang.PolicyStrict)
	_, tolerant := set.compile(yang.PolicyTolerant)
	if len(strict) != 1 || len(tolerant) != 1 {
		t.Fatalf("diagnostics = %+v and %+v, want one each", strict, tolerant)
	}
	for _, part := range []string{strict[0].Message, "unknown_child_name"} {
		if !strings.Contains(tolerant[0].Message, part) {
			t.Errorf("message = %q, want it to contain %q", tolerant[0].Message, part)
		}
	}
}
