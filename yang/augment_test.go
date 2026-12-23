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
	"time"

	"github.com/sdcio/yang-go/yang"
)

// inEveryOrder calls check with s, its files listed in each possible order.
func (s *fileSet) inEveryOrder(check func(*fileSet)) {
	var choose func(chosen, rest []yang.ModuleInput)
	choose = func(chosen, rest []yang.ModuleInput) {
		if len(rest) == 0 {
			set := *s
			set.inputs = chosen
			check(&set)
		}
		for i := range rest {
			choose(append(slices.Clone(chosen), rest[i]), slices.Delete(slices.Clone(rest), i, i+1))
		}
	}
	choose(nil, s.inputs)
}

func sortedFields(text string) []string { return slices.Sorted(slices.Values(strings.Fields(text))) }

// The modules depend on each other against the order of their names, and
// module x states its augments against the order in which they can be applied.
func TestAugmentsInAnyModuleOrder(t *testing.T) {
	const want = "/z:top /z:top/own " +
		"/z:top/w:same /z:top/x:c /z:top/x:c/w:late /z:top/x:c/d /z:top/x:c/d/e /z:top/x:same " +
		"/z:top/y:a /z:top/y:a/x:b /z:top/y:a/x:b/w:c /z:top/y:a/x:b/w:c/leaf /z:top/y:same"
	for _, version := range bothVersions {
		newSet().
			implement("z.yang", module("z", version, `container top { leaf own { type string; } }`)).
			implement("y.yang", module("y", version, `import z { prefix z; }
augment "/z:top" { container a; leaf same { type string; } }`)).
			implement("x.yang", module("x", version, `import z { prefix z; } import y { prefix y; } include s;
augment "/z:top/x:c/x:d" { leaf e { type string; } }
augment "/z:top/x:c" { container d; }
augment "/z:top/y:a" { container b; }`)).
			unlisted("s.yang", strings.Replace(submodule("s", version, `import z { prefix other; }
augment "/other:top" { container c; leaf same { type string; } }`), "belongs-to m", "belongs-to x", 1)).
			implement("w.yang", module("w", version, `import z { prefix z; } import y { prefix y; } import x { prefix x; }
augment "/z:top/y:a/x:b/w:c" { leaf leaf { type string; } }
augment "/z:top/y:a/x:b" { container c; }
augment "/z:top/x:c" { leaf late { type string; } }
augment "/z:top" { leaf same { type string; } }`)).
			inEveryOrder(func(set *fileSet) {
				if got := tree(set.mustCompile(t)); got != want {
					t.Fatalf("%s: order %v: tree = %s\nwant %s", version, set.inputs, got, want)
				}
			})
	}
}

