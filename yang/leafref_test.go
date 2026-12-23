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
	"testing"
	"time"

	"github.com/sdcio/yang-go/yang"
)

// targets lists the schema paths of the targets of all leafrefs in typ, those in
// unions included, and "-" for one without a target.
func targets(typ *yang.Type) string {
	var all []string
	var visit func(*yang.Type)
	visit = func(typ *yang.Type) {
		if path := typ.LeafrefPath(); path != nil {
			if path.Target == nil {
				all = append(all, "-")
			} else {
				all = append(all, path.Target.SchemaPath())
			}
		}
		for ; typ != nil; typ = typ.DerivedFrom() {
			for member := range typ.UnionMembers() {
				visit(member)
			}
		}
	}
	visit(typ)
	return strings.Join(all, " ")
}

func schemaLeafType(t *testing.T, schema *yang.Schema, path string) *yang.Type {
	t.Helper()
	switch n := mustFindSchema[yang.Node](t, schema, path).(type) {
	case *yang.Leaf:
		return n.Type()
	case *yang.LeafList:
		return n.Type()
	default:
		t.Fatalf("%s is a %T, which has no type", path, n)
		return nil
	}
}

// checkTargets compares the targets of leaves given by schema path.
func checkTargets(t *testing.T, schema *yang.Schema, want map[string]string) {
	t.Helper()
	for leaf, target := range want {
		if got := targets(schemaLeafType(t, schema, leaf)); got != target {
			t.Errorf("%s: target = %q, want %q", leaf, got, target)
		}
	}
}

func referrers(t *testing.T, schema *yang.Schema, path string) string {
	t.Helper()
	n := mustFindSchema[yang.Node](t, schema, path).(interface {
		ReferencedBy() iter.Seq[yang.Node]
	})
	var all []string
	for from := range n.ReferencedBy() {
		all = append(all, from.SchemaPath())
	}
	return strings.Join(all, " ")
}

func TestLeafrefTargets(t *testing.T) {
	const body = `
container c {
  leaf name { type string; }
  leaf-list names { type int8; }
  leaf sibling { type leafref { path "../name"; } }
  leaf-list many { type leafref { path "../m:names"; } }
  leaf absolute { type leafref { path "/c/name"; } }
  leaf prefixed { type leafref { path "/m:c/m:d/m:e"; } }
  container d { leaf e { type leafref { path "../../name"; } } leaf top { type leafref { path "../../../last"; } } }
}
leaf last { type leafref { path "../c/names"; } }`
	for _, version := range bothVersions {
		schema := mustCompile(t, yang.PolicyStrict, moduleText(version, body))
		checkTargets(t, schema, map[string]string{
			"/m:c/sibling": "/m:c/name", "/m:c/many": "/m:c/names", "/m:c/absolute": "/m:c/name", "/m:c/prefixed": "/m:c/d/e",
			"/m:c/d/e": "/m:c/name", "/m:c/d/top": "/m:last", "/m:last": "/m:c/names",
		})
		for path, want := range map[string]string{
			"/m:c/name": "/m:c/sibling /m:c/absolute /m:c/d/e", "/m:c/names": "/m:c/many /m:last", "/m:c/d/e": "/m:c/prefixed", "/m:c/sibling": "",
		} {
			if got := referrers(t, schema, path); got != want {
				t.Errorf("YANG %s: ReferencedBy() of %s = %q, want %q", version, path, got, want)
			}
		}
	}
}

