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
	"iter"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// names lists the local names of nodes, separated by spaces.
func names[N yang.Node](nodes iter.Seq[N]) string {
	var all []string
	for node := range nodes {
		all = append(all, node.Name())
	}
	return strings.Join(all, " ")
}

// mustFindSchema finds the node at path in the Schema View and checks its type.
func mustFindSchema[N yang.Node](t *testing.T, schema *yang.Schema, path string) N {
	t.Helper()
	node, err := schema.FindSchemaPath(path)
	if err != nil {
		t.Fatalf("FindSchemaPath(%q): %v", path, err)
	}
	typed, ok := node.(N)
	if !ok {
		t.Fatalf("FindSchemaPath(%q) is a %T, want %T", path, node, typed)
	}
	return typed
}

// everyKind holds each kind of data node twice: once with all its properties
// and once with none.
const everyKind = `
container full {
  presence "enabled";
  config false;
  status deprecated;
  description "about full";
  reference "RFC 1";
}
container plain;
leaf full-leaf {
  type uint8;
  units seconds;
  default 5;
  config false;
  mandatory false;
  status obsolete;
  description "about full-leaf";
  reference "RFC 2";
}
leaf plain-leaf { type string; }
leaf needed-leaf { type string; mandatory true; }
leaf-list full-leaf-list {
  type int32;
  units meters;
  default 2;
  default 1;
  config true;
  min-elements 0;
  max-elements 4;
  ordered-by user;
  status deprecated;
  description "about full-leaf-list";
  reference "RFC 3";
}
leaf-list plain-leaf-list { type string; ordered-by system; }
list full-list {
  key "second first";
  unique "value inner/port";
  unique "pick/one/deep";
  min-elements 2;
  max-elements 18446744073709551615;
  ordered-by user;
  status deprecated;
  description "about full-list";
  reference "RFC 4";
  leaf first { type string; }
  leaf second { type string; }
  leaf value { type string; }
  container inner { leaf port { type uint16; } }
  choice pick { case one { leaf deep { type string; } } }
}
list plain-list { config false; max-elements unbounded; leaf value { type string; } }
choice full-choice {
  default second-case;
  config false;
  status deprecated;
  description "about full-choice";
  reference "RFC 5";
  case first-case;
  case second-case {
    status obsolete;
    description "about second-case";
    reference "RFC 6";
    leaf in-second { type string; }
  }
}
choice plain-choice { mandatory true; container shorthand; }
anydata full-anydata {
  config false;
  mandatory true;
  status deprecated;
  description "about full-anydata";
  reference "RFC 7";
}
anydata plain-anydata;
anyxml full-anyxml {
  config false;
  mandatory true;
  status deprecated;
  description "about full-anyxml";
  reference "RFC 8";
}
anyxml plain-anyxml;
`

func compileEveryKind(t *testing.T, mode yang.PolicyMode) *yang.Schema {
	t.Helper()
	return mustCompile(t, mode, moduleText("1.1", everyKind))
}

func TestCommonProperties(t *testing.T) {
	const current, deprecated, obsolete = yang.StatusCurrent, yang.StatusDeprecated, yang.StatusObsolete
	tests := []struct {
		path        string
		kind        yang.NodeKind
		config      bool
		status      yang.Status
		description string
		reference   string
	}{
		{"/m:full", yang.KindContainer, false, deprecated, "about full", "RFC 1"},
		{"/m:plain", yang.KindContainer, true, current, "", ""},
		{"/m:full-leaf", yang.KindLeaf, false, obsolete, "about full-leaf", "RFC 2"},
		{"/m:plain-leaf", yang.KindLeaf, true, current, "", ""},
		{"/m:full-leaf-list", yang.KindLeafList, true, deprecated, "about full-leaf-list", "RFC 3"},
		{"/m:plain-leaf-list", yang.KindLeafList, true, current, "", ""},
		{"/m:full-list", yang.KindList, true, deprecated, "about full-list", "RFC 4"},
		{"/m:plain-list", yang.KindList, false, current, "", ""},
		{"/m:full-choice", yang.KindChoice, false, deprecated, "about full-choice", "RFC 5"},
		{"/m:plain-choice", yang.KindChoice, true, current, "", ""},
		{"/m:full-choice/second-case", yang.KindCase, false, obsolete, "about second-case", "RFC 6"},
		{"/m:full-choice/first-case", yang.KindCase, false, current, "", ""},
		{"/m:full-anydata", yang.KindAnyData, false, deprecated, "about full-anydata", "RFC 7"},
		{"/m:plain-anydata", yang.KindAnyData, true, current, "", ""},
		{"/m:full-anyxml", yang.KindAnyXML, false, deprecated, "about full-anyxml", "RFC 8"},
		{"/m:plain-anyxml", yang.KindAnyXML, true, current, "", ""},
	}
	for modeName, mode := range policyModes {
		schema := compileEveryKind(t, mode)
		for _, tt := range tests {
			t.Run(tt.path+"/"+modeName, func(t *testing.T) {
				node := mustFindSchema[yang.Node](t, schema, tt.path)
				if got := node.Kind(); got != tt.kind {
					t.Errorf("Kind() = %v, want %v", got, tt.kind)
				}
				if got := node.Config(); got != tt.config {
					t.Errorf("Config() = %v, want %v", got, tt.config)
				}
				if got := node.Status(); got != tt.status {
					t.Errorf("Status() = %v, want %v", got, tt.status)
				}
				if got := node.Description(); got != tt.description {
					t.Errorf("Description() = %q, want %q", got, tt.description)
				}
				if got := node.Reference(); got != tt.reference {
					t.Errorf("Reference() = %q, want %q", got, tt.reference)
				}
			})
		}
	}
}

