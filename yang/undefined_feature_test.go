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
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// Tolerant keeps what has a condition with a feature that is not defined.
func TestUndefinedFeature(t *testing.T) {
	for name, tt := range map[string]struct {
		set *fileSet
		at  string
	}{
		"in a node":      {oneModule("1.1", `container a { if-feature f; }`), "m.yang if-feature 2:26"},
		"in a feature":   {oneModule("1.1", `feature a { if-feature f; }`), "m.yang if-feature 2:24"},
		"in an identity": {oneModule("1.1", `identity a { if-feature f; }`), "m.yang if-feature 2:25"},
		"in an enum": {oneModule("1.1", `typedef t { type enumeration { enum a { if-feature f; } } }`),
			"m.yang if-feature 2:52"},
		"in a uses":                {oneModule("1.1", `grouping g; uses g { if-feature f; }`), "m.yang if-feature 2:33"},
		"in an augment":            {oneModule("1.1", `container c; augment /m:c { if-feature f; container d; }`), "m.yang if-feature 2:40"},
		"in a refine":              {oneModule("1.1", `grouping g { container a; } uses g { refine a { if-feature f; } }`), "m.yang if-feature 2:60"},
		"in an operation":          {oneModule("1.1", `rpc r { if-feature f; }`), "m.yang if-feature 2:20"},
		"used twice in a grouping": {oneModule("1.1", `grouping g { container a { if-feature f; } } container x { uses g; } container y { uses g; }`), "m.yang if-feature 2:39"},
		"in an import-only module": {newSet().importOnly("n.yang", module("n", "1.1", `container a { if-feature f; }`)), "n.yang if-feature 2:26"},
		"of another module": {newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; } container a { if-feature "n:f or g"; } feature g;`)).
			implement("n.yang", module("n", "1.1", ``)), "m.yang if-feature 2:49"},
		"named twice in an expression": {oneModule("1.1", `container a { if-feature "f or not f"; }`), "m.yang if-feature 2:26"},
		"in a bit":                     {oneModule("1.1", `leaf a { type bits { bit b { if-feature f; } bit c; } }`), "m.yang if-feature 2:41"},
		"in a case":                    {oneModule("1.1", `choice c { case a { if-feature f; container b; } }`), "m.yang if-feature 2:32"},
		"in a submodule": {newSet().implement("m.yang", module("m", "1", `include s;`)).
			unlisted("s.yang", submodule("s", "1", `container a { if-feature f; }`)), "s.yang if-feature 2:26"},
		"in an unused grouping": {oneModule("1.1", `grouping g { container a { if-feature f; } }`), "m.yang if-feature 2:39"},
	} {
		t.Run(name, func(t *testing.T) {
			file, position, _ := strings.Cut(tt.at, " ")
			tt.set.checkBoth(t, []string{file + " unknown_feature " + position}, []string{file + " if_feature_undefined " + position}, true)
		})
	}
	oneModule("1.1", `container a { if-feature "f and not (g or f)"; }`).checkBoth(t,
		[]string{"m.yang unknown_feature if-feature 2:26", "m.yang unknown_feature if-feature 2:26"},
		[]string{"m.yang if_feature_undefined if-feature 2:26", "m.yang if_feature_undefined if-feature 2:26"}, true)
}

// tolerated compiles s under Tolerant, which must give only warnings about features.
func (s *fileSet) tolerated(t *testing.T, warnings int) *yang.Schema {
	t.Helper()
	schema, diags := s.compile(yang.PolicyTolerant)
	for _, d := range diags {
		if d.Code != yang.CodeIfFeatureUndefined || d.Severity != yang.SeverityWarning {
			t.Errorf("unexpected finding %+v", d)
		}
	}
	if schema == nil || len(diags) != warnings {
		t.Fatalf("schema = %v, diagnostics = %+v, want %d", schema != nil, diags, warnings)
	}
	return schema
}

// A feature that is not defined is off in every view, whatever the set says.
func TestUndefinedFeatureInView(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; } feature g; feature h { if-feature x:gone; } feature i { if-feature "not x:gone"; }
container a { if-feature x:gone; leaf b { type string; } }
container c { if-feature "not x:gone"; }
container d { if-feature "x:gone or g"; }
container e { if-feature "x:gone and g"; }
container h { if-feature h; }
container i { if-feature i; }`)).
		implement("n.yang", module("n", "1.1", ``)).
		tolerated(t, 6)
	if got := expressions(mustFind(t, schema, "/m:d").IfFeatures()); got != "(n:gone | m:g)" {
		t.Errorf("condition = %q", got)
	}
	for expr := range mustFind(t, schema, "/m:a").IfFeatures() {
		if expr.Raw != "x:gone" || expr.Expr != (yang.FeatureRef{Module: "n", Name: "gone"}) {
			t.Errorf("condition = %+v, want it as written", expr)
		}
	}
	for range schema.Module("n").Features() {
		t.Error("n has a feature that it does not define")
	}
	checkVisible(t, schema, map[string]string{
		"":                   "/m:c",
		"n:gone":             "/m:c",
		"n:gone m:g m:h m:i": "/m:c /m:d /m:i",
	})
	if got := visible(t, schema.View(everything{})); got != "/m:c /m:d /m:i" {
		t.Errorf("with everything: nodes = %q", got)
	}
}