// The scenarios bad-leafref and leafref-under-choice of schema-server.
func TestSchemaServerLeafrefs(t *testing.T) {
	bad := newSet().implement("bad-leafref.yang", `module bad-leafref { yang-version 1.1; namespace "urn:bad-leafref"; prefix "blr";
container host { leaf id { type string; } leaf broken-ref { type leafref { path "../nonexistent-target"; } } } }`)
	schema := bad.check(t, yang.SeverityWarning, "bad-leafref.yang unresolved_leafref path 2:81")
	leaf := mustFind(t, schema, "/bad-leafref:host/broken-ref").(*yang.Leaf)
	if path := leaf.Type().LeafrefPath(); path.Raw != "../nonexistent-target" || path.Target != nil {
		t.Errorf("path = %+v, want the text and no target", path)
	}
	if got := leaf.Type().Effective().BuiltinKind(); got != yang.BuiltinLeafRef {
		t.Errorf("effective kind = %v, want BuiltinLeafRef", got)
	}

	schema = newSet().implement("lrc.yang", `module lrc { yang-version 1.1; namespace "urn:lrc"; prefix "lrc";
container host { choice detail-choice {
  case variant-a { list detail-list { key "id"; leaf id { type string; } leaf source-id { type string; }
    leaf ref-id { type leafref { path "../source-id"; } } } }
  case variant-b { leaf other-leaf { type string; } } } } }`).mustCompile(t)
	const list = "/lrc:host/detail-choice/variant-a/detail-list/"
	checkTargets(t, schema, map[string]string{list + "ref-id": list + "source-id"})
	if got := referrers(t, schema, list+"source-id"); got != list+"ref-id" {
		t.Errorf("ReferencedBy() = %q, want ref-id", got)
	}
}

// Choices and cases are no steps of a path, neither up nor down.
func TestLeafrefThroughChoice(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
container c {
  leaf a { type leafref { path "../deep/x"; } }
  choice o { case p { choice q { case r { container deep { leaf x { type string; } leaf up { type leafref { path "../../a"; } } } } } }
    leaf short { type leafref { path "/c/deep/x"; } } }
}
choice top { leaf t { type leafref { path "../c/short"; } } }`))
	checkTargets(t, schema, map[string]string{
		"/m:c/a": "/m:c/o/p/q/r/deep/x", "/m:c/o/p/q/r/deep/up": "/m:c/a", "/m:c/o/short/short": "/m:c/o/p/q/r/deep/x", "/m:top/t/t": "/m:c/o/short/short",
	})
	oneModule("1.1", `container c { choice o { leaf a { type string; } } leaf b { type leafref { path "../o/a"; } } }`).
		check(t, yang.SeverityWarning, "m.yang unresolved_leafref path 2:81")
}

// Prefixes have the meaning of the file with the path, and names without one that
// of the node, whichever way it gets the type.
func TestLeafrefNames(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; } import t { prefix t; }
container c { leaf a { type string; } uses t:g; leaf typed { type t:here; } leaf other { type t:there; } }
augment "/x:c" { leaf a { type int8; } uses t:g; leaf typed { type t:here; } }`)).
		implement("n.yang", module("n", "1.1", `container c { leaf a { type boolean; } leaf written { type leafref { path "../a"; } } }`)).
		importOnly("t.yang", module("t", "1.1", `import n { prefix y; }
typedef here { type leafref { path "../a"; } } typedef there { type leafref { path "/y:c/y:a"; } }
grouping g { leaf grouped { type here; } leaf written { type leafref { path "../a"; } } leaf far { type there; } }`)).
		mustCompile(t)
	checkTargets(t, schema, map[string]string{
		"/m:c/grouped": "/m:c/a", "/m:c/written": "/m:c/a", "/m:c/typed": "/m:c/a", "/m:c/other": "/n:c/a", "/m:c/far": "/n:c/a",
		"/n:c/written":   "/n:c/a",
		"/n:c/m:grouped": "/n:c/m:a", "/n:c/m:written": "/n:c/m:a", "/n:c/m:typed": "/n:c/m:a",
	})

	step := schemaLeafType(t, schema, "/n:c/m:grouped").LeafrefPath().Steps[1]
	if step.Namespace != "urn:m" || step.Prefix != "" || step.Local != "a" {
		t.Errorf("step of the leaf = %+v, want a of urn:m", step)
	}
	step = schemaLeafType(t, schema, "/m:c/far").LeafrefPath().Steps[1]
	if step.Namespace != "urn:n" || step.Prefix != "y" || step.Local != "a" {
		t.Errorf("step of the leaf = %+v, want y:a of urn:n", step)
	}
	for td := range schema.Module("t").Typedefs() {
		path := td.Type().LeafrefPath()
		if path.Target != nil || td.Name() == "here" && path.Steps[1].Namespace != "" {
			t.Errorf("path of typedef %s = %+v, which no node has", td.Name(), path)
		}
	}
}

