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
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// features is a FeatureSet of names in the form module:feature.
type features map[string]bool

func (f features) Enabled(module, name string) bool { return f[module+":"+name] }

// only returns the set of the given features, separated by spaces.
func only(names string) features {
	set := features{}
	for _, name := range strings.Fields(names) {
		set[name] = true
	}
	return set
}

// everything is a FeatureSet with all features.
type everything struct{}

func (everything) Enabled(string, string) bool { return true }

// expression writes e with all parentheses and with the module of each feature.
func expression(e yang.FeatureExpr) string {
	switch e := e.(type) {
	case yang.FeatureRef:
		return e.Module + ":" + e.Name
	case yang.FeatureNot:
		return "!" + expression(e.Operand)
	case yang.FeatureAnd:
		return "(" + expression(e.Left) + " & " + expression(e.Right) + ")"
	case yang.FeatureOr:
		return "(" + expression(e.Left) + " | " + expression(e.Right) + ")"
	}
	return fmt.Sprintf("%T", e)
}

func expressions(exprs iter.Seq[*yang.IfFeatureExpr]) string {
	var all []string
	for e := range exprs {
		all = append(all, expression(e.Expr))
	}
	return strings.Join(all, ", ")
}

// visible lists the paths of the data nodes in v, each followed by those below it.
// It checks that all ways to look for a node agree.
func visible(t *testing.T, v *yang.View) string {
	t.Helper()
	var paths []string
	seen := map[yang.Node]bool{}
	var visit func(parent yang.BranchNode)
	visit = func(parent yang.BranchNode) {
		for n := range v.DataChildren(parent) {
			seen[n] = true
			paths = append(paths, n.DataPath())
			if got := v.DataChild(parent, n.Namespace(), n.Name()); got != n {
				t.Errorf("DataChild() = %v, want %s", got, n.DataPath())
			}
			if !slices.Contains(v.DataChildrenByName(parent, n.Name()), n) {
				t.Errorf("DataChildrenByName(%q) lacks %s", n.Name(), n.DataPath())
			}
			if branch, ok := n.(yang.BranchNode); ok {
				visit(branch)
			}
		}
	}
	visit(nil)
	for _, n := range descendants(v.Schema()) {
		path := n.DataPath()
		if path == "" {
			continue
		}
		found, err := v.FindDataPath(path)
		if v.IsEnabled(n) != seen[n] || (found == n) != seen[n] || (err == nil) != seen[n] {
			t.Errorf("%s: IsEnabled() = %v, FindDataPath() = %v, %v; is a child in the view: %v", path, v.IsEnabled(n), found, err, seen[n])
		}
	}
	return strings.Join(paths, " ")
}

func checkVisible(t *testing.T, schema *yang.Schema, want map[string]string) {
	t.Helper()
	for enabled, nodes := range want {
		if got := visible(t, schema.View(only(enabled))); got != nodes {
			t.Errorf("with %q: nodes = %q, want %q", enabled, got, nodes)
		}
	}
}

func TestFeatureProperties(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `include s;
feature full { if-feature "plain or not own"; if-feature own; status deprecated; description "about full"; reference "RFC 1"; }
feature plain;`)).
		unlisted("s.yang", submodule("s", "1.1", `feature own;`)).
		importOnly("n.yang", module("n", "1", `feature other;`)).
		mustCompile(t)
	m := schema.Module("m")
	all := slices.Collect(m.Features())
	if len(all) != 3 || all[0].Name() != "full" || all[1].Name() != "plain" || all[2].Name() != "own" {
		t.Fatalf("Features() = %v, want full, plain, own", all)
	}
	full, plain := all[0], all[1]
	if full.Module() != m || full.Status() != yang.StatusDeprecated || full.Description() != "about full" || full.Reference() != "RFC 1" {
		t.Errorf("full = %v, %v, %q, %q", full.Module(), full.Status(), full.Description(), full.Reference())
	}
	if got := expressions(full.IfFeatures()); got != "(m:plain | !m:own), m:own" {
		t.Errorf("IfFeatures() = %q", got)
	}
	if loc := full.Location(); loc.File != "m.yang" || loc.Module != "m" || loc.Line != 3 || loc.Column != 1 {
		t.Errorf("Location() = %+v, want m.yang:3:1 in m", loc)
	}
	if plain.Status() != yang.StatusCurrent || plain.Description() != "" || plain.Reference() != "" || expressions(plain.IfFeatures()) != "" {
		t.Errorf("plain = %+v", plain)
	}
	if n := slices.Collect(schema.Module("n").Features()); len(n) != 1 || n[0].Name() != "other" {
		t.Errorf("features of the import-only module = %v", n)
	}
}