// The same holds for all else that can have a condition.
func TestUndefinedFeatureElsewhereInView(t *testing.T) {
	schema := oneModule("1.1", `
identity i { if-feature f; }
leaf a { type enumeration { enum on { if-feature f; } enum off; } }
leaf b { type bits { bit x { if-feature f; } bit y; } }
choice c { case d { if-feature f; leaf e { type string; } } case g { leaf h { type string; } } }
grouping j { leaf k { type string; } }
container l { uses j { refine k { if-feature f; } } }
container m { uses j { if-feature f; } }
container n { uses j; }
augment /m:n { if-feature f; leaf o { type string; } }
rpc p { if-feature f; }`).tolerated(t, 8)
	view := schema.View(everything{})
	if got, want := visible(t, view), "/m:a /m:b /m:h /m:l /m:m /m:n /m:n/k"; got != want {
		t.Errorf("nodes = %q, want %q", got, want)
	}
	if got, want := names(schema.DataChildren()), "a b e h l m n"; got != want {
		t.Errorf("top level of the schema = %q, want %q", got, want)
	}
	if view.IsEnabled(mustFindSchema[*yang.RPC](t, schema, "/m:p")) {
		t.Error("the RPC is in the view")
	}
	for id := range schema.Module("m").Identities() {
		if view.IsIdentityEnabled(id) {
			t.Errorf("identity %s is in the view", id.Name())
		}
	}
	for e := range leafType(t, schema, "/a").Enums() {
		if view.IsEnumEnabled(e) != (e.Name() == "off") {
			t.Errorf("enum %s: enabled = %v", e.Name(), view.IsEnumEnabled(e))
		}
	}
	for b := range leafType(t, schema, "/b").Bits() {
		if view.IsBitEnabled(b) != (b.Name() == "y") {
			t.Errorf("bit %s: enabled = %v", b.Name(), view.IsBitEnabled(b))
		}
	}
}

// In YANG 1.0 the argument is the name of one feature. Equal texts can mean
// features of different modules.
func TestUndefinedFeatureOfYang10(t *testing.T) {
	schema := newSet().
		implement("feature-list.yang", module("feature-list", "1", `feature HAVE_X;`)).
		implement("m.yang", module("m", "1", `import feature-list { prefix feature-list; } include s;
leaf a { if-feature "feature-list:HAVE_CUSTOM"; type string; }
leaf b { if-feature feature-list:HAVE_X; type string; }
leaf c { if-feature HAVE_X; type string; }`)).
		implement("n.yang", module("n", "1", `leaf c { if-feature HAVE_X; type string; }`)).
		unlisted("s.yang", submodule("s", "1", `import n { prefix feature-list; }
leaf d { if-feature feature-list:HAVE_X; type string; }`)).
		tolerated(t, 4)
	for path, want := range map[string]string{
		"/m:a": "feature-list:HAVE_CUSTOM", "/m:b": "feature-list:HAVE_X", "/m:c": "m:HAVE_X", "/n:c": "n:HAVE_X", "/m:d": "n:HAVE_X",
	} {
		if got := expressions(mustFind(t, schema, path).IfFeatures()); got != want {
			t.Errorf("condition of %s = %q, want %q", path, got, want)
		}
	}
	if got := visible(t, schema.View(everything{})); got != "/m:b" {
		t.Errorf("nodes = %q, want only b", got)
	}
}

// What else can be wrong with a condition is an error under both policies. The
// feature of a YANG 1.0 submodule that the file does not include is defined.
func TestUndefinedFeatureExcusesNoOtherFault(t *testing.T) {
	const undefined, unknown = "m.yang if_feature_undefined if-feature ", "m.yang unknown_feature if-feature "
	for body, other := range map[string]string{
		`container a { if-feature "f or x:g"; }`:                                                                "m.yang syntax_error if-feature 2:26",
		`list l { key k; leaf k { if-feature f; type string; } }`:                                               "m.yang syntax_error if-feature 2:26",
		`leaf l { type enumeration { enum a { if-feature f; } } default a; }`:                                   "m.yang invalid_default default 2:64",
		`feature f { if-feature g; } feature g { if-feature "f and h"; } leaf a { if-feature f; type string; }`: "m.yang feature_cycle if-feature 2:52",
	} {
		set := oneModule("1.1", body)
		schema, diags := set.compile(yang.PolicyTolerant)
		var got []string
		for _, d := range diags {
			if d.Severity == yang.SeverityError {
				got = append(got, located(d))
			} else if !strings.HasPrefix(located(d), undefined) {
				t.Errorf("%s: unexpected warning %s", body, located(d))
			}
		}
		if schema != nil || len(diags) != 2 || len(got) != 1 || got[0] != other {
			t.Errorf("%s: schema = %v, errors = %q, want %q", body, schema != nil, got, other)
		}
	}
	codeFixtures[yang.CodeUnknownFeature].checkErrors(t, unknown+"2:32")
}