// In a grouping the prefix of its own module does not stand for the module that
// uses it, unlike a name without a prefix.
func TestLeafrefWithOwnPrefixInGrouping(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } container c { uses n:g; }`)).
		importOnly("n.yang", module("n", "1.1", `grouping g { leaf a { type string; } leaf b { type leafref { path "../n:a"; } } }`)).
		check(t, yang.SeverityWarning, "n.yang unresolved_leafref path 2:67")
}

func TestLeafrefPath(t *testing.T) {
	const raw = "../../m:l[k1 = current()/../a/m:b][m:k2=current( ) / .. /../c]/v"
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
list l { key "k1 k2"; leaf k1 { type string; } leaf k2 { type string; } leaf v { type string; } }
container d { leaf r { type leafref { path "`+raw+`"; } } leaf abs { type leafref { path "/l/v"; } } leaf s { type string; } }`))
	path := leafType(t, schema, "/m:d/r").LeafrefPath()
	describe := func(steps []yang.LeafrefStep) string {
		var all []string
		var visit func([]yang.LeafrefStep)
		visit = func(steps []yang.LeafrefStep) {
			for _, s := range steps {
				if s.Parent {
					all = append(all, "..")
				} else {
					all = append(all, fmt.Sprintf("{%s}%s:%s", s.Namespace, s.Prefix, s.Local))
				}
				for _, p := range s.Predicates {
					all = append(all, fmt.Sprintf("[{%s}%s", p.KeyNamespace, p.KeyLocal))
					visit(p.CurrentPath)
					all = append(all, "]")
				}
			}
		}
		visit(steps)
		return strings.Join(all, " ")
	}
	const want = "../.. {urn:m}m:l [{urn:m}k1 .. {urn:m}:a {urn:m}m:b ] [{urn:m}k2 .. .. {urn:m}:c ] {urn:m}:v"
	if got := describe(path.Steps); path.Raw != raw || path.Absolute || got != strings.Replace(want, "../..", ".. ..", 1) {
		t.Errorf("path = %q, %v, %s", path.Raw, path.Absolute, got)
	}
	if path.Target == nil || path.Target.SchemaPath() != "/m:l/v" {
		t.Errorf("target = %v, want /m:l/v", path.Target)
	}
	if path := leafType(t, schema, "/m:d/abs").LeafrefPath(); !path.Absolute || describe(path.Steps) != "{urn:m}:l {urn:m}:v" {
		t.Errorf("absolute path = %+v", path)
	}
	if path := leafType(t, schema, "/m:d/s").LeafrefPath(); path != nil {
		t.Errorf("path of a string = %+v, want nil", path)
	}
}

func TestLeafrefPredicates(t *testing.T) {
	const list = `list l { key "k n"; leaf k { type string; } leaf n { type string; } leaf v { type string; } }
container c { leaf w { type string; } } leaf i { type string; }
`
	for name, tt := range map[string]struct {
		path string
		ok   bool
	}{
		"one key":           {"/l[k = current()/../i]/v", true},
		"both keys":         {"/l[n = current()/../i][m:k = current()/../i]/v", true},
		"unresolved value":  {"/l[k = current()/../nothing]/v", true},
		"not a key":         {"/l[v = current()/../i]/v", false},
		"no such leaf":      {"/l[x = current()/../i]/v", false},
		"the same key":      {"/l[k = current()/../i][k = current()/../i]/v", false},
		"not a list":        {"/c[k = current()/../i]/w", false},
		"wrong and missing": {"/l[x = current()/../i]/y", false},
	} {
		t.Run(name, func(t *testing.T) {
			set := oneModule("1.1", list+`leaf r { type leafref { path "`+tt.path+`"; } }`)
			if tt.ok {
				set.mustCompile(t)
				return
			}
			checkTargets(t, set.check(t, yang.SeverityWarning, "m.yang unresolved_leafref path 4:30"), map[string]string{"/m:r": "-"})
		})
	}
}