func TestAugmentedNodes(t *testing.T) {
	for _, version := range bothVersions {
		schema := newSet().
			implement("base.yang", module("base", version, `typedef t { type int8; }
container top { leaf own { type t; } container state { config false; } }
list l { key k; unique "c/u"; container c; }
augment "/base:l" { leaf k { type t; } }
augment "/base:l/base:c" { leaf u { type t; } }`)).
			implement("m.yang", module("m", version, `import base { prefix b; } import g { prefix g; }
typedef t { type string; }
augment "/b:top" {
  leaf own { type t; }
  container box { leaf in { type b:t; } uses local; }
  uses g:g { refine kept { description "refined"; } augment inner { leaf added { type t; } } }
}
grouping local { leaf from-local { type t; } }
augment "/b:top/b:state" { leaf counter { type t; } }
augment "/b:top/m:inner" { leaf more { type t; } }`)).
			importOnly("g.yang", module("g", version, `typedef t { type uint8; } grouping g { leaf kept { type t; } container inner; }`)).
			mustCompile(t)
		base, m := schema.Module("base"), schema.Module("m")

		for path, want := range map[string]struct {
			module *yang.Module
			adding *yang.Module
			kind   yang.BuiltinKind
			uses   string
		}{
			"/base:top/own":                  {base, nil, yang.BuiltinInt8, " "},
			"/base:l/k":                      {base, base, yang.BuiltinInt8, " "},
			"/base:l/c/u":                    {base, base, yang.BuiltinInt8, " "},
			"/base:top/m:own":                {m, m, yang.BuiltinString, " "},
			"/base:top/m:box/in":             {m, m, yang.BuiltinInt8, " "},
			"/base:top/m:box/from-local":     {m, m, yang.BuiltinString, "local m.yang:6"},
			"/base:top/m:kept":               {m, m, yang.BuiltinUint8, "g m.yang:7"},
			"/base:top/m:inner/added":        {m, m, yang.BuiltinString, " "},
			"/base:top/m:inner/more":         {m, m, yang.BuiltinString, " "},
			"/base:top/state/m:counter":      {m, m, yang.BuiltinString, " "},
			"/base:top/m:box/m:in":           {m, m, yang.BuiltinInt8, " "},
			"/base:top/base:state/m:counter": {m, m, yang.BuiltinString, " "},
		} {
			leaf := mustFind(t, schema, path).(*yang.Leaf)
			p := leaf.Provenance()
			if leaf.Module() != want.module || leaf.Namespace() != want.module.Namespace() || p.AugmentingModule != want.adding {
				t.Errorf("%s: module %s, namespace %q, augmenting module %v", path, leaf.Module().Name(), leaf.Namespace(), p.AugmentingModule)
			}
			if got := leaf.Type().Effective().BuiltinKind(); got != want.kind {
				t.Errorf("%s: type = %v, want %v", path, got, want.kind)
			}
			if got := p.Grouping + " " + lines(p.UsesChain); got != want.uses {
				t.Errorf("%s: uses = %q, want %q", path, got, want.uses)
			}
		}

		top := mustFind(t, schema, "/base:top").(*yang.Container)
		if own := top.DataChild("urn:m", "own"); own == nil || own == top.DataChild("urn:base", "own") || own.Parent() != yang.Node(top) {
			t.Errorf("the augmented leaf own is %v", own)
		}
		if got := len(top.DataChildrenByName("own")); got != 2 {
			t.Errorf("%d nodes with the name own, want 2", got)
		}
		if top.Provenance().AugmentingModule != nil {
			t.Error("the target has an augmenting module")
		}
		if got := mustFind(t, schema, "/base:top/m:kept").Description(); got != "refined" {
			t.Errorf("description = %q, want that of the refine", got)
		}
		if mustFind(t, schema, "/base:top/state/m:counter").Config() || !mustFind(t, schema, "/base:top/m:own").Config() {
			t.Error("added nodes do not inherit config from the target")
		}
		l := mustFind(t, schema, "/base:l").(*yang.List)
		if got := names(l.Keys()); got != "k" {
			t.Errorf("keys = %q, want the augmented leaf", got)
		}
		for unique := range l.Uniques() {
			if got := names(unique.Leaves()); got != "u" {
				t.Errorf("unique leaves = %q, want the augmented leaf", got)
			}
		}
		if got := names(m.SchemaChildren()); got != "" {
			t.Errorf("top level of m = %q, want nothing", got)
		}
	}
}