func TestIfFeatureExpression(t *testing.T) {
	const declared = ` feature a; feature b; feature c; feature d; feature not; feature and; feature or;`
	for _, tt := range []struct{ raw, want string }{
		{"a", "m:a"},
		{"m:a", "m:a"},
		{"not a", "!m:a"},
		{"not not a", "!!m:a"},
		{"a or b and c", "(m:a | (m:b & m:c))"},
		{"a and b or c", "((m:a & m:b) | m:c)"},
		{"not a and b", "(!m:a & m:b)"},
		{"not (a or b) and c", "(!(m:a | m:b) & m:c)"},
		{"a and (b or c) and d", "((m:a & (m:b | m:c)) & m:d)"},
		{"a or b or c", "((m:a | m:b) | m:c)"},
		{"((a))", "m:a"},
		{"( a\nand\tb )", "(m:a & m:b)"},
		// The operators are also names.
		{"not", "m:not"},
		{"not not", "!m:not"},
		{"not or a", "(m:not | m:a)"},
		{"not and not", "(m:not & m:not)"},
		{"not and and b", "(!m:and & m:b)"},
		{"not or or b", "(!m:or | m:b)"},
		{"or or or", "(m:or | m:or)"},
		{"(or) and not (and)", "(m:or & !m:and)"},
		{"a or not or b", "((m:a | m:not) | m:b)"},
		{"not not and", "!!m:and"},
		{"not m:not", "!m:not"},
	} {
		schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", fmt.Sprintf("container x { if-feature \"%s\"; }", tt.raw)+declared))
		exprs := slices.Collect(mustFind(t, schema, "/m:x").IfFeatures())
		if len(exprs) != 1 || exprs[0].Raw != tt.raw || expression(exprs[0].Expr) != tt.want {
			t.Errorf("%q: IfFeatures() = %q, want %q", tt.raw, expressions(slices.Values(exprs)), tt.want)
		}
	}
	t.Run("YANG 1.0", func(t *testing.T) {
		schema := mustCompile(t, yang.PolicyStrict, moduleText("1", `container x { if-feature not; if-feature m:a; }`+declared))
		if got := expressions(mustFind(t, schema, "/m:x").IfFeatures()); got != "m:not, m:a" {
			t.Errorf("IfFeatures() = %q", got)
		}
	})
}

func TestIfFeatureValue(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature a; feature b; feature c;
container x { if-feature "a and not b or not (a or b) and c"; }`))
	for i := range 8 {
		a, b, c := i&1 != 0, i&2 != 0, i&4 != 0
		view := schema.View(features{"m:a": a, "m:b": b, "m:c": c})
		if got, want := view.IsEnabled(mustFind(t, schema, "/m:x")), a && !b || !(a || b) && c; got != want {
			t.Errorf("a=%v b=%v c=%v: IsEnabled() = %v, want %v", a, b, c, got, want)
		}
	}
}

// TestLongIfFeature needs time or memory that grows much faster than the text if
// both meanings of a word are followed, or if the parser recurses.
func TestLongIfFeature(t *testing.T) {
	const count = 100_001
	for name, raw := range map[string]string{
		"nots":        strings.Repeat("not ", count) + "f",
		"ambiguous":   strings.Repeat("not ", count) + "not",
		"parentheses": strings.Repeat("not (", count) + "f" + strings.Repeat(")", count),
		"operators":   "not f" + strings.Repeat(" and not f or not f", count),
	} {
		t.Run(name, func(t *testing.T) {
			schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature f; feature not; container x { if-feature "`+raw+`"; }`))
			x := mustFind(t, schema, "/m:x")
			if !schema.View(nil).IsEnabled(x) || schema.View(everything{}).IsEnabled(x) {
				t.Error("x is not enabled exactly when the features are off")
			}
		})
	}
}