func TestUnresolvedLeafref(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"no such sibling":        {`leaf a { type leafref { path "../b"; } }`, []string{"path 2:30"}},
		"no such top-level node": {`leaf a { type leafref { path "/b/c"; } }`, []string{"path 2:30"}},
		"child of a leaf":        {`leaf b { type string; } leaf a { type leafref { path "../b/c"; } }`, []string{"path 2:54"}},
		"child of anydata":       {`anyxml b; leaf a { type leafref { path "../b/c"; } }`, []string{"path 2:40"}},
		"container":              {`container b; leaf a { type leafref { path "../b"; } }`, []string{"path 2:43"}},
		"list":                   {`list l { key k; leaf k { type string; } } leaf a { type leafref { path "/l"; } }`, []string{"path 2:72"}},
		"above the top level":    {`leaf b { type string; } leaf a { type leafref { path "../../b"; } }`, []string{"path 2:54"}},
		"node of an rpc":         {`rpc r { input { leaf b { type string; } } } leaf a { type leafref { path "/r/b"; } }`, []string{"path 2:74"}},
		"instance not required":  {`typedef t { type leafref { path "/b"; } } leaf a { type t; }`, []string{"path 2:33"}},

		// An absolute path is wrong once, a relative one in each place.
		"absolute in a typedef": {`typedef t { type leafref { path "/b"; } } leaf a { type t; } container c { leaf d { type t; } }`, []string{"path 2:33"}},
		"relative in a typedef": {`typedef t { type leafref { path "../b"; } } leaf a { type t; } leaf e { type t; } container c { leaf d { type t; } } container f { leaf b { type string; } leaf d { type t; } }`,
			[]string{"path 2:33", "path 2:33"}},
		"unused typedef": {`typedef t { type leafref { path "/b"; } }`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				var want []string
				for _, w := range tt.want {
					want = append(want, "m.yang unresolved_leafref "+w)
				}
				if schema := oneModule(version, tt.body).check(t, yang.SeverityWarning, want...); schema == nil {
					t.Error("no schema under Tolerant")
				}
			}
		})
	}
	oneModule("1.1", `leaf a { type union { type string; type leafref { path "../b"; } type leafref { path "../c"; require-instance false; } } }`).
		check(t, yang.SeverityWarning, "m.yang unresolved_leafref path 2:56", "m.yang unresolved_leafref path 2:86")
}

// Related has the leaf if the path is that of a typedef.
func TestUnresolvedLeafrefOfTypedef(t *testing.T) {
	_, diags := oneModule("1.1", "typedef t { type leafref { path \"../b\"; } }\nleaf a { type t; }").compile(yang.PolicyStrict)
	if len(diags) != 1 || len(diags[0].Related) != 1 || diags[0].Related[0].Line != 3 {
		t.Errorf("diagnostics = %+v, want one that refers to the leaf", diags)
	}
}

func TestLeafrefToOtherModules(t *testing.T) {
	const m = `import n { prefix n; } leaf a { type leafref { path "/n:c/n:x"; } }`
	const n = `container c { leaf x { type string; } }`
	schema := newSet().implement("m.yang", module("m", "1", m)).implement("n.yang", module("n", "1.1", n)).mustCompile(t)
	checkTargets(t, schema, map[string]string{"/m:a": "/n:c/x"})

	newSet().implement("m.yang", module("m", "1", m)).importOnly("n.yang", module("n", "1", n+` augment "/n:c" { leaf y { type string; } }`)).
		check(t, yang.SeverityWarning, "m.yang unresolved_leafref path 2:53")

	// The path means the implemented revision, even if the import means another.
	schema = newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } leaf a { type leafref { path "/n:x"; } }`)).
		implement("n1.yang", module("n", "1.1", `revision 2020-01-01; leaf x { type string; }`)).
		importOnly("n2.yang", module("n", "1.1", `revision 2021-01-01;`)).
		mustCompile(t)
	checkTargets(t, schema, map[string]string{"/m:a": "/n:x"})
}

// The nodes of an import-only module are not in the schema, so nothing can be
// said about the paths in them.
func TestLeafrefsOfImportOnlyModule(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", ``)).
		importOnly("n.yang", module("n", "1.1", `leaf a { type string; } leaf b { type leafref { path "/n:a"; } } leaf c { type leafref { path "../d"; } }