func TestAugmentChoice(t *testing.T) {
	const base = `container c { choice h { case a { leaf in-a { type string; } } leaf short { type string; } } }`
	for _, version := range bothVersions {
		set := newSet().implement("base.yang", module("base", version, base)).
			implement("m.yang", module("m", version, `import base { prefix b; }
augment "/b:c/b:h/m:extra/m:inner" { leaf z { type string; } }
augment "/b:c/b:h" { case a { leaf x { type string; } } case extra { container inner; } leaf brief { type string; } container box; }
augment "/b:c/b:h/b:short" { leaf beside { type string; } }
augment "/b:c/b:h/b:a" { choice nested { case n { leaf deep { type string; } } } }
augment "/b:c/b:h/m:brief" { leaf after { type string; } }`))
		set.inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			const want = "/base:c /base:c/h /base:c/h/a /base:c/h/a/in-a /base:c/h/a/m:nested /base:c/h/a/m:nested/n /base:c/h/a/m:nested/n/deep " +
				"/base:c/h/short /base:c/h/short/short /base:c/h/short/m:beside " +
				"/base:c/h/m:a /base:c/h/m:a/x /base:c/h/m:extra /base:c/h/m:extra/inner /base:c/h/m:extra/inner/z " +
				"/base:c/h/m:brief /base:c/h/m:brief/brief /base:c/h/m:brief/after /base:c/h/m:box /base:c/h/m:box/box"
			if got := tree(schema); got != want {
				t.Errorf("%s: tree = %s\nwant %s", version, got, want)
			}
			if got := names(mustFind(t, schema, "/base:c").(*yang.Container).DataChildren()); got != "in-a deep short beside x inner brief after box" {
				t.Errorf("%s: data children = %q", version, got)
			}
			brief := mustFindSchema[*yang.Case](t, schema, "/base:c/h/m:brief")
			if m := schema.Module("m"); !brief.Implicit() || brief.Module() != m || brief.Provenance().AugmentingModule != m ||
				mustFind(t, schema, "/base:c/m:brief").Provenance().AugmentingModule != m {
				t.Errorf("%s: shorthand case = %+v, want an implicit case of m", version, brief)
			}
			if mustFindSchema[*yang.Case](t, schema, "/base:c/h/m:extra").Implicit() {
				t.Errorf("%s: the written case is implicit", version)
			}
		})
	}

	// YANG 1.0 has no choice as a shorthand case. The version of the augmenting
	// module counts.
	for _, tt := range []struct{ base, augmenting, want string }{
		{"1", "1", "m.yang syntax_error choice 3:20"}, {"1.1", "1", "m.yang syntax_error choice 3:20"}, {"1", "1.1", ""}, {"1.1", "1.1", ""},
	} {
		set := newSet().implement("base.yang", module("base", tt.base, `choice h { case a; }`)).
			implement("m.yang", module("m", tt.augmenting, "import base { prefix b; }\naugment \"/b:h\" {   choice n { case b; } }"))
		if tt.want == "" {
			set.mustCompile(t)
		} else {
			set.checkErrors(t, tt.want)
		}
	}
}