func TestFeatureNames(t *testing.T) {
	// The prefix x stands for another module in the submodule, and a grouping uses
	// the prefixes of its own file.
	schema := newSet().
		implement("m.yang", module("m", "1", `import n { prefix x; } import o { prefix y; } include s; feature f;
container a { if-feature f; if-feature m:f; if-feature x:f; if-feature part; } uses y:g;`)).
		unlisted("s.yang", submodule("s", "1", `import o { prefix x; } feature part; container b { if-feature x:f; if-feature part; if-feature own:part; }`)).
		importOnly("n.yang", module("n", "1", `feature f;`)).
		importOnly("o.yang", module("o", "1", `import n { prefix x; } feature f; grouping g { container c { if-feature f; if-feature x:f; } }`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/m:a": "m:f, m:f, n:f, m:part",
		"/m:b": "o:f, m:part, m:part",
		"/m:c": "o:f, n:f",
	} {
		if got := expressions(mustFind(t, schema, path).IfFeatures()); got != want {
			t.Errorf("%s: IfFeatures() = %q, want %q", path, got, want)
		}
	}
}

func TestEqualConditionsAreShared(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; } feature f; feature g;
container a { if-feature "f or x:f"; } container b { if-feature "f or x:f"; } container c { if-feature f; }`)).
		implement("n.yang", module("n", "1.1", `feature f; container d { if-feature f; }`)).
		mustCompile(t)
	first := func(path string) *yang.IfFeatureExpr {
		for expr := range mustFind(t, schema, path).IfFeatures() {
			return expr
		}
		return nil
	}
	if first("/m:a") != first("/m:b") {
		t.Error("equal conditions are not shared")
	}
	if first("/m:c") == first("/n:d") {
		t.Error("conditions on different features are shared")
	}
}

func TestViewHidesNodes(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `feature f; feature g;
container a { if-feature f; container b { leaf c { if-feature g; type string; } } }
container d { if-feature "not f"; }
choice e { if-feature g; case h { if-feature f; leaf i { type string; } } choice j { leaf k { type string; } leaf l { if-feature f; type string; } } }
leaf-list n { if-feature f; if-feature g; type string; }`)).
		mustCompile(t)
	if got := visible(t, schema.View(everything{})); got != "/m:a /m:a/b /m:a/b/c /m:i /m:k /m:l /m:n" {
		t.Errorf("with all features: nodes = %q", got)
	}
	if got := visible(t, schema.View(nil)); got != "/m:d" {
		t.Errorf("with a nil set: nodes = %q", got)
	}
	checkVisible(t, schema, map[string]string{
		"":        "/m:d",
		"m:f":     "/m:a /m:a/b",
		"m:g":     "/m:d /m:k",
		"m:f m:g": "/m:a /m:a/b /m:a/b/c /m:i /m:k /m:l /m:n",
		"n:f":     "/m:d",
	})
	// The schema still has everything.
	var all []string
	for n := range schema.DataChildren() {
		all = append(all, n.Name())
	}
	if got := strings.Join(all, " "); got != "a d i k l n" {
		t.Errorf("DataChildren() of the schema = %q", got)
	}
}

func TestViewBelowHiddenParent(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature f; container a { if-feature f; container b { leaf c { type string; } } }`))
	view := schema.View(only(""))
	if view.Schema() != schema {
		t.Error("Schema() is not the schema of the view")
	}
	b := mustFind(t, schema, "/m:a/b").(yang.BranchNode)
	for n := range view.DataChildren(b) {
		t.Errorf("DataChildren() has %s", n.DataPath())
	}
	if n := view.DataChild(b, "urn:m", "c"); n != nil {
		t.Errorf("DataChild() = %v", n)
	}
	if found := view.DataChildrenByName(b, "c"); len(found) != 0 {
		t.Errorf("DataChildrenByName() = %v", found)
	}
	for _, path := range []string{"/m:a", "/a", "/m:a/b/c", "/m:none", "m:a"} {
		if n, err := view.FindDataPath(path); n != nil || err == nil {
			t.Errorf("FindDataPath(%q) = %v, %v; want an error", path, n, err)
		}
	}
}

// TestViewAmbiguity hides one of two top-level nodes with the same name.
func TestViewAmbiguity(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `container a;`)).
		implement("n.yang", module("n", "1.1", `feature f; container a { if-feature f; }`)).
		mustCompile(t)
	if n, err := schema.View(nil).FindDataPath("/a"); err != nil || n.Namespace() != "urn:m" {
		t.Errorf("without f: FindDataPath() = %v, %v; want the node of m", n, err)
	}
	if found := schema.View(nil).DataChildrenByName(nil, "a"); len(found) != 1 {
		t.Errorf("without f: DataChildrenByName() = %v, want one node", found)
	}
	if _, err := schema.View(everything{}).FindDataPath("/a"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("with f: error = %v, want an ambiguity", err)
	}
}