grouping g { container e { leaf f { type leafref { path "../h"; } } } }`)).
		mustCompile(t)
}

func TestLeafrefToAugmentedNode(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `include s; container c { leaf r { type leafref { path "../d/x"; } } } augment "/c" { container d { leaf x { type string; } } }`)).
		unlisted("s.yang", submodule("s", "1.1", `augment "/own:c" { leaf z { type leafref { path "/own:c/own:r"; } } }`)).
		implement("n.yang", module("n", "1.1", `import m { prefix m; } augment "/m:c" { leaf y { type leafref { path "../m:d/m:x"; } } leaf own { type leafref { path "../y"; } } }`)).
		mustCompile(t)
	checkTargets(t, schema, map[string]string{"/m:c/r": "/m:c/d/x", "/m:c/z": "/m:c/r", "/m:c/n:y": "/m:c/d/x", "/m:c/n:own": "/m:c/n:y"})
}

func TestLeafrefsInOperations(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
leaf top { type string; }
rpc r {
  input { leaf a { type leafref { path "../b"; } } leaf b { type string; } leaf c { type leafref { path "/top"; } }
    leaf d { type leafref { path "../../top"; } } leaf e { type leafref { path "/r/b"; } } container f { leaf g { type leafref { path "../../b"; } } } }
  output { leaf a { type leafref { path "../b"; } } leaf b { type string; } }
}
container c {
  leaf x { type string; }
  action act { input { leaf a { type leafref { path "../../x"; } } leaf b { type leafref { path "/c/act/a"; } } } }
  notification n { leaf a { type leafref { path "../../x"; } } leaf b { type leafref { path "../a"; } } }
}
notification note { leaf a { type leafref { path "/note/b"; } } choice h { leaf b { type leafref { path "../../c/x"; } } } }`))
	checkTargets(t, schema, map[string]string{
		"/m:r/input/a": "/m:r/input/b", "/m:r/input/c": "/m:top", "/m:r/input/d": "/m:top", "/m:r/input/e": "/m:r/input/b",
		"/m:r/input/f/g": "/m:r/input/b", "/m:r/output/a": "/m:r/output/b",
		"/m:c/act/input/a": "/m:c/x", "/m:c/act/input/b": "/m:c/act/input/a", "/m:c/n/a": "/m:c/x", "/m:c/n/b": "/m:c/n/a",
		"/m:note/a": "/m:note/h/b/b", "/m:note/h/b/b": "/m:c/x",
	})

	// The parameters of another operation, or of the other direction, are not there.
	oneModule("1.1", `rpc r { input { leaf a { type string; } } output { leaf b { type leafref { path "../a"; } } } }
rpc s { input { leaf b { type leafref { path "/r/a"; } } leaf c { type leafref { path "../input/b"; } } } }`).
		check(t, yang.SeverityWarning, "m.yang unresolved_leafref path 2:81", "m.yang unresolved_leafref path 3:46", "m.yang unresolved_leafref path 3:87")
}