func TestInvalidAugment(t *testing.T) {
	const base = `container c; leaf a { type string; } choice h { case x; } grouping e { leaf e { type string; } } `
	for name, tt := range map[string]struct {
		body string
		want string
	}{
		"target is a leaf":       {`augment "/m:a" { leaf b { type string; } }`, "syntax_error augment 9"},
		"below a leaf":           {`augment "/m:a/m:b" { leaf b { type string; } }`, "unapplied_augment augment 9"},
		"case outside a choice":  {`augment "/m:c" { case b; }`, "syntax_error case 18"},
		"uses in a choice":       {`augment "/m:h" { uses e; }`, "syntax_error uses 18"},
		"undeclared prefix":      {`augment "/x:c" { uses e; }`, "syntax_error augment 9"},
		"unknown type":           {`augment "/m:c" { leaf b { type t; } }`, "unknown_type type 32"},
		"unknown grouping":       {`augment "/m:c" { uses g; }`, "unknown_grouping uses 23"},
		"name in use":            {`augment "/m:c" { leaf b { type string; } } augment "/m:c" { leaf b { type string; } }`, "duplicate_child_name leaf 61 <- 18"},
		"name in use in a case":  {`augment "/m:h" { leaf c { type string; } }`, "duplicate_child_name leaf 18"},
		"config below state":     {`augment "/m:c" { container s { config false; } } augment "/m:c/m:s" { leaf b { type string; config true; } }`, "syntax_error config 100"},
		"unknown key in augment": {`augment "/m:c" { list l { key k; leaf b { type string; } } }`, "unknown_child_name key 31"},
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := oneModule("1.1", base+"\n"+tt.body).compile(yang.PolicyStrict)
			var got string
			for _, d := range diags {
				got += fmt.Sprintf("%v %s %d", d.Code, d.Statement, d.Location.Column)
				for _, related := range d.Related {
					if related.Line == d.Location.Line {
						got += fmt.Sprintf(" <- %d", related.Column)
					}
				}
			}
			if got != tt.want {
				t.Errorf("findings = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAugmentsOfImportOnlyModulesAreIgnored(t *testing.T) {
	for _, version := range bothVersions {
		// Nothing is reported about the ignored augments, nor about nodes that the
		// module itself expects from them.
		newSet().
			implement("base.yang", module("base", version, `container top;`)).
			importOnly("i.yang", module("i", version, `import base { prefix b; }
augment "/b:top" { leaf ignored { type string; } }
augment "/b:gone" { leaf ignored { type string; } }
augment "/i:l" { leaf k { type string; } }
list l { key k; leaf other { type string; } }`)).
			inEveryOrder(func(set *fileSet) {
				if got := tree(set.mustCompile(t)); got != "/base:top" {
					t.Errorf("%s: tree = %s, want no augmented node", version, got)
				}
			})
	}
}

// Of several implemented revisions only the kept one adds its nodes.
func TestAugmentsOfOlderRevisionAreIgnored(t *testing.T) {
	newSet().
		implement("base.yang", module("base", "1.1", `container top;`)).
		implement("old.yang", module("m", "1.1", `import base { prefix b; } revision 2020-01-01; augment "/b:top" { leaf old { type string; } }`)).
		implement("new.yang", module("m", "1.1", `import base { prefix b; } revision 2021-01-01; augment "/b:top" { leaf new { type string; } }`)).
		inEveryOrder(func(set *fileSet) {
			if got := tree(set.check(t, yang.SeverityWarning, "old.yang duplicate_implemented_revision module 1:1")); got != "/base:top /base:top/m:new" {
				t.Errorf("tree = %s, want only the node of the newest revision", got)
			}
		})
}

// An import finds the newest revision, but the nodes are those of the
// implemented one.
func TestAugmentOlderImplementedRevision(t *testing.T) {
	newSet().
		implement("old.yang", module("base", "1.1", `revision 2020-01-01; container top;`)).
		importOnly("new.yang", module("base", "1.1", `revision 2021-01-01; container top; container added;`)).
		implement("m.yang", module("m", "1.1", `import base { prefix b; }
augment "/b:top" { leaf a { type string; } }
augment "/b:added" { leaf a { type string; } }`)).
		inEveryOrder(func(set *fileSet) {
			if got := tree(set.check(t, yang.SeverityWarning, "m.yang unapplied_augment augment 4:9")); got != "/base:top /base:top/m:a" {
				t.Errorf("tree = %s, want the node in the implemented revision", got)
			}
		})
}

func TestUnappliedAugment(t *testing.T) {
	for _, version := range bothVersions {
		newSet().
			implement("base.yang", module("base", version, `container top { leaf a { type string; } } container beside { container inner; }`)).
			importOnly("i.yang", module("i", version, `container only;`)).
			implement("m.yang", module("m", version, `import base { prefix b; } import i { prefix i; }
augment "/b:gone" { container x; }
augment "/b:gone/m:x" { leaf y { type string; } }
augment "/b:top/b:inner" { leaf y { type string; } }
augment "/m:top" { leaf y { type string; } }
augment "/i:only" { leaf y { type string; } }
augment "/b:top" { leaf applied { type string; } }`)).
			inEveryOrder(func(set *fileSet) {
				schema := set.check(t, yang.SeverityWarning,
					"m.yang unapplied_augment augment 3:9", "m.yang unapplied_augment augment 6:9", "m.yang unapplied_augment augment 7:9",
					"m.yang unapplied_augment augment 4:9", "m.yang unapplied_augment augment 5:9")
				if got := strings.Join(sortedFields(tree(schema)), " "); got != "/base:beside /base:beside/inner /base:top /base:top/a /base:top/m:applied" {
					t.Errorf("%s: tree = %s, want only the nodes of the other augment", version, got)
				}
			})
	}
}

func TestAugmentMandatoryCrossModule(t *testing.T) {
	const mandatoryLeaf = `leaf a { type string; mandatory true; }`
	for name, tt := range map[string]struct {
		body     string // of module m, starting on line 3
		v10, v11 bool   // is reported
	}{
		"leaf":                         {`augment "/b:c" { ` + mandatoryLeaf + ` }`, true, true},
		"choice":                       {`augment "/b:c" { choice a { mandatory true; case x; } }`, true, true},
		"anyxml":                       {`augment "/b:c" { anyxml a { mandatory true; } }`, true, true},
		"list":                         {`augment "/b:c" { list a { key k; min-elements 1; leaf k { type string; } } }`, true, true},
		"leaf-list":                    {`augment "/b:c" { leaf-list a { type string; min-elements 2; } }`, true, true},
		"in containers":                {`augment "/b:c" { container x { container y { ` + mandatoryLeaf + ` } } }`, true, true},
		"from a grouping":              {`grouping g { container x { ` + mandatoryLeaf + ` } } augment "/b:c" { uses g; }`, true, true},
		"made by a refine":             {`grouping g { leaf a { type string; } } augment "/b:c" { uses g { refine a { mandatory true; } } }`, true, true},
		"to a case":                    {`augment "/b:c/b:h/b:x" { ` + mandatoryLeaf + ` }`, true, true},
		"with when":                    {`augment "/b:c" { when "b:l"; ` + mandatoryLeaf + ` }`, true, false},
		"when on the leaf":             {`augment "/b:c" { leaf a { when "b:l"; type string; mandatory true; } }`, true, true},
		"with if-feature":              {`feature f; augment "/b:c" { if-feature f; ` + mandatoryLeaf + ` }`, true, true},
		"state data":                   {`augment "/b:c" { leaf a { type string; config false; mandatory true; } }`, true, false},
		"to state data":                {`augment "/b:s" { ` + mandatoryLeaf + ` }`, true, false},
		"not mandatory":                {`augment "/b:c" { leaf a { type string; mandatory false; } leaf-list d { type string; min-elements 0; } }`, false, false},
		"in a container with presence": {`augment "/b:c" { container x { presence "p"; ` + mandatoryLeaf + ` } }`, false, false},
		"in a list":                    {`augment "/b:c" { list l { key a; ` + mandatoryLeaf + ` } }`, false, false},
		"in a new case":                {`augment "/b:c/b:h" { case n { ` + mandatoryLeaf + ` } }`, false, false},
		"as a shorthand case":          {`augment "/b:c/b:h" { ` + mandatoryLeaf + ` }`, false, false},
		"to its own node":              {`container own; augment "/m:own" { ` + mandatoryLeaf + ` }`, false, false},
		"to its own augmented node":    {`augment "/b:c" { container own; } augment "/b:c/m:own" { ` + mandatoryLeaf + ` }`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			for version, reported := range map[string]bool{"1": tt.v10, "1.1": tt.v11} {
				set := newSet().
					implement("base.yang", module("base", version, `container c { leaf l { type string; } choice h { case x; } } container s { config false; }`)).
					implement("m.yang", module("m", version, "import base { prefix b; }\n"+tt.body))
				if !reported {
					set.mustCompile(t)
					continue
				}
				column := strings.Index(tt.body, `"/b:`) + 1
				schema := set.check(t, yang.SeverityWarning, fmt.Sprintf("m.yang augment_mandatory_cross_module augment 3:%d", column))
				if !strings.Contains(tree(schema), "/m:") {
					t.Errorf("%s: tree = %s, want the added nodes", version, tree(schema))
				}
			}
		})
	}
}

// The finding names all mandatory nodes, and only those of the augment itself.
func TestAugmentMandatoryNodesAreRelated(t *testing.T) {
	_, diags := newSet().
		implement("base.yang", module("base", "1.1", `container c;`)).
		implement("m.yang", module("m", "1.1", `import base { prefix b; }
augment "/b:c" {
  container x {
    leaf a { type string; mandatory true; }
    leaf b { type string; }
  }
  leaf-list c { type string; min-elements 1; }
}`)).
		implement("n.yang", module("n", "1.1", `import base { prefix b; } import m { prefix m; }
augment "/b:c/m:x" { leaf d { type string; mandatory true; } }`)).
		compile(yang.PolicyTolerant)
	var got []string
	for _, d := range diags {
		got = append(got, located(d)+" <- "+lines(d.Related))
	}
	want := []string{
		"m.yang augment_mandatory_cross_module augment 3:9 <- m.yang:5 m.yang:8",
		"n.yang augment_mandatory_cross_module augment 3:9 <- n.yang:3",
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings = %q, want %q", got, want)
	}
}

// What an error leaves open about nodes does not make the augments and names
// that need them wrong.
func TestBrokenNodesCauseNoFurtherAugmentErrors(t *testing.T) {
	for name, tt := range map[string]struct{ body, want string }{
		"target":                      {`augment "/m:c" { leaf a { type string; } } container c x;`, "container 2:56"},
		"unnamed target":              {`augment "/m:c" { leaf a { type string; } } container;`, "container 2:44"},
		"misspelled target":           {`augment "/m:c" { leaf a { type string; } } contaner c;`, "contaner 2:44"},
		"inner target":                {`augment "/m:c/m:d" { leaf a { type string; } } container c { container d x; }`, "container 2:74"},
		"target in a grouping":        {`augment "/m:d" { leaf a { type string; } } uses g; grouping g { container d x; }`, "container 2:77"},
		"rpc":                         {`augment "/m:r/m:input" { leaf a { type string; } } rpc r x;`, "rpc 2:58"},
		"target in another augment":   {`augment "/m:c/m:d" { leaf a { type string; } } augment "/m:c" { container d x; } container c;`, "container 2:77"},
		"augment":                     {`augment "/m:c/m:d" { leaf a { type string; } } augment "/m:c" x { container d; } container c;`, "augment 2:63"},
		"misspelled augment":          {`augment "/m:c/m:d" { leaf a { type string; } } augmnt "/m:c" { container d; } container c;`, "augmnt 2:48"},
		"augment without target":      {`augment "/m:c/m:d" { leaf a { type string; } } augment { container d; } container c;`, "augment 2:48"},
		"augment of an augment":       {`augment "/m:c/m:d/m:e" { leaf a { type string; } } augment "/m:c/m:d" x { container e; } augment "/m:c" { container d; } container c;`, "augment 2:71"},
		"augment with other prefix":   {`augment "/m:c/m:d" { leaf a { type string; } } augment "/x:c" { container d; } container c;`, "augment 2:56"},
		"invalid augment":             {`augment "/m:c/m:d" { leaf a { type string; } } augment "/m:c" { container d; case e; } container c;`, "case 2:78"},
		"augment of a leaf":           {`augment "/m:c/m:d" { leaf a { type string; } } augment "/m:c" { container d; } leaf c { type string; }`, "augment 2:56"},
		"key":                         {`list l { key k; leaf a { type string; } } augment "/m:l" x { leaf k { type string; } }`, "augment 2:58"},
		"key in a misspelled augment": {`list l { key k; leaf a { type string; } } augmnt "/m:l" { leaf k { type string; } }`, "augmnt 2:43"},
		"unique":                      {`list l { unique a/b; config false; container a; } augment "/m:l/m:a" { leaf b x; }`, "leaf 2:79"},
		"default case":                {`choice h { default k; case a; } augment { case k; }`, "augment 2:33"},
		"swallowed augment":           {`description "d" augment "/m:c" { container d; } container c; augment "/m:c/m:d" { leaf a { type string; } }`, "description 2:17"},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, "syntax_error "+tt.want) })
	}
}

