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
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// tree lists the schema paths of all nodes, each followed by those below it.
func tree(schema *yang.Schema) string {
	var paths []string
	var visit func(yang.Node)
	visit = func(n yang.Node) {
		paths = append(paths, n.SchemaPath())
		for _, child := range childrenOf(n) {
			visit(child)
		}
	}
	for n := range schema.SchemaChildren() {
		visit(n)
	}
	return strings.Join(paths, " ")
}

// lines writes locations as "file:line".
func lines(locations []yang.Location) string {
	var all []string
	for _, loc := range locations {
		all = append(all, fmt.Sprintf("%s:%d", loc.File, loc.Line))
	}
	return strings.Join(all, " ")
}

// checkChains compiles s under both policies and expects exactly the given
// errors, written as "file:line code [uses chain] <- related locations".
func (s *fileSet) checkChains(t *testing.T, want ...string) {
	t.Helper()
	for modeName, mode := range policyModes {
		schema, diags := s.compile(mode)
		var got []string
		for _, d := range diags {
			got = append(got, fmt.Sprintf("%s %v [%s] <- %s",
				lines([]yang.Location{d.Location}), d.Code, lines(d.UsesChain), lines(d.Related)))
			if d.Severity != yang.SeverityError {
				t.Errorf("%s: %+v is not an error", modeName, d)
			}
		}
		if schema != nil || !slices.Equal(got, want) {
			t.Errorf("%s: schema = %v, findings:\n%s\nwant:\n%s", modeName, schema != nil, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

func TestUsesInEveryPlace(t *testing.T) {
	const body = `
leaf first { type string; }
uses g;
leaf last { type string; }
container c { uses g; leaf last { type string; } }
list l { key a; unique b; leaf z { type string; } uses keyed; }
choice ch { case x { uses other; } }
grouping g { leaf a { type string; } container b { leaf a { type string; } } }
grouping keyed { leaf a { type string; } leaf b { type string; } }
grouping other { leaf o { type string; } }
grouping unused { leaf u { type string; } }`
	const want = "/m:first /m:a /m:b /m:b/a /m:last /m:c /m:c/a /m:c/b /m:c/b/a /m:c/last " +
		"/m:l /m:l/z /m:l/a /m:l/b /m:ch /m:ch/x /m:ch/x/o"
	for _, version := range bothVersions {
		schema := mustCompile(t, yang.PolicyStrict, moduleText(version, body))
		if got := tree(schema); got != want {
			t.Errorf("YANG %s: tree = %s\nwant %s", version, got, want)
		}
		list := mustFind(t, schema, "/m:l").(*yang.List)
		if got := names(list.Keys()); got != "a" {
			t.Errorf("keys = %q, want a", got)
		}
		if mustFind(t, schema, "/m:c/b/a").Parent() != mustFind(t, schema, "/m:c/b") {
			t.Error("an expanded node has the wrong parent")
		}
	}
}

func TestGroupingsAcrossFiles(t *testing.T) {
	for _, version := range bothVersions {
		schema := newSet().
			implement("m.yang", module("m", version, `import n { prefix x; } include s;
container top { uses x:outer; uses in-sub; }`)).
			unlisted("s.yang", submodule("s", version, `include r;
container sub { uses in-r; } grouping in-sub { leaf from-s { type string; } }`)).
			unlisted("r.yang", submodule("r", version, `grouping in-r { leaf from-r { type string; } }`)).
			importOnly("n.yang", module("n", version, `import o { prefix y; }
grouping outer { grouping local { leaf from-n { type string; } } container n { uses y:inner; uses local; } }`)).
			importOnly("o.yang", module("o", version, `grouping inner { leaf from-o { type string; } }`)).
			compileIncluding(t, version)
		if got, want := tree(schema), "/m:top /m:top/n /m:top/n/from-o /m:top/n/from-n /m:top/from-s /m:sub /m:sub/from-r"; got != want {
			t.Errorf("YANG %s: tree = %s\nwant %s", version, got, want)
		}
	}
}

// compileIncluding compiles s; in YANG 1.1 the module m must include r itself.
func (s *fileSet) compileIncluding(t *testing.T, version string) *yang.Schema {
	t.Helper()
	if version == "1.1" {
		text := string(s.files["m.yang"].Data)
		s.unlisted("m.yang", strings.Replace(text, "include s;", "include s; include r;", 1))
	}
	return s.mustCompile(t)
}

func TestGroupingScope(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"nested scopes", `container c { grouping g { leaf a { type string; } } container d { uses g; } }`, nil},
		{"outside its scope", `container c { grouping g; } uses g;`, []string{"unknown_grouping uses 34"}},
		{"of another grouping", `grouping g { grouping h; } uses h;`, []string{"unknown_grouping uses 33"}},
		{"separate scopes", `container c { grouping g; } container d { grouping g; }`, nil},
		{"same name as a typedef or node", `typedef g { type string; } grouping g { container g; } uses g;`, nil},
		{"twice in one scope", `grouping g; grouping g; uses g;`, []string{"syntax_error grouping 22 -> 1"}},
		{"shadows a higher one", `container c { grouping g; } grouping g;`, []string{"syntax_error grouping 24 -> 29"}},
		{"undeclared prefix", `uses x:g;`, []string{"syntax_error uses 6"}},
		{"unknown, in a grouping used twice", `grouping g { uses h; } container c { uses g; } container d { uses g; }`,
			[]string{"unknown_grouping uses 19"}},
		{"unknown, in an unused grouping", `grouping g { uses h; }`, []string{"unknown_grouping uses 19"}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

func TestGroupingsOfOtherFiles(t *testing.T) {
	t.Run("same name in a submodule", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", "include s;\ngrouping g;")).
			unlisted("s.yang", submodule("s", "1.1", "grouping g;")).
			checkErrors(t, "s.yang syntax_error grouping 2:10")
	})
	t.Run("missing in an import", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", "import n { prefix n; }\nuses n:g; container c { grouping g; }")).
			importOnly("n.yang", module("n", "1", "container c { grouping g; }")).
			checkErrors(t, "m.yang unknown_grouping uses 3:6")
	})
	t.Run("missing import is reported once", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", "import n { prefix n; }\nuses n:g { refine a { config true; } augment b { leaf c { type string; } } }\nlist l { key a; uses n:g; }")).
			checkErrors(t, "m.yang missing_import import 2:8")
	})
}

// In YANG 1.0 a file sees only the submodules that it includes itself, and a
// submodule does not see its module.
func TestGroupingVisibility(t *testing.T) {
	set := func(version string) *fileSet {
		return newSet().
			implement("m.yang", module("m", version, "include s; include r;\ngrouping of-m; uses of-s;")).
			unlisted("s.yang", submodule("s", version, "grouping of-s;\nuses of-m;")).
			unlisted("r.yang", submodule("r", version, "uses of-s;"))
	}
	set("1.1").checkErrors(t)
	set("1").checkErrors(t, "s.yang unknown_grouping uses 3:6", "r.yang unknown_grouping uses 2:6")
}

func TestCircularGroupings(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"itself", `grouping g { uses g; } uses g;`, []string{"syntax_error uses 19"}},
		{"through another", `grouping g { uses h; } grouping h { container c { uses g; } } uses g;`,
			[]string{"syntax_error uses 56 -> 14"}},
		{"unused", `grouping g { list l { key a; uses g; } }`, []string{"syntax_error uses 35"}},
		{"in an augment", `grouping g { uses h { augment c { uses g; } } } grouping h { container c; }`,
			[]string{"syntax_error uses 40"}},
		{"in a nested grouping", `grouping g { grouping h { uses g; } uses h; }`, []string{"syntax_error uses 32"}},
		{"in an action", `grouping g { action a { input { uses g; } } }`, []string{"syntax_error uses 38"}},
		{"two uses", `grouping g { container a { uses g; } container b { uses g; } }`,
			[]string{"syntax_error uses 33", "syntax_error uses 57"}},
		{"same grouping twice", `grouping g { container a { uses h; } container b { uses h; } } grouping h; uses g;`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

func TestLongGroupingChains(t *testing.T) {
	chain := func(length int, uses string) string {
		var b strings.Builder
		for i := range length {
			fmt.Fprintf(&b, "grouping g%d { "+uses+" }\n", i, i+1)
		}
		fmt.Fprintf(&b, "grouping g%d { leaf a { type string; } }\nuses g0;", length)
		return b.String()
	}
	mustFind(t, mustCompile(t, yang.PolicyStrict, moduleText("1", chain(500, "uses g%d;"))), "/m:a")
	for _, uses := range []string{"uses g%d;", "container c { uses g%d; }"} {
		schema, diags := compileText(t, yang.PolicyTolerant, moduleText("1", chain(20_000, uses)))
		if schema != nil || len(diags) != 1 || diags[0].Code != yang.CodeSyntaxError || diags[0].Statement != "uses" {
			t.Errorf("%s: schema = %v and %d diagnostics, want one SyntaxError for the depth", uses, schema != nil, len(diags))
		}
	}
}

// Names inside a grouping belong to where it is defined, although the using
// module has other definitions with the same names.
func TestNamesInGroupingResolveWhereDefined(t *testing.T) {
	const using = `import n { prefix p; }
import o { prefix q; }
typedef t { type int8; }
typedef local { type int8; }
grouping inner { leaf wrong { type t; } }
container c { typedef u { type int8; } uses p:g; leaf own { type t; } }`
	schema := newSet().
		implement("m.yang", module("m", "1.1", using)).
		implement("n.yang", module("n", "1.1", `import o { prefix p; } include s;
typedef t { type string; }
grouping g {
  typedef local { type boolean; }
  leaf a { type t; }
  leaf b { type p:t; }
  leaf c { type local; }
  leaf-list d { type union { type t; type n:t; } }
  leaf e { type u; }
  uses inner;
}`)).
		unlisted("s.yang", strings.Replace(submodule("s", "1.1", `typedef u { type uint8; } grouping inner { leaf right { type t; } }`), "belongs-to m", "belongs-to n", 1)).
		importOnly("o.yang", module("o", "1.1", `typedef t { type binary; }`)).
		mustCompile(t)
	for name, want := range map[string]string{
		"a": "n:t -", "b": "o:t -", "c": "n:local -", "e": "n:u -", "right": "n:t -", "own": "m:t -",
	} {
		if got := levels(leafType(t, schema, "/m:c/"+name)); got != want {
			t.Errorf("type of %s = %q, want %q", name, got, want)
		}
	}
	for member := range leafType(t, schema, "/m:c/d").UnionMembers() {
		if got := levels(member); got != "n:t -" {
			t.Errorf("type of a union member = %q, want n:t", got)
		}
	}
	if got := names(mustFind(t, schema, "/m:c").(*yang.Container).DataChildren()); got != "a b c d e right own" {
		t.Errorf("children = %q", got)
	}
}

func TestExpandedNodesTakeNamespaceOfUsingModule(t *testing.T) {
	const definitions = `
grouping outer { uses inner { refine base:list/base:value { default x; } } }
grouping inner {
  list list {
    key base:id;
    unique base:value;
    leaf id { type string; }
    leaf value { type string; }
    choice choice { default case; leaf case { type string; } }
  }
}`
	const text = `import base { prefix b; } container c { uses b:outer { augment list { leaf added { type string; } } } }`
	schema := newSet().
		implement("m.yang", module("m", "1.1", text)).
		implement("n.yang", module("n", "1", text)).
		implement("base.yang", module("base", "1.1", definitions)).
		mustCompile(t)
	for _, name := range []string{"m", "n"} {
		module := schema.Module(name)
		all := 0
		for _, n := range descendants(schema) {
			if n.Module() != module {
				continue
			}
			all++
			if n.Namespace() != module.Namespace() || n.QualifiedName() != name+":"+n.Name() {
				t.Errorf("%s: namespace = %q, qualified name = %q", n.SchemaPath(), n.Namespace(), n.QualifiedName())
			}
		}
		if all != 8 {
			t.Errorf("module %s has %d nodes, want 8", name, all)
		}
		list := mustFind(t, schema, "/"+name+":c/list").(*yang.List)
		if got := names(list.Keys()); got != "id" {
			t.Errorf("keys = %q, want id, although the grouping writes them with its own prefix", got)
		}
		for u := range list.Uniques() {
			if got := names(u.Leaves()); got != "value" {
				t.Errorf("unique leaves = %q, want value", got)
			}
		}
		choice := mustFindSchema[*yang.Choice](t, schema, "/"+name+":c/list/choice")
		if choice.DefaultCase() == nil || choice.DefaultCase().Module() != module {
			t.Errorf("default case = %v, want one of module %s", choice.DefaultCase(), name)
		}
	}
	if got := schema.Module("base"); names(got.SchemaChildren()) != "" {
		t.Errorf("the module of the grouping has nodes %q", names(got.SchemaChildren()))
	}
}

const refinedGrouping = `
grouping g {
  container box { presence "old"; description "old"; reference "old"; leaf deep { type string; } }
  leaf leaf { type string; default old; description "old"; reference "old"; }
  leaf-list leaf-list { type string; min-elements 1; max-elements 5; }
  list list { key k; min-elements 1; max-elements 5; leaf k { type string; } leaf v { type string; } }
  choice choice { default a; leaf a { type string; } case b { leaf in-b { type string; } } }
  anyxml anyxml;
  choice other { case c { leaf in-c { type string; } } }
}
`

// describe sums up the properties that a refine can change.
func describe(n yang.Node) string {
	text := fmt.Sprintf("%s|%s|%v", n.Description(), n.Reference(), n.Config())
	limits := func(e interface {
		MinElements() uint64
		MaxElements() (uint64, bool)
	}) {
		limit, bounded := e.MaxElements()
		text += fmt.Sprintf("|%d..%d %v", e.MinElements(), limit, bounded)
	}
	switch n := n.(type) {
	case *yang.Container:
		meaning, ok := n.Presence()
		text += fmt.Sprintf("|%s %v", meaning, ok)
	case *yang.Leaf:
		value, ok := n.Default()
		text += fmt.Sprintf("|%s %v|%v", value, ok, n.Mandatory())
	case *yang.LeafList:
		limits(n)
		text += "|" + strings.Join(slices.Collect(n.Defaults()), ",")
	case *yang.List:
		limits(n)
	case *yang.Choice:
		name := ""
		if n.DefaultCase() != nil {
			name = n.DefaultCase().Name()
		}
		text += fmt.Sprintf("|%s|%v", name, n.Mandatory())
	case *yang.AnyXML:
		text += fmt.Sprintf("|%v", n.Mandatory())
	}
	return text
}

// Each property is refined in one use, while the uses before and after it keep
// what the grouping says.
func TestRefineProperties(t *testing.T) {
	for _, tt := range []struct {
		target, properties string
		original, want     string
		versions           []string
	}{
		{"box", `presence "new"; config false; description "new"; reference "new";`, "old|old|true|old true", "new|new|false|new true", bothVersions},
		{"box", `must "leaf";`, "old|old|true|old true", "old|old|true|old true", bothVersions},
		{"box/deep", `config false; description "new";`, "||true| false|false", "new||false| false|false", bothVersions},
		{"leaf", `must "a"; default new; mandatory false;`, "old|old|true|old true|false", "old|old|true|new true|false", bothVersions},
		{"box/deep", `mandatory true;`, "||true| false|false", "||true| false|true", bothVersions},
		{"box/deep", `default new;`, "||true| false|false", "||true|new true|false", bothVersions},
		{"leaf-list", `min-elements 0; max-elements unbounded;`, "||true|1..5 true|", "||true|0..0 false|", bothVersions},
		{"leaf-list", `default a; default b; min-elements 0;`, "||true|1..5 true|", "||true|0..5 true|a,b", []string{"1.1"}},
		{"list", `config false; min-elements 2; max-elements 9;`, "||true|1..5 true", "||false|2..9 true", bothVersions},
		{"list", `must "k"; max-elements 3;`, "||true|1..5 true", "||true|1..3 true", bothVersions},
		{"choice", `default b;`, "||true|a|false", "||true|b|false", bothVersions},
		{"other", `mandatory true; description "new";`, "||true||false", "new||true||true", bothVersions},
		{"choice/a/a", `reference "new";`, "||true| false|false", "|new|true| false|false", bothVersions},
		{"choice/b/in-b", `if-feature f; description "new";`, "||true| false|false", "new||true| false|false", []string{"1.1"}},
		{"choice/b", `description "new";`, "||true", "new||true", bothVersions},
		{"anyxml", `must "a"; mandatory true;`, "||true|false", "||true|true", bothVersions},
	} {
		for _, version := range tt.versions {
			t.Run(tt.target+" "+tt.properties+"/"+version, func(t *testing.T) {
				schema := mustCompile(t, yang.PolicyStrict, moduleText(version, "feature f;"+refinedGrouping+
					`container before { uses g; } container c { uses g { refine "`+tt.target+`" { `+tt.properties+` } } } container after { uses g; }`))
				for parent, want := range map[string]string{"before": tt.original, "c": tt.want, "after": tt.original} {
					if got := describe(mustFindSchema[yang.Node](t, schema, "/m:"+parent+"/"+tt.target)); got != want {
						t.Errorf("%s: %s = %q, want %q", parent, tt.target, got, want)
					}
				}
			})
		}
	}
}

func TestRefinedConfigIsInherited(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1",
		refinedGrouping+`container c { uses g { refine list { config false; } } } container state { config false; uses g; }`))
	for path, want := range map[string]bool{"/m:c/leaf": true, "/m:c/list": false, "/m:c/list/v": false, "/m:state/list/v": false} {
		if got := mustFind(t, schema, path).Config(); got != want {
			t.Errorf("%s: Config() = %v, want %v", path, got, want)
		}
	}
}

// The outer refine has the last word on a node that an inner one refines.
func TestRefineOfNestedUses(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
grouping inner { leaf-list a { type string; default z; max-elements 9; } leaf b { type string; } }
grouping outer { container c { uses inner { refine a { default x; default y; max-elements 5; } refine b { default inner; } } } }
container one { uses outer { refine c/a { default w; } refine c/b { default outer; } } }
container two { uses outer; }
container three { uses inner; }`))
	for path, want := range map[string]string{
		"/m:one/c/a": "||true|0..5 true|w", "/m:one/c/b": "||true|outer true|false",
		"/m:two/c/a": "||true|0..5 true|x,y", "/m:two/c/b": "||true|inner true|false",
		"/m:three/a": "||true|0..9 true|z", "/m:three/b": "||true| false|false",
	} {
		if got := describe(mustFind(t, schema, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
}

func TestInvalidRefine(t *testing.T) {
	const grouping = `grouping g { container c { leaf a { type string; } } list l { key k; leaf k { type string; } } choice h { case x; } anydata d; } `
	for _, tt := range []struct {
		name string
		body string
		want []string // with columns relative to body
	}{
		{"unknown target", `uses g { refine b { config true; } }`, []string{"unknown_child_name refine 17"}},
		{"unknown target below a node", `uses g { refine c/b { config true; } }`, []string{"unknown_child_name refine 17"}},
		{"target below a leaf", `uses g { refine c/a/b { config true; } }`, []string{"unknown_child_name refine 17"}},
		{"target without its case", `container p { leaf a { type string; } uses g { refine a { config true; } } }`, []string{"unknown_child_name refine 55"}},
		{"target from another augment", `uses g { refine c/n { config true; } augment c { leaf n { type string; } } }`, []string{"unknown_child_name refine 17"}},
		{"undeclared prefix", `uses g { refine x:c { config true; } }`, []string{"syntax_error refine 17"}},
		{"presence of a leaf", `uses g { refine c/a { presence p; } }`, []string{"syntax_error presence 23"}},
		{"default of a container", `uses g { refine c { default p; } }`, []string{"syntax_error default 21"}},
		{"default of a list", `uses g { refine l { default p; } }`, []string{"syntax_error default 21"}},
		{"mandatory list", `uses g { refine l { mandatory true; } }`, []string{"syntax_error mandatory 21"}},
		{"limits of a leaf", `uses g { refine c/a { min-elements 1; max-elements 2; } }`, []string{"syntax_error min-elements 23", "syntax_error max-elements 39"}},
		{"must of a choice", `uses g { refine h { must "a"; } }`, []string{"syntax_error must 21"}},
		{"unknown default case", `uses g { refine h { default y; } }`, []string{"unknown_child_name default 29"}},
		{"config below state", `container s { config false; uses g { refine c/a { config true; } } }`, []string{"syntax_error config 58"}},
		{"limit out of range", `uses g { refine l { max-elements 18446744073709551616; } }`, []string{"syntax_error max-elements 34"}},
		{"in an unused grouping", `grouping u { uses g { refine b { config true; } } }`, []string{"unknown_child_name refine 30"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var want []string
			for _, finding := range tt.want {
				var code, keyword string
				var col int
				if _, err := fmt.Sscan(finding, &code, &keyword, &col); err != nil {
					t.Fatal(err)
				}
				want = append(want, fmt.Sprintf("%s %s %d", code, keyword, col+len(grouping)))
			}
			checkFindings(t, grouping+tt.body, want...)
		})
	}
}

// A leaf-list has no default in YANG 1.0, whatever the version of the grouping.
func TestRefinedLeafListDefaultByVersion(t *testing.T) {
	const uses = `import n { prefix n; } uses n:g { refine a { default x; } }`
	set := func(using, defining string) *fileSet {
		return newSet().implement("m.yang", module("m", using, uses)).
			importOnly("n.yang", module("n", defining, `grouping g { leaf-list a { type string; } }`))
	}
	set("1", "1.1").checkErrors(t, "m.yang syntax_error default 2:46")
	schema := set("1.1", "1").mustCompile(t)
	if got := slices.Collect(mustFind(t, schema, "/m:a").(*yang.LeafList).Defaults()); !slices.Equal(got, []string{"x"}) {
		t.Errorf("Defaults() = %q, want x", got)
	}
}

func TestAugmentsInUses(t *testing.T) {
	const grouping = `
grouping g { container c { leaf a { type string; } } list l { key k; leaf k { type string; } } choice h { case x { container in-x; } container y; } }
grouping more { leaf m1 { type string; } leaf m2 { type string; } }
container first { uses g; }
`
	const rest = "/m:last /m:last/c /m:last/c/a /m:last/l /m:last/l/k /m:last/h /m:last/h/x /m:last/h/x/in-x /m:last/h/y /m:last/h/y/y"
	unchanged := strings.ReplaceAll(rest, "/m:last", "/m:first")
	for name, tt := range map[string]struct{ augments, want string }{
		"one":     {`augment c { leaf b { type string; } }`, "/m:u /m:u/c /m:u/c/a /m:u/c/b /m:u/l /m:u/l/k /m:u/h /m:u/h/x /m:u/h/x/in-x /m:u/h/y /m:u/h/y/y"},
		"several": {`augment c { leaf b { type string; } } augment l { uses more; } augment c { leaf d { type string; } }`, "/m:u /m:u/c /m:u/c/a /m:u/c/b /m:u/c/d /m:u/l /m:u/l/k /m:u/l/m1 /m:u/l/m2 /m:u/h /m:u/h/x /m:u/h/x/in-x /m:u/h/y /m:u/h/y/y"},
		"choice and cases": {`augment h { case z { leaf z1 { type string; } } leaf short { type string; } } augment h/x { leaf x2 { type string; } } augment h/y/y { leaf y2 { type string; } }`,
			"/m:u /m:u/c /m:u/c/a /m:u/l /m:u/l/k /m:u/h /m:u/h/x /m:u/h/x/in-x /m:u/h/x/x2 /m:u/h/y /m:u/h/y/y /m:u/h/y/y/y2 /m:u/h/z /m:u/h/z/z1 /m:u/h/short /m:u/h/short/short"},
		"into another augment, in any order": {`augment c/n/o { leaf p { type string; } } augment c/n { container o; } augment c { container n; }`,
			"/m:u /m:u/c /m:u/c/a /m:u/c/n /m:u/c/n/o /m:u/c/n/o/p /m:u/l /m:u/l/k /m:u/h /m:u/h/x /m:u/h/x/in-x /m:u/h/y /m:u/h/y/y"},
		"with refine": {`refine c { config false; } augment c { leaf b { type string; } }`, "/m:u /m:u/c /m:u/c/a /m:u/c/b /m:u/l /m:u/l/k /m:u/h /m:u/h/x /m:u/h/x/in-x /m:u/h/y /m:u/h/y/y"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				for _, mode := range policyModes {
					schema := mustCompile(t, mode, moduleText(version, grouping+`container u { uses g { `+tt.augments+` } } container last { uses g; }`))
					if got, want := tree(schema), unchanged+" "+tt.want+" "+rest; got != want {
						t.Errorf("tree = %s\nwant %s", got, want)
					}
				}
			}
		})
	}
}

// The key of a list in a grouping can come from the place that uses it.
func TestAugmentInUsesAddsKey(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1",
		`grouping g { list l { key k; leaf a { type string; } } } uses g { augment l { leaf k { type string; } } }`))
	if got := names(mustFind(t, schema, "/m:l").(*yang.List).Keys()); got != "k" {
		t.Errorf("keys = %q, want k", got)
	}
}

func TestInvalidAugmentInUses(t *testing.T) {
	const grouping = `grouping g { container c; leaf a { type string; } choice h { case x; } } grouping e { leaf e { type string; } } `
	for _, tt := range []struct {
		name string
		body string
		want string
	}{
		{"target is a leaf", `uses g { augment a { leaf b { type string; } } }`, "syntax_error augment 18"},
		{"case outside a choice", `uses g { augment c { case b; } }`, "syntax_error case 22"},
		{"uses in a choice", `uses g { augment h { uses e; } }`, "syntax_error uses 22"},
		{"name in use", `grouping n { container o { leaf b { type string; } } } uses n { augment o { leaf b { type string; } } }`, "duplicate_child_name leaf 77 -> 28 -> 56"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parts := strings.Fields(tt.want)
			for i, part := range parts {
				var col int
				if _, err := fmt.Sscan(part, &col); err == nil {
					parts[i] = fmt.Sprint(col + len(grouping))
				}
			}
			checkFindings(t, grouping+tt.body, strings.Join(parts, " "))
		})
	}
	// YANG 1.0 has no choice as a shorthand case.
	schema, diags := compileText(t, yang.PolicyStrict, moduleText("1", grouping+`uses g { augment h { choice b; } }`))
	if schema != nil || len(diags) != 1 || diags[0].Code != yang.CodeSyntaxError || diags[0].Statement != "choice" {
		t.Errorf("choice in choice: diagnostics = %+v, want one SyntaxError", diags)
	}
}

func TestUnappliedAugmentInUses(t *testing.T) {
	const body = "grouping g { container c; }\nuses g { augment b { leaf x { type string; } } augment c { leaf y { type string; } } augment b/x { leaf z { type string; } } }"
	for _, schema := range checkTolerated(t, bothVersions, body, yang.CodeUnappliedAugment, "augment 3:18", "augment 3:94") {
		if got := tree(schema); got != "/m:c /m:c/y" {
			t.Errorf("tree = %s, want only the nodes of the other augment", got)
		}
	}
}

func TestLimitsAreSeparatePerUse(t *testing.T) {
	schema := newSet().
		implement("a.yang", module("a", "1.1", `import g { prefix g; } container c { uses g:g { refine l { min-elements 1; max-elements 2; } refine ll { max-elements 3; } } }`)).
		implement("b.yang", module("b", "1.1", `import g { prefix g; } container c { uses g:g; }`)).
		implement("c.yang", module("c", "1.1", `import g { prefix g; } container c { uses g:g { refine l { max-elements unbounded; } } }`)).
		importOnly("g.yang", module("g", "1.1", `grouping g { list l { key k; max-elements 7; leaf k { type string; } } leaf-list ll { type string; max-elements 7; } }`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/a:c/l": "||true|1..2 true", "/b:c/l": "||true|0..7 true", "/c:c/l": "||true|0..0 false",
		"/a:c/ll": "||true|0..3 true|", "/b:c/ll": "||true|0..7 true|", "/c:c/ll": "||true|0..7 true|",
	} {
		if got := describe(mustFind(t, schema, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
}

func TestProvenance(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; }
container c {
  leaf own { type string; }
  uses n:outer {
    augment box { leaf added { type string; } }
  }
}
container again {
  uses n:outer;
}`)).
		importOnly("n.yang", module("n", "1.1", `include s;
grouping outer {
  container box {
    uses inner {
      augment h { leaf short { type string; } }
    }
  }
}`)).
		unlisted("s.yang", strings.Replace(submodule("s", "1.1", `grouping inner { choice h { leaf x { type string; } } }`), "belongs-to m", "belongs-to n", 1)).
		mustCompile(t)
	n := schema.Module("n")
	for path, want := range map[string]string{
		"/m:c":                   " ",
		"/m:c/own":               " ",
		"/m:c/box":               "outer m.yang:5",
		"/m:c/box/added":         " ",
		"/m:c/box/h":             "inner n.yang:5 m.yang:5",
		"/m:c/box/h/x":           "inner n.yang:5 m.yang:5", // the implicit case
		"/m:c/box/h/x/x":         "inner n.yang:5 m.yang:5",
		"/m:c/box/h/short/short": "outer m.yang:5",
		"/m:again/box":           "outer m.yang:10",
		"/m:again/box/h/x/x":     "inner n.yang:5 m.yang:10",
		"/m:again/box/h/short":   "outer m.yang:10",
	} {
		p := mustFindSchema[yang.Node](t, schema, path).Provenance()
		if got := p.Grouping + " " + lines(p.UsesChain); got != want {
			t.Errorf("%s: provenance = %q, want %q", path, got, want)
		}
		if (p.GroupingModule == n) != (p.Grouping != "") || p.Grouping == "" && p.GroupingModule != nil {
			t.Errorf("%s: GroupingModule = %v", path, p.GroupingModule)
		}
	}

	// The location is where the node is written, and callers cannot change the chain.
	x := mustFindSchema[*yang.Leaf](t, schema, "/m:c/box/h/x/x")
	if loc := x.Location(); loc.File != "s.yang" || loc.Module != "n" {
		t.Errorf("Location() = %+v, want s.yang in n", loc)
	}
	if chain := x.Provenance().UsesChain; chain[0].Column != 5 || chain[0].Module != "n" {
		t.Errorf("UsesChain = %+v, want the uses keyword first", chain)
	}
	x.Provenance().UsesChain[0].Line = 0
	if x.Provenance().UsesChain[0].Line != 5 {
		t.Error("a caller changed the chain of the node")
	}
}