func TestLeafrefsInGroupings(t *testing.T) {
	// Each use has its own target, or a fault of its own.
	set := oneModule("1.1", `grouping g { leaf r { type leafref { path "../x"; } } }
container a { uses g; leaf x { type string; } }
container b { uses g; leaf x { type int8; } }`)
	schema := set.mustCompile(t)
	checkTargets(t, schema, map[string]string{"/m:a/r": "/m:a/x", "/m:b/r": "/m:b/x"})
	if a, b := leafType(t, schema, "/m:a/r").Effective().BuiltinKind(), leafType(t, schema, "/m:b/r").Effective().BuiltinKind(); a != yang.BuiltinString || b != yang.BuiltinInt8 {
		t.Errorf("effective kinds = %v and %v, want string and int8", a, b)
	}

	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"outside the grouping": {`grouping g { leaf r { type leafref { path "../x"; } } }
container a { uses g; } container b { uses g; } container c { uses g; leaf x { type string; } }`, []string{"path 2:43 3", "path 2:43 3"}},
		"inside the grouping": {`grouping g { container i { leaf r { type leafref { path "../x"; } } } }
container a { uses g; } container b { uses g; }`, []string{"path 2:57 3"}},
		"absolute": {`grouping g { leaf r { type leafref { path "/x"; } } }
container a { uses g; } container b { uses g; }`, []string{"path 2:43 3"}},

		"unused, inside":            {`grouping g { container i { leaf r { type leafref { path "../x"; } } } }`, []string{"path 2:57 "}},
		"unused, sibling":           {`grouping g { leaf r { type leafref { path "../x"; } } }`, nil},
		"unused, above":             {`grouping g { leaf r { type leafref { path "../../x/y"; } } }`, nil},
		"unused, to a container":    {`grouping g { container x; leaf r { type leafref { path "../x"; } } }`, []string{"path 2:56 "}},
		"unused, absolute":          {`grouping g { leaf r { type leafref { path "/x"; } } }`, nil},
		"unused, absolute prefixed": {`grouping g { leaf r { type leafref { path "/m:x"; } } }`, []string{"path 2:43 "}},
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := oneModule("1.1", tt.body).compile(yang.PolicyStrict)
			var got []string
			for _, d := range diags {
				got = append(got, fmt.Sprintf("%s %d:%d %s", d.Statement, d.Location.Line, d.Location.Column, strings.ReplaceAll(lines(d.UsesChain), "m.yang:", "")))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings = %q, want %q", got, tt.want)
			}
		})
	}
	// An unused grouping refers to a node, but not visibly.
	schema = oneModule("1.1", `leaf a { type string; } grouping g { leaf r { type leafref { path "/m:a"; } } }`).mustCompile(t)
	if got := referrers(t, schema, "/m:a"); got != "" {
		t.Errorf("ReferencedBy() = %q, want none", got)
	}
}