func TestViewOfOperations(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature f; feature g;
rpc r { if-feature f; input { leaf a { type string; } leaf b { if-feature g; type string; } } }
notification n { if-feature g; leaf c { type string; } }
container x { action y { if-feature g; output { leaf d { type string; } } } }`))
	view := schema.View(only("m:f"))
	for path, want := range map[string]bool{
		"/m:r": true, "/m:r/input": true, "/m:r/input/a": true, "/m:r/input/b": false,
		"/m:n": false, "/m:n/c": false, "/m:x/y": false, "/m:x/y/output/d": false,
	} {
		n, err := schema.FindSchemaPath(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := view.IsEnabled(n); got != want {
			t.Errorf("%s: IsEnabled() = %v, want %v", path, got, want)
		}
	}
	input := mustFindSchema[*yang.Input](t, schema, "/m:r/input")
	if found := slices.Collect(view.DataChildren(input)); len(found) != 1 || found[0].Name() != "a" {
		t.Errorf("DataChildren(input) = %v, want a", found)
	}
}

func TestConditionsOfUsesAndAugments(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } feature uses; feature inner; feature augment; feature refined; feature own;
grouping g { container a { if-feature own; leaf b { type string; } } uses h { if-feature inner; } }
grouping h { container c; container d; }
uses g { if-feature uses; refine a/b { if-feature refined; } refine d { if-feature refined; if-feature own; } augment a { if-feature augment; leaf e { type string; } } }
augment /n:top { if-feature augment; uses h { if-feature uses; } leaf f { type string; } }
augment /n:top/n:choice { if-feature augment; leaf i { if-feature own; type string; } }`)).
		implement("n.yang", module("n", "1.1", `container top { choice choice; }`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/m:a":              "m:own, m:uses",
		"/m:a/b":            "m:refined",
		"/m:a/e":            "m:augment",
		"/m:c":              "m:inner, m:uses",
		"/m:d":              "m:refined, m:own, m:inner, m:uses",
		"/n:top":            "",
		"/n:top/m:c":        "m:uses, m:augment",
		"/n:top/m:f":        "m:augment",
		"/n:top/m:i":        "m:own",
		"/n:top/choice/m:i": "m:augment", // the implicit case
	} {
		n, err := schema.FindDataPath(path)
		if err != nil {
			if n, err = schema.FindSchemaPath(path); err != nil {
				t.Fatal(err)
			}
		}
		if got := expressions(n.IfFeatures()); got != want {
			t.Errorf("%s: IfFeatures() = %q, want %q", path, got, want)
		}
	}
	checkVisible(t, schema, map[string]string{
		"m:uses":                      "/n:top",
		"m:uses m:own":                "/m:a /n:top",
		"m:uses m:own m:augment":      "/m:a /m:a/e /n:top /n:top/m:i /n:top/m:c /n:top/m:d /n:top/m:f",
		"m:uses m:inner m:refined":    "/m:c /n:top",
		"m:inner m:own m:refined":     "/n:top",
		"m:augment":                   "/n:top /n:top/m:f",
		"m:uses m:own m:refined":      "/m:a /m:a/b /n:top",
		"m:uses m:inner m:own":        "/m:a /m:c /n:top",
		"m:uses m:inner n:uses n:own": "/m:c /n:top",
	})
}