func TestExpansionsShareTypes(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1",
		`grouping g { leaf a { type string { length 5; } } } container c { uses g; } container d { uses g; }`))
	if mustFind(t, schema, "/m:c/a") == mustFind(t, schema, "/m:d/a") {
		t.Error("two uses have the same node")
	}
	if leafType(t, schema, "/m:c/a") != leafType(t, schema, "/m:d/a") {
		t.Error("two uses have different types")
	}
}

func TestDiagnosticsInGroupings(t *testing.T) {
	for name, tt := range map[string]struct {
		using, defining string // from line 2 of m.yang and n.yang on
		want            []string
	}{
		"type, reported for the first use": {
			"container c { uses n:g; }\ncontainer d { uses n:g; }", "grouping g {\nleaf a { type none; }\n}",
			[]string{"n.yang:3 unknown_type [m.yang:3] <- "},
		},
		"key, through two groupings": {
			"uses n:g;", "grouping g {\nuses h;\n}\ngrouping h {\nlist l { key k; leaf a { type string; } }\n}",
			[]string{"n.yang:6 unknown_child_name [n.yang:3 m.yang:3] <- "},
		},
		"unknown grouping in a grouping": {
			"uses n:g;", "grouping g {\nuses h;\n}",
			[]string{"n.yang:3 unknown_grouping [m.yang:3] <- "},
		},
		"refine in a grouping": {
			"uses n:g;", "grouping g {\nuses h {\nrefine a { config true; }\n}\n}\ngrouping h;",
			[]string{"n.yang:4 unknown_child_name [m.yang:3] <- "},
		},
		"refine at the use": {
			"uses n:g {\nrefine a { config true; }\n}", "grouping g;",
			[]string{"m.yang:4 unknown_child_name [] <- "},
		},
		"duplicate name within a grouping": {
			"container c { uses n:g; }\ncontainer d { uses n:g; }", "grouping g {\ncontainer a;\ncontainer a;\n}",
			[]string{"n.yang:4 duplicate_child_name [m.yang:3] <- n.yang:3"},
		},
		// Each use that is wrong for a reason of its own is reported.
		"duplicate name with a sibling of the uses": {
			"container c { container a;\nuses n:g; }\ncontainer d { container a;\nuses n:g; }\ncontainer e { uses n:g; }", "grouping g {\ncontainer a;\n}",
			[]string{"n.yang:3 duplicate_child_name [m.yang:4] <- m.yang:3", "n.yang:3 duplicate_child_name [m.yang:6] <- m.yang:5"},
		},
		"duplicate name of two uses": {
			"container c { uses n:g;\nuses n:h; }\ncontainer d { uses n:g;\nuses n:h; }", "grouping g {\ncontainer a;\n}\ngrouping h {\ncontainer a;\n}",
			[]string{"n.yang:6 duplicate_child_name [m.yang:4] <- n.yang:3 m.yang:3", "n.yang:6 duplicate_child_name [m.yang:6] <- n.yang:3 m.yang:5"},
		},
		"duplicate name after the uses": {
			"uses n:g;\ncontainer a;", "grouping g {\ncontainer a;\n}",
			[]string{"m.yang:4 duplicate_child_name [] <- n.yang:3 m.yang:3"},
		},
		"config below state": {
			"container c { config false;\nuses n:g; }\ncontainer d { config false;\nuses n:g; }\nuses n:g;", "grouping g {\nleaf a { type string; config true; }\n}",
			[]string{"n.yang:3 syntax_error [m.yang:4] <- ", "n.yang:3 syntax_error [m.yang:6] <- "},
		},
		"config below state within a grouping": {
			"container c { uses n:g; }\ncontainer d { uses n:g; }", "grouping g { container s { config false;\nleaf a { type string; config true; } }\n}",
			[]string{"n.yang:3 syntax_error [m.yang:3] <- "},
		},
	} {
		t.Run(name, func(t *testing.T) {
			newSet().
				implement("m.yang", module("m", "1.1", "import n { prefix n; }\n"+tt.using)).
				importOnly("n.yang", module("n", "1.1", tt.defining)).
				checkChains(t, tt.want...)
		})
	}
}