// Problems that no broken statement can explain are still reported.
func TestAugmentProblemsBesideErrors(t *testing.T) {
	const augment = `augment "/m:c/m:d" { leaf a { type string; } } `
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"other node":            {`container c { leaf e x; } ` + augment, []string{"syntax_error leaf 2:22", "unapplied_augment augment 2:35"}},
		"node elsewhere":        {`container c; container e { leaf d x; } ` + augment, []string{"syntax_error leaf 2:35", "unapplied_augment augment 2:48"}},
		"augment of other node": {`container c; container e; augment "/m:e" x { container d; } ` + augment, []string{"syntax_error augment 2:42", "unapplied_augment augment 2:69"}},
		"beside an augment":     {`list l { key k; leaf a { type string; } } container c; augment "/m:c" { leaf k { type string; } }`, []string{"unknown_child_name key 2:14"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				_, diags := oneModule(version, tt.body).compile(yang.PolicyStrict)
				var got []string
				for _, d := range diags {
					got = append(got, finding(d))
				}
				if !slices.Equal(got, tt.want) {
					t.Errorf("%s: findings = %q, want %q", version, got, tt.want)
				}
			}
		})
	}
}

func TestAugmentsAcrossBrokenFiles(t *testing.T) {
	const augment = `augment "/b:top/b:c" { leaf a { type string; } }`
	const user = "import base { prefix b; }\n" + augment
	for name, tt := range map[string]struct {
		base string
		want []string
	}{
		"missing submodule": {module("base", "1.1", `include absent; container top;`), []string{"base.yang missing_import include 2:9"}},
		"broken file":       {`module base { namespace "urn:base"; prefix base;`, []string{"base.yang syntax_error module 1:49"}},
		"broken elsewhere":  {module("base", "1.1", `container top; leaf x;`), []string{"base.yang syntax_error leaf 2:16", "m.yang unapplied_augment augment 3:9"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := newSet().implement("base.yang", tt.base).implement("m.yang", module("m", "1.1", user)).compile(yang.PolicyStrict)
			var got []string
			for _, d := range diags {
				got = append(got, located(d))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings = %q, want %q", got, tt.want)
			}
		})
	}
	newSet().implement("m.yang", module("m", "1.1", "import absent { prefix b; }\n"+augment)).
		checkErrors(t, "m.yang missing_import import 2:8")
	// The top level of one module says nothing about that of another.
	_, diags := newSet().implement("n.yang", module("n", "1.1", `container;`)).
		implement("m.yang", module("m", "1.1", `augment "/m:c" { leaf a { type string; } }`)).compile(yang.PolicyStrict)
	if len(diags) != 2 || located(diags[1]) != "m.yang unapplied_augment augment 2:9" {
		t.Errorf("diagnostics = %+v, want the missing target as well", diags)
	}
}