// TestConditionsOfOneUse checks that a use of a grouping does not affect another.
func TestConditionsOfOneUse(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature f; grouping g { leaf a { type string; } }
container x { uses g { if-feature f; } } container y { uses g { refine a { if-feature f; } } } container z { uses g; }`))
	checkVisible(t, schema, map[string]string{"": "/m:x /m:y /m:z /m:z/a", "m:f": "/m:x /m:x/a /m:y /m:y/a /m:z /m:z/a"})
}

func TestViewOfEnumsBitsAndIdentities(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature f; feature g;
typedef t { type enumeration { enum a { if-feature f; } enum b { if-feature "not f"; } enum c; } }
leaf e { type t { enum a { if-feature g; } enum c; } }
leaf b { type bits { bit x { if-feature f; } bit y; } }
identity i { if-feature f; } identity j { base i; }`))
	enabledEnums := func(v *yang.View, typ *yang.Type) string {
		var names []string
		for e := range typ.Enums() {
			if v.IsEnumEnabled(e) {
				names = append(names, e.Name())
			}
		}
		return strings.Join(names, " ")
	}
	e := leafType(t, schema, "/m:e")
	for enabled, want := range map[string][3]string{
		"":        {"b c", "c", "y"},
		"m:f":     {"a c", "c", "x y"},
		"m:g":     {"b c", "c", "y"}, // a needs the condition in the typedef too
		"m:f m:g": {"a c", "a c", "x y"},
	} {
		view := schema.View(only(enabled))
		if got := enabledEnums(view, e.DerivedFrom()); got != want[0] {
			t.Errorf("with %q: enums of the typedef = %q, want %q", enabled, got, want[0])
		}
		if got := enabledEnums(view, e.Effective()); got != want[1] {
			t.Errorf("with %q: enums of the leaf = %q, want %q", enabled, got, want[1])
		}
		var names []string
		for b := range leafType(t, schema, "/m:b").Bits() {
			if view.IsBitEnabled(b) {
				names = append(names, b.Name())
			}
		}
		if got := strings.Join(names, " "); got != want[2] {
			t.Errorf("with %q: bits = %q, want %q", enabled, got, want[2])
		}
		m := schema.Module("m")
		if got := view.IsIdentityEnabled(mustIdentity(t, m, "i")); got != strings.Contains(enabled, "m:f") {
			t.Errorf("with %q: identity i is enabled = %v", enabled, got)
		}
		if !view.IsIdentityEnabled(mustIdentity(t, m, "j")) {
			t.Errorf("with %q: identity j is not enabled", enabled)
		}
	}
	for enum := range e.Enums() {
		if want := map[string]string{"a": "m:g", "c": ""}[enum.Name()]; expressions(enum.IfFeatures()) != want {
			t.Errorf("enum %s: IfFeatures() = %q, want %q", enum.Name(), expressions(enum.IfFeatures()), want)
		}
	}
	for bit := range leafType(t, schema, "/m:b").Bits() {
		if want := map[string]string{"x": "m:f", "y": ""}[bit.Name()]; expressions(bit.IfFeatures()) != want {
			t.Errorf("bit %s: IfFeatures() = %q, want %q", bit.Name(), expressions(bit.IfFeatures()), want)
		}
	}
	if got := expressions(mustIdentity(t, schema.Module("m"), "i").IfFeatures()); got != "m:f" {
		t.Errorf("identity i: IfFeatures() = %q", got)
	}
}

// TestDependentFeatures declares features before those that they depend on.
func TestDependentFeatures(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; }
feature a { if-feature b; } feature b { if-feature "n:c or not d"; } feature d;
container a { if-feature a; } container b { if-feature b; } container nota { if-feature "not a"; }`)).
		importOnly("n.yang", module("n", "1.1", `feature c { if-feature e; } feature e;`)).
		mustCompile(t)
	checkVisible(t, schema, map[string]string{
		"m:a m:b":             "/m:a /m:b",
		"m:a":                 "/m:nota", // b is off, so a cannot be on
		"m:a m:b m:d":         "/m:nota",
		"m:a m:b m:d n:c":     "/m:nota", // c needs e
		"m:a m:b m:d n:c n:e": "/m:a /m:b",
		"m:b":                 "/m:b /m:nota",
	})
}

func TestFeaturesOfRevisions(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix old; revision-date 2020-01-01; } import n { prefix new; revision-date 2021-01-01; }
container a { if-feature old:f; } container b { if-feature new:f; }`)).
		importOnly("n1.yang", module("n", "1.1", `revision 2020-01-01; feature f;`)).
		importOnly("n2.yang", module("n", "1.1", `revision 2021-01-01; feature f { if-feature g; } feature g;`)).
		mustCompile(t)
	checkVisible(t, schema, map[string]string{"n:f": "/m:a", "n:f n:g": "/m:a /m:b"})
}