// Known fault in Arista EOS: the key names a leaf beside the list. Nothing uses
// the grouping, and the module has an augment.
func TestUnusedGroupingsAreChecked(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1", `grouping rcf-config {
leaf code { type string; }
}
grouping rcf-config-dir {
list config { key "name"; uses rcf-config; }
leaf name { type string; }
}
grouping outer { uses rcf-config-dir; }
augment "/m:c" { leaf x { type string; } }
container c;`)).
		checkChains(t, "m.yang:6 unknown_child_name [m.yang:9] <- ")
	checkFindings(t, `grouping a { leaf x { type string; } leaf x { type string; } }`, "duplicate_child_name leaf 38 -> 14")
	checkFindings(t, `rpc r { input { uses g; } } grouping g { leaf a { type none; } }`, "unknown_type type 56")
	// Whoever uses a grouping can complete it.
	checkFindings(t, `grouping a { list l { key k; leaf x { type string; } } } grouping b { uses a { augment l { leaf k { type string; } } } }`)
}

// The using module has other definitions with the same names.
func TestPatternsAndIdentitiesInGrouping(t *testing.T) {
	for _, version := range bothVersions {
		schema := newSet().
			implement("m.yang", module("m", version, `import n { prefix x; }
identity kind; typedef name { type string { pattern 'm+'; } }
container a { uses x:g; } container b { uses x:g; }`)).
			importOnly("n.yang", module("n", version, `identity kind;