// An augment without nodes has no effect, so its target can be a leaf. Arista
// EOS uses such augments to describe leaves.
func TestEmptyAugmentOfLeaf(t *testing.T) {
	checkTolerated(t, bothVersions, `leaf a { type string; } augment "/m:a" { description "d"; }`, yang.CodeEmptyAugment, "augment 2:25")
}

// The time for many augments must not grow with the square of their number.
func TestManyAugments(t *testing.T) {
	const count = 10000
	var beside, missing, inside, chain strings.Builder
	for i := range count {
		fmt.Fprintf(&beside, "augment \"/m:c\" { leaf l%d { type string; } }\n", i)
		fmt.Fprintf(&missing, "augment \"/m:c/m:d%d\" { leaf l { type string; } }\n", i)
		fmt.Fprintf(&inside, "container c%d; augment \"/m:p/m:c%d\" { leaf l { type string; } }\n", i, i)
	}
	containers, augments := "", ""
	for _, line := range strings.Split(strings.TrimSpace(inside.String()), "\n") {
		container, augment, _ := strings.Cut(line, "; ")
		containers, augments = containers+container+";\n", augments+augment+"\n"
	}
	const depth = 300
	for i := range depth {
		var path strings.Builder
		for j := range depth - i {
			fmt.Fprintf(&path, "/m:n%d", j)
		}
		fmt.Fprintf(&chain, "augment %q { container n%d; }\n", path.String(), depth-i)
	}
	for name, tt := range map[string]struct {
		body     string
		findings int
	}{
		"beside each other": {"container c;\n" + beside.String(), 0},
		"without target":    {"container c;\n" + missing.String(), count},
		"in many siblings":  {"container p {\n" + containers + "}\n" + augments, 0},
		"in a chain":        {chain.String() + "container n0;", 0},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			schema, diags := oneModule("1.1", tt.body).compile(yang.PolicyTolerant)
			if schema == nil || len(diags) != tt.findings {
				t.Errorf("schema = %v with %d diagnostics, want %d", schema != nil, len(diags), tt.findings)
			}
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("Compile() took %v", took)
			}
		})
	}
}