func TestContainerPresence(t *testing.T) {
	schema := compileEveryKind(t, yang.PolicyStrict)
	if meaning, ok := mustFindSchema[*yang.Container](t, schema, "/m:full").Presence(); meaning != "enabled" || !ok {
		t.Errorf("Presence() = %q, %v; want enabled, true", meaning, ok)
	}
	if meaning, ok := mustFindSchema[*yang.Container](t, schema, "/m:plain").Presence(); meaning != "" || ok {
		t.Errorf("Presence() = %q, %v; want none", meaning, ok)
	}
	schema = mustCompile(t, yang.PolicyStrict, moduleText("1", `container c { presence ""; }`))
	if _, ok := mustFindSchema[*yang.Container](t, schema, "/m:c").Presence(); !ok {
		t.Error("Presence() with an empty meaning reports no presence")
	}
}

func TestLeafProperties(t *testing.T) {
	schema := compileEveryKind(t, yang.PolicyStrict)
	full := mustFindSchema[*yang.Leaf](t, schema, "/m:full-leaf")
	if value, ok := full.Default(); value != "5" || !ok {
		t.Errorf("Default() = %q, %v; want 5, true", value, ok)
	}
	if full.Units() != "seconds" || full.Mandatory() || full.IsKey() || full.Type().BuiltinKind() != yang.BuiltinUint8 {
		t.Errorf("full-leaf = %q, %v, %v, %v", full.Units(), full.Mandatory(), full.IsKey(), full.Type().BuiltinKind())
	}
	plain := mustFindSchema[*yang.Leaf](t, schema, "/m:plain-leaf")
	if value, ok := plain.Default(); value != "" || ok {
		t.Errorf("Default() = %q, %v; want none", value, ok)
	}
	if plain.Units() != "" || plain.Mandatory() {
		t.Errorf("plain-leaf = %q, %v", plain.Units(), plain.Mandatory())
	}
	if !mustFindSchema[*yang.Leaf](t, schema, "/m:needed-leaf").Mandatory() {
		t.Error("Mandatory() = false for needed-leaf")
	}
}

func TestLeafListProperties(t *testing.T) {
	schema := compileEveryKind(t, yang.PolicyStrict)
	full := mustFindSchema[*yang.LeafList](t, schema, "/m:full-leaf-list")
	if got := slices.Collect(full.Defaults()); !slices.Equal(got, []string{"2", "1"}) {
		t.Errorf("Defaults() = %q, want 2 and 1", got)
	}
	if full.Units() != "meters" || full.Type().BuiltinKind() != yang.BuiltinInt32 || !full.OrderedByUser() {
		t.Errorf("full-leaf-list = %q, %v, %v", full.Units(), full.Type().BuiltinKind(), full.OrderedByUser())
	}
	if n, bounded := full.MaxElements(); full.MinElements() != 0 || n != 4 || !bounded {
		t.Errorf("sizes = %d, %d, %v; want 0, 4, true", full.MinElements(), n, bounded)
	}
	plain := mustFindSchema[*yang.LeafList](t, schema, "/m:plain-leaf-list")
	if n, bounded := plain.MaxElements(); plain.MinElements() != 0 || n != 0 || bounded {
		t.Errorf("sizes = %d, %d, %v; want 0, 0, false", plain.MinElements(), n, bounded)
	}
	if plain.OrderedByUser() || len(slices.Collect(plain.Defaults())) != 0 || plain.Units() != "" {
		t.Error("plain-leaf-list has properties that are not written")
	}
}

