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
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// The tests in this file concern what deviations, leafrefs, features and
// expressions have to do with each other.

func TestLeafrefToUnsupportedNode(t *testing.T) {
	set := deviating("1.1", `container c { leaf a { type int8; } } leaf r { type leafref { path "/c/a"; } }`,
		`deviation /t:c/t:a { deviate not-supported; }`)

	schema, diags := set.compile(yang.PolicyStrict)
	if schema != nil || len(diags) != 1 || located(diags[0]) != "m.yang unresolved_leafref path 2:68" {
		t.Fatalf("Strict: schema = %v, diagnostics = %+v", schema != nil, diags)
	}
	if related := diags[0].Related; len(related) != 1 || related[0].File != "d.yang" || related[0].Line != 3 {
		t.Errorf("Strict: Related = %+v, want the deviate statement", related)
	}

	schema, diags = set.compile(yang.PolicyTolerant)
	if schema == nil || len(diags) != 1 || diags[0].Code != yang.CodeDeviateNotSupportedRetained {
		t.Fatalf("Tolerant: schema = %v, diagnostics = %+v", schema != nil, diags)
	}
	checkTargets(t, schema, map[string]string{"/m:r": "/m:c/a"})
}

func TestDeviatedLeafrefs(t *testing.T) {
	for _, schema := range deviating("1.1",
		`leaf a { type int8; } leaf b { type string; } leaf c { type leafref { path "../a"; } } leaf d { type leafref { path "../c"; } }`, `
leaf a { type string; }
deviation /t:b { deviate replace { type leafref { path "../a"; } } }
deviation /t:c { deviate replace { type leafref { path "../d:a"; } } }`).valid(t) {
		checkTargets(t, schema, map[string]string{"/m:b": "/m:a", "/m:c": "/d:a", "/m:d": "/m:c"})
		if got := referrers(t, schema, "/m:a"); got != "/m:b" {
			t.Errorf("ReferencedBy() of m:a = %q, want /m:b", got)
		}
		if got := schemaLeafType(t, schema, "/m:d").Effective().BuiltinKind(); got != yang.BuiltinString {
			t.Errorf("Effective Type of d = %v, want that of the leaf in the deviating module", got)
		}
	}
}

func TestDeviatedMustExpressions(t *testing.T) {
	for _, schema := range deviating("1.1",
		`grouping g { container c { must "a"; must "b"; leaf a { type string; } leaf b { type string; } } } uses g; container o { uses g; } rpc r;`, `
deviation /t:c { deviate delete { must "a"; } deviate add { must "b = d:x and t:y"; } }
deviation /t:r/t:input { deviate add { must "z"; } }`).valid(t) {
		for path, want := range map[string]string{
			"/m:c":       "child::{m}b & ((child::{m}b = child::{d}x) and child::{m}y)",
			"/m:o/c":     "child::{m}a & child::{m}b",
			"/m:r/input": "child::{m}z",
		} {
			if got := musts(mustNode(t, schema, path)); got != want {
				t.Errorf("must of %s = %s, want %s", path, got, want)
			}
		}
	}
}

func TestConditionsOfOneUses(t *testing.T) {
	schema := newSet().implement("m.yang", module("m", "1.1", `
feature f; feature g;
grouping h { leaf a { when "../b"; if-feature g; type string; } }
container c { leaf b { type string; } uses h { when "b"; if-feature f; } }`)).mustCompile(t)
	a := mustNode(t, schema, "/m:c/a")
	if got := expressions(a.IfFeatures()); got != "m:g, m:f" {
		t.Errorf("IfFeatures() = %q", got)
	}
	if got, want := whens(a), "parent::node()/child::{m}b & child::{m}b"; got != want {
		t.Errorf("When() = %q, want %q", got, want)
	}
}

func TestFeaturesInDeviatedType(t *testing.T) {
	for _, schema := range deviating("1.1", `leaf a { type string; } leaf r { type leafref { path "../a"; } }`, `
feature f;
deviation /t:a { deviate replace { type enumeration { enum x; enum y { if-feature f; } } } }`).valid(t) {
		for enabled, want := range map[string]int{"": 1, "d:f": 2} {
			view, count := schema.View(only(enabled)), 0
			for enum := range schemaLeafType(t, schema, "/m:r").Effective().Enums() {
				if view.IsEnumEnabled(enum) {
					count++
				}
			}
			if count != want {
				t.Errorf("with %q: %d enums, want %d", enabled, count, want)
			}
		}
	}
}