typedef name { type string { pattern 'n+'; } }
grouping g { leaf id { type identityref { base kind; } } leaf text { type name { pattern '..'; } } }`)).
			mustCompile(t)
		for _, parent := range []string{"/m:a", "/m:b"} {
			bases := slices.Collect(leafType(t, schema, parent+"/id").Effective().IdentityBases())
			if len(bases) != 1 || bases[0].Name() != "kind" || bases[0].Module().Name() != "n" {
				t.Errorf("YANG %s: %s/id has the bases %v, want n:kind", version, parent, bases)
			}
			if got := raws(leafType(t, schema, parent+"/text").Effective()); !slices.Equal(got, []string{"n+", ".."}) {
				t.Errorf("YANG %s: %s/text has the patterns %q", version, parent, got)
			}
		}
	}
}

// A fault in a type inside a grouping is reported once, with the first use.
func TestTypeFaultsInGrouping(t *testing.T) {
	newSet().implement("m.yang", module("m", "1.1", `grouping g {
leaf id { type identityref { base gone; } }
}
container a { uses g; }
container b { uses g; }`)).
		checkChains(t, "m.yang:3 unknown_identity [m.yang:5] <- ")

	_, diags := newSet().implement("m.yang", module("m", "1.1", `grouping g {
leaf text { type string { pattern '('; } }
}
container a { uses g; }
container b { uses g; }`)).compile(yang.PolicyTolerant)
	if len(diags) != 1 || diags[0].Code != yang.CodePatternLenient || diags[0].Severity != yang.SeverityWarning || lines(diags[0].UsesChain) != "m.yang:5" {
		t.Errorf("findings = %+v, want one pattern_lenient warning with the first use", diags)
	}
}