func TestLeafrefChains(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
typedef short { type string { length "1..9"; } }
typedef ref { type leafref { path "../c"; require-instance false; } }
leaf a { type leafref { path "../b"; } }
leaf b { type ref; }
leaf c { type leafref { path "../d"; } }
leaf d { type short { length "2..3"; } }
leaf u { type union { type leafref { path "../a"; } type int8; type leafref { path "../d"; } type inner; } }
typedef inner { type union { type leafref { path "../v"; } type leafref { path "../b"; } } }
leaf v { type leafref { path "../w"; } }
leaf w { type union { type boolean; type ref; } }
leaf typed { type inner; }`))
	for path, want := range map[string]string{"/m:a": "/m:b", "/m:b": "/m:c", "/m:c": "/m:d", "/m:u": "/m:a /m:d /m:v /m:b", "/m:v": "/m:w", "/m:w": "/m:c", "/m:typed": "/m:v /m:b"} {
		checkTargets(t, schema, map[string]string{path: want})
	}
	for _, path := range []string{"/m:a", "/m:b", "/m:c", "/m:d"} {
		if effective := leafType(t, schema, path).Effective(); effective.BuiltinKind() != yang.BuiltinString || lengths(effective) != "2..3" || effective.Effective() != effective {
			t.Errorf("%s: effective type = %v with lengths %q", path, effective.BuiltinKind(), lengths(effective))
		}
	}
	b := leafType(t, schema, "/m:b")
	if b.BuiltinKind() != yang.BuiltinLeafRef || b.RequireInstance() || levels(b) != "m:ref -" || b.LeafrefPath() != b.DerivedFrom().LeafrefPath() {
		t.Errorf("type of b = %v, levels %q", b.BuiltinKind(), levels(b))
	}

	kinds := func(typ *yang.Type) string {
		var all []string
		for member := range typ.Effective().UnionMembers() {
			all = append(all, fmt.Sprint(member.BuiltinKind(), "->", member.Effective().BuiltinKind()))
		}
		return strings.Join(all, " ")
	}
	const ref, str, union = yang.BuiltinLeafRef, yang.BuiltinString, yang.BuiltinUnion
	if got, want := kinds(leafType(t, schema, "/m:u")), fmt.Sprintf("%d->%d %d->%[3]d %[1]d->%[2]d %[4]d->%[4]d", ref, str, yang.BuiltinInt8, union); got != want {
		t.Errorf("members of u = %s, want %s", got, want)
	}
	if got, want := kinds(leafType(t, schema, "/m:typed")), fmt.Sprintf("%d->%d %d->%d", ref, union, ref, str); got != want {
		t.Errorf("members of typed = %s, want %s", got, want)
	}
	for path, want := range map[string]string{"/m:c": "/m:b /m:w", "/m:d": "/m:c /m:u", "/m:v": "/m:u /m:typed", "/m:b": "/m:a /m:u /m:typed"} {
		if got := referrers(t, schema, path); got != want {
			t.Errorf("ReferencedBy() of %s = %q, want %q", path, got, want)
		}
	}
}

// A leaf occurs once, however many members of its type refer to the target.
func TestReferencedByOnce(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1",
		`leaf a { type string; } leaf b { type union { type leafref { path "../a"; } type leafref { path "/a"; } } }`))
	if got := referrers(t, schema, "/m:a"); got != "/m:b" {
		t.Errorf("ReferencedBy() = %q, want one leaf", got)
	}
}

func TestLeafrefCycles(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"itself": {`leaf a { type leafref { path "../a"; } }`, []string{"path 2:30"}},
		"two":    {`leaf a { type leafref { path "../b"; } } leaf b { type leafref { path "../a"; } }`, []string{"path 2:71"}},
		"three, from outside": {`leaf x { type leafref { path "../b"; } } leaf a { type leafref { path "../b"; } } leaf b { type leafref { path "../c"; } } leaf c { type leafref { path "../a"; } }`,
			[]string{"path 2:71"}},
		"through a typedef": {`typedef t { type leafref { path "../a"; } } leaf a { type t; }`, []string{"path 2:33"}},
		"in a grouping":     {`grouping g { container c { leaf a { type leafref { path "../a"; } } } } container x { uses g; } container y { uses g; }`, []string{"path 2:57"}},
		"unused grouping":   {`grouping g { container c { leaf a { type leafref { path "../a"; } } } }`, []string{"path 2:57"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				var want []string
				for _, w := range tt.want {
					want = append(want, "m.yang leafref_cycle "+w)
				}
				oneModule(version, tt.body).checkErrors(t, want...)
			}
		})
	}
	oneModule("1.1", `leaf a { type union { type string; type leafref { path "../b"; } } } leaf b { type leafref { path "../a"; } }`).
		checkErrors(t, "m.yang leafref_cycle path 2:99")

	_, diags := oneModule("1.1", `leaf a { type leafref { path "../b"; } } leaf b { type leafref { path "../a"; } }`).compile(yang.PolicyStrict)
	if len(diags) != 1 || len(diags[0].Related) != 1 || diags[0].Related[0].Column != 25 {
		t.Errorf("diagnostics = %+v, want one that refers to the path of a", diags)
	}
}

// The text is all that is known about a path with deref().
func TestLeafrefDeref(t *testing.T) {
	const raw = "deref(../a)/../b"
	for _, version := range bothVersions {
		schema := oneModule(version, `leaf a { type string; } leaf b { type string; } leaf c { type leafref { path "`+raw+`"; } } typedef t { type leafref { path "`+raw+`"; } } leaf d { type t; } leaf e { type t; }`).
			check(t, yang.SeverityWarning, "m.yang leafref_deref_in_path path 2:134", "m.yang leafref_deref_in_path path 2:78")
		for _, leaf := range []string{"/m:c", "/m:d"} {
			typ := leafType(t, schema, leaf)
			if path := typ.LeafrefPath(); path.Raw != raw || len(path.Steps) != 0 || path.Target != nil || typ.Effective().BuiltinKind() != yang.BuiltinLeafRef {
				t.Errorf("%s: path = %+v, effective kind %v", leaf, path, typ.Effective().BuiltinKind())
			}
		}
	}
}

func TestUndeclaredPrefixInLeafref(t *testing.T) {
	for _, path := range []string{"/x:a", "/m:l[x:k = current()/../b]/v", "/m:l[k = current()/../x:b]/v"} {
		oneModule("1.1", `list l { key k; leaf k { type string; } leaf v { type string; } }
leaf a { type leafref { path "`+path+`"; } }`).checkErrors(t, "m.yang syntax_error path 3:30")
	}
}

// A target that another error can hide is not reported as missing.
func TestLeafrefBesideErrors(t *testing.T) {
	for name, tt := range map[string]struct{ body, want string }{
		"broken target":           {`leaf a { type leafref { path "../b"; } } leaf b;`, "syntax_error leaf 2:42"},
		"misspelled target":       {`leaf a { type leafref { path "../b"; } } leef b { type string; }`, "syntax_error leef 2:42"},
		"type of the target":      {`leaf a { type leafref { path "../b"; } } leaf b { type nothing; }`, "unknown_type type 2:56"},
		"target in a case":        {`container c { leaf a { type leafref { path "../b"; } } choice d { case e { leaf b; } } }`, "syntax_error leaf 2:76"},
		"target in a top choice":  {`leaf a { type leafref { path "/b"; } } choice d { leaf b; }`, "syntax_error leaf 2:51"},
		"unknown grouping":        {`container c { leaf a { type leafref { path "../b/c"; } } uses g; }`, "unknown_grouping uses 2:63"},
		"module without a file":   {`import absent { prefix x; } leaf a { type leafref { path "/x:b"; } }`, "missing_import import 2:8"},
		"submodule without file":  {`include absent; leaf a { type leafref { path "/b"; } }`, "missing_import include 2:9"},
		"augment without meaning": {`leaf a { type leafref { path "/c/b"; } } container c; augment "/x:c" { leaf b { type string; } }`, "syntax_error augment 2:63"},
		"key that is broken":      {`list l { key k; leaf k; leaf v { type string; } } leaf a { type leafref { path "/l[k = current()/../b]/v"; } }`, "syntax_error leaf 2:17"},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want) })
	}
}

// Nodes in one place share the types that they refer to others with, so that a
// large type costs its size only once.
func TestLargeLeafrefTypes(t *testing.T) {
	const count = 3000
	var chain, wide, many, cycle strings.Builder
	chain.WriteString(`leaf x { type string; } typedef t0 { type leafref { path "../x"; } } `)
	wide.WriteString(`leaf x { type string; } typedef t0 { type leafref { path "../x"; } } `)
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&chain, "typedef t%d { type t%d; } leaf l%[1]d { type t%[1]d; } ", i, i-1)
		fmt.Fprintf(&wide, "typedef t%d { type union { type t%d; type t%[2]d; } } ", i, i-1)
		fmt.Fprintf(&many, "leaf l%d { type leafref { path \"../l%d\"; } } ", i, i+1)
		fmt.Fprintf(&cycle, "leaf l%d { type leafref { path \"../l%d\"; } } ", i, i%count+1)
	}
	fmt.Fprintf(&wide, "leaf a { type t%d; }", count)
	fmt.Fprintf(&many, "leaf l%d { type string; }", count+1)
	for name, tt := range map[string]struct {
		body string
		want int // diagnostics
	}{"typedefs": {chain.String(), 0}, "unions": {wide.String(), 0}, "leaves": {many.String(), 0}, "cycle": {cycle.String(), 1}} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, diags := oneModule("1.1", tt.body).compile(yang.PolicyStrict)
			if len(diags) != tt.want {
				t.Errorf("%d diagnostics, want %d; the first is %+v", len(diags), tt.want, diags[:min(len(diags), 1)])
			}
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Errorf("compiled in %v", elapsed)
			}
		})
	}
}