func TestFeatureErrors(t *testing.T) {
	for name, tt := range map[string]struct {
		set  *fileSet
		want []string
	}{
		"in a node":      {oneModule("1.1", `container a { if-feature f; }`), []string{"m.yang unknown_feature if-feature 2:26"}},
		"in a feature":   {oneModule("1.1", `feature a { if-feature f; }`), []string{"m.yang unknown_feature if-feature 2:24"}},
		"in an identity": {oneModule("1.1", `identity a { if-feature f; }`), []string{"m.yang unknown_feature if-feature 2:25"}},
		"in an enum": {oneModule("1.1", `typedef t { type enumeration { enum a { if-feature f; } } }`),
			[]string{"m.yang unknown_feature if-feature 2:52"}},
		"in a uses":                {oneModule("1.1", `grouping g; uses g { if-feature f; }`), []string{"m.yang unknown_feature if-feature 2:33"}},
		"in an augment":            {oneModule("1.1", `container c; augment /m:c { if-feature f; container d; }`), []string{"m.yang unknown_feature if-feature 2:40"}},
		"in a refine":              {oneModule("1.1", `grouping g { container a; } uses g { refine a { if-feature f; } }`), []string{"m.yang unknown_feature if-feature 2:60"}},
		"in an operation":          {oneModule("1.1", `rpc r { if-feature f; }`), []string{"m.yang unknown_feature if-feature 2:20"}},
		"in an unused grouping":    {oneModule("1.1", `grouping g { container a { if-feature f; } }`), []string{"m.yang unknown_feature if-feature 2:39"}},
		"used twice in a grouping": {oneModule("1.1", `grouping g { container a { if-feature f; } } container x { uses g; } container y { uses g; }`), []string{"m.yang unknown_feature if-feature 2:39"}},
		"in an import-only module": {newSet().importOnly("n.yang", module("n", "1.1", `container a { if-feature f; }`)), []string{"n.yang unknown_feature if-feature 2:26"}},
		"of another module": {newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; } container a { if-feature "n:f or g"; } feature g;`)).
			implement("n.yang", module("n", "1.1", ``)), []string{"m.yang unknown_feature if-feature 2:49"}},
		"named twice in an expression": {oneModule("1.1", `container a { if-feature "f or not f"; }`), []string{"m.yang unknown_feature if-feature 2:26"}},
		"prefix not declared":          {oneModule("1.1", `container a { if-feature x:f; }`), []string{"m.yang syntax_error if-feature 2:26"}},
		"module not in the set": {oneModule("1.1", `import n { prefix n; } container a { if-feature n:f; }`),
			[]string{"m.yang missing_import import 2:8"}},
		"broken feature": {oneModule("1.1", `feature f { status old; } feature g { statsu current; } container a { if-feature "f and g"; }`),
			[]string{"m.yang syntax_error status 2:20", "m.yang syntax_error statsu 2:39"}},
		"misspelled feature": {oneModule("1.1", `featrue f; container a { if-feature f; }`), []string{"m.yang syntax_error featrue 2:1"}},

		"defined twice": {oneModule("1.1", `feature f; feature f; container a { if-feature f; }`), []string{"m.yang syntax_error feature 2:20"}},
		"defined again in a submodule": {newSet().implement("m.yang", module("m", "1.1", `include s; feature f;`)).
			unlisted("s.yang", submodule("s", "1.1", `feature f;`)), []string{"s.yang syntax_error feature 2:9"}},

		"circle of one": {oneModule("1.1", `feature f { if-feature "f and not f"; }`), []string{"m.yang feature_cycle if-feature 2:24"}},
		"circle of three": {oneModule("1.1", `feature a { if-feature b; } feature b { if-feature "a or c"; } feature c { if-feature a; } container x { if-feature a; }`),
			[]string{"m.yang feature_cycle if-feature 2:52", "m.yang feature_cycle if-feature 2:87"}},
	} {
		t.Run(name, func(t *testing.T) { tt.set.checkErrors(t, tt.want...) })
	}
}

func TestFeatureVisibilityInSubmodules(t *testing.T) {
	// s includes u, m includes only s, and each file uses features of the others.
	files := func(version, extra string) *fileSet {
		return newSet().
			implement("m.yang", module("m", version, `include s; `+extra+`feature m; container a { if-feature s; } container b { if-feature u; }`)).
			unlisted("s.yang", submodule("s", version, `include u; feature s; container c { if-feature u; } container d { if-feature m; }`)).
			unlisted("u.yang", submodule("u", version, `feature u;`))
	}
	files("1.1", "include u; ").mustCompile(t)
	files("1", "").checkErrors(t, "m.yang unknown_feature if-feature 2:78", "s.yang unknown_feature if-feature 2:78")
}

func TestConcurrentViews(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `feature f; feature g { if-feature f; }
container a { if-feature f; leaf b { if-feature g; type string; } } container c { if-feature "not g"; }`))
	shared := schema.View(only("m:f"))
	var running sync.WaitGroup
	for i := range 16 {
		running.Add(1)
		go func() {
			defer running.Done()
			view, want := shared, "/m:a /m:c"
			if i%2 == 0 {
				view, want = schema.View(everything{}), "/m:a /m:a/b"
			}
			for range 20 {
				if got := visible(t, view); got != want {
					t.Errorf("nodes = %q, want %q", got, want)
				}
			}
		}()
	}
	running.Wait()
}