// Augments of an import-only module are ignored. That is no reason to say
// nothing about those into it, because none of its nodes exists.
func TestAugmentOfImportOnlyModuleWithAugments(t *testing.T) {
	text := func(revision string) string {
		return module("n", "1.1", `import o { prefix o; } revision `+revision+`; container top; augment /n:top { leaf n { type string; } } augment /o:top { container n; }`)
	}
	base := func(imported, path string) *fileSet {
		return newSet().
			implement("m.yang", module("m", "1.1", imported+" import o { prefix o; }\naugment "+path+" { leaf a { type string; } }")).
			importOnly("n.yang", text("2020-01-01")).
			implement("o.yang", module("o", "1.1", `container top;`))
	}
	for name, set := range map[string]*fileSet{
		"listed":         base(`import n { prefix n; }`, "/n:top").search("lib"),
		"later step":     base(`import n { prefix n; }`, "/o:top/n:n").search("lib"),
		"other revision": base(`import n { prefix n; revision-date 2022-01-01; }`, "/n:top").unlisted("lib/n.yang", text("2022-01-01")).search("lib"),
	} {
		t.Run(name, func(t *testing.T) { set.check(t, yang.SeverityWarning, "m.yang unapplied_augment augment 3:9") })
	}
	// Without search paths, such an augment is left out in silence.
	base(`import n { prefix n; }`, "/n:top").mustCompile(t)
}