// A name in a key or unique statement may have the prefix of its own module.
func TestPrefixedListReferences(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1", `
list l { key "m:a b"; unique "m:c/d"; leaf a { type string; } leaf b { type string; } container c { leaf d { type string; } } }`))
	list := mustFindSchema[*yang.List](t, schema, "/m:l")
	if got := names(list.Keys()); got != "a b" {
		t.Errorf("Keys() = %q, want a b", got)
	}
	for unique := range list.Uniques() {
		if got := names(unique.Leaves()); got != "d" {
			t.Errorf("Leaves() = %q, want d", got)
		}
	}
}

func TestListProperties(t *testing.T) {
	schema := compileEveryKind(t, yang.PolicyStrict)
	full := mustFindSchema[*yang.List](t, schema, "/m:full-list")
	if got := names(full.Keys()); got != "second first" || full.Keyless() {
		t.Errorf("Keys() = %q, Keyless() = %v; want second first, false", got, full.Keyless())
	}
	for path, want := range map[string]bool{"first": true, "second": true, "value": false, "inner/port": false} {
		leaf := mustFindSchema[*yang.Leaf](t, schema, "/m:full-list/"+path)
		if leaf.IsKey() != want {
			t.Errorf("%s: IsKey() = %v, want %v", path, leaf.IsKey(), want)
		}
	}
	uniques := slices.Collect(full.Uniques())
	if len(uniques) != 2 {
		t.Fatalf("Uniques() has %d elements, want 2", len(uniques))
	}
	for i, want := range []struct{ raw, leaves string }{{"value inner/port", "value port"}, {"pick/one/deep", "deep"}} {
		if u := uniques[i]; u.Raw() != want.raw || names(u.Leaves()) != want.leaves {
			t.Errorf("unique %d = %q with leaves %q, want %+v", i, u.Raw(), names(u.Leaves()), want)
		}
	}
	if n, bounded := full.MaxElements(); full.MinElements() != 2 || n != math.MaxUint64 || !bounded || !full.OrderedByUser() {
		t.Errorf("sizes = %d, %d, %v, ordered by user = %v", full.MinElements(), n, bounded, full.OrderedByUser())
	}

	plain := mustFindSchema[*yang.List](t, schema, "/m:plain-list")
	if !plain.Keyless() || names(plain.Keys()) != "" || len(slices.Collect(plain.Uniques())) != 0 {
		t.Error("plain-list has keys or uniques that are not written")
	}
	if n, bounded := plain.MaxElements(); plain.MinElements() != 0 || n != 0 || bounded || plain.OrderedByUser() {
		t.Errorf("sizes = %d, %d, %v, ordered by user = %v", plain.MinElements(), n, bounded, plain.OrderedByUser())
	}
}

func TestChoiceProperties(t *testing.T) {
	schema := compileEveryKind(t, yang.PolicyStrict)
	full := mustFindSchema[*yang.Choice](t, schema, "/m:full-choice")
	if got := names(full.Cases()); got != "first-case second-case" {
		t.Errorf("Cases() = %q", got)
	}
	if got := full.DefaultCase(); got != mustFindSchema[*yang.Case](t, schema, "/m:full-choice/second-case") {
		t.Errorf("DefaultCase() = %v, want second-case", got)
	}
	if full.Mandatory() {
		t.Error("Mandatory() = true for full-choice")
	}
	plain := mustFindSchema[*yang.Choice](t, schema, "/m:plain-choice")
	if plain.DefaultCase() != nil || !plain.Mandatory() {
		t.Errorf("plain-choice: DefaultCase() = %v, Mandatory() = %v", plain.DefaultCase(), plain.Mandatory())
	}
}

func TestAnyDataAndAnyXMLMandatory(t *testing.T) {
	schema := compileEveryKind(t, yang.PolicyStrict)
	if !mustFindSchema[*yang.AnyData](t, schema, "/m:full-anydata").Mandatory() ||
		mustFindSchema[*yang.AnyData](t, schema, "/m:plain-anydata").Mandatory() {
		t.Error("AnyData.Mandatory() does not match the statement")
	}
	if !mustFindSchema[*yang.AnyXML](t, schema, "/m:full-anyxml").Mandatory() ||
		mustFindSchema[*yang.AnyXML](t, schema, "/m:plain-anyxml").Mandatory() {
		t.Error("AnyXML.Mandatory() does not match the statement")
	}
}

// Config comes from the nearest ancestor that states it, across choices.
func TestConfigInheritance(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
container state {
  config false;
  container a { leaf b { type string; } }
  choice c { case d { list e { leaf f { type string; } } } }
}
container settings {
  leaf g { type string; config true; }
  choice h { config false; leaf i { type string; } }
}`))
	for path, want := range map[string]bool{
		"/m:state/a/b":     false,
		"/m:state/c/d":     false,
		"/m:state/c/d/e/f": false,
		"/m:settings/g":    true,
		"/m:settings/h/i":  false,
	} {
		if got := mustFindSchema[yang.Node](t, schema, path).Config(); got != want {
			t.Errorf("%s: Config() = %v, want %v", path, got, want)
		}
	}
}
