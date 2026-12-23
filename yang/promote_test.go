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

// implemented returns the names of the implemented modules, sorted.
func implemented(schema *yang.Schema) string {
	var all []string
	for m := range schema.Modules() {
		if m.Conformance() == yang.ConformanceImplemented {
			all = append(all, m.Name())
		}
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

const (
	targetNodes = `typedef ref { type leafref { path "/n:top/n:name"; } } typedef name { type string; }
grouping g { leaf by-grouping { type ref; } } grouping plain { leaf p { type name; } } identity i;
container top { leaf name { type string; } leaf other { type string; } list l { key k; leaf k { type string; } } }`
	importTarget = `import n { prefix x; } `
)

// Module n is implemented exactly if module m, which is, refers to its nodes.
func TestReferencedModulesAreImplemented(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		promoted   bool
	}{
		{"augment", `augment /x:top { leaf a { type string; } }`, true},
		{"deviation", `deviation /x:top/x:other { deviate not-supported; }`, true},
		{"absolute path", `leaf a { type leafref { path "/x:top/x:name"; } }`, true},
		{"path in a union", `leaf a { type union { type string; type leafref { path "/x:top/x:name"; } } }`, true},
		{"path in an own typedef", `typedef t { type leafref { path "/x:top/x:name"; } } leaf-list a { type t; }`, true},
		{"path in an own grouping", `container c { grouping h { container d { leaf a { type leafref { path "/x:top/x:name"; } } } } uses h; }`, true},
		{"path in an RPC", `rpc r { input { leaf a { type leafref { path "/x:top/x:name"; } } } }`, true},
		{"path in an augment", `container c; augment /m:c { leaf a { type leafref { path "/x:top/x:name"; } } }`, true},
		{"path in an augment of a uses", `grouping h { container c; } uses h { augment c { leaf a { type leafref { path "/x:top/x:name"; } } } }`, true},
		{"path in a deviation", `leaf a { type string; } deviation /m:a { deviate replace { type leafref { path "/x:top/x:name"; } } }`, true},
		{"path in a typedef of the module", `leaf a { type x:ref; }`, true},
		{"path in a grouping of the module", `uses x:g;`, true},

		{"typedef without a path", `leaf a { type x:name; }`, false},
		{"grouping without a path", `uses x:plain;`, false},
		{"identity", `leaf a { type identityref { base x:i; } }`, false},
		{"unused typedef", `typedef t { type leafref { path "/x:top/x:name"; } }`, false},
		{"unused grouping", `grouping h { leaf a { type leafref { path "/x:top/x:name"; } } }`, false},
		{"own path", `container c { leaf b { type x:name; } } leaf a { type leafref { path "/m:c/m:b"; } }`, false},
		{"expression", `container c { must "/x:top"; when "/x:top"; }`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schema, diags := newSet().
				implement("m.yang", module("m", "1.1", importTarget+tt.body)).
				unlisted("lib/n.yang", module("n", "1.1", targetNodes)).
				search("lib").
				compile(yang.PolicyStrict)
			if schema == nil {
				t.Fatalf("no schema: %+v", diags)
			}
			want := "m"
			if tt.promoted {
				want = "m n"
			}
			if got := implemented(schema); got != want {
				t.Errorf("implemented modules = %q, want %q", got, want)
			}
			if _, err := schema.FindDataPath("/n:top/name"); (err == nil) != tt.promoted {
				t.Errorf("FindDataPath() = %v, want the node exactly if n is implemented", err)
			}
		})
	}
}

// Module b is promoted because of m, c because of b, and e because c augments d
// at a node that e adds. The typedefs of f do not promote it.
func TestPromotionIsTransitive(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import b { prefix b; } augment /b:top { leaf a { type string; } }`)).
		implement("k.yang", module("k", "1.1", `import f { prefix f; } leaf a { type f:name; }`)).
		unlisted("lib/b.yang", module("b", "1.1", `import c { prefix c; } container top { leaf r { type leafref { path "/c:top/c:name"; } } }`)).
		unlisted("lib/c.yang", module("c", "1.1", `import d { prefix d; } import e { prefix e; } import f { prefix f; }
container top { leaf name { type f:name; } } augment /d:top/e:more { leaf c { type string; } }`)).
		unlisted("lib/d.yang", module("d", "1.1", `container top;`)).
		unlisted("lib/e.yang", module("e", "1.1", `import d { prefix d; } augment /d:top { container more; }`)).
		unlisted("lib/f.yang", module("f", "1.1", `typedef name { type string; } container unwanted;`)).
		search("lib").
		inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			if got := implemented(schema); got != "b c d e k m" {
				t.Errorf("implemented modules = %q, want all but f", got)
			}
			mustFind(t, schema, "/d:top/e:more/c:c")
		})
}

func TestListedImportOnlyModuleIsNotPromoted(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", importTarget+`augment /x:top { leaf a { type string; } }`)).
		importOnly("n.yang", module("n", "1.1", targetNodes)).
		search("lib", ".").
		check(t, yang.SeverityWarning, "m.yang unapplied_augment augment 2:32")
	if got := implemented(schema); got != "m" {
		t.Errorf("implemented modules = %q, want only m", got)
	}
}

// If the caller lists one revision as import-only, another one that is found is
// not implemented in its place.
func TestOtherRevisionOfListedImportOnlyModuleIsNotPromoted(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; revision-date 2022-01-01; } augment /x:top { leaf a { type string; } }`)).
		importOnly("n.yang", module("n", "1.1", `revision 2020-01-01; container top;`)).
		unlisted("lib/n.yang", module("n", "1.1", `revision 2022-01-01; container top;`)).
		search("lib").
		check(t, yang.SeverityWarning, "m.yang unapplied_augment augment 2:58")
}

// Only one revision is implemented: the newest of those that are referred to, not
// one that is only imported for its definitions. A listed one always stays.
func TestPromotedRevision(t *testing.T) {
	revision := func(date string) string {
		return module("n", "1.1", `revision `+date+`; container top { leaf name { type string; } }`)
	}
	set := func() *fileSet {
		return newSet().
			implement("a.yang", module("a", "1.1", `import n { prefix n; revision-date 2020-01-01; } augment /n:top { leaf a { type string; } }`)).
			implement("b.yang", module("b", "1.1", `import n { prefix n; revision-date 2021-01-01; } leaf b { type leafref { path "/n:top/n:name"; } }`)).
			implement("c.yang", module("c", "1.1", `import n { prefix n; }`)).
			unlisted("lib/n@2020-01-01.yang", revision("2020-01-01")).
			unlisted("lib/n@2021-01-01.yang", revision("2021-01-01")).
			unlisted("lib/n@2022-01-01.yang", revision("2022-01-01")).
			search("lib")
	}
	check := func(want string) func(*fileSet) {
		return func(set *fileSet) {
			schema := set.mustCompile(t)
			if got := schema.Module("n"); got.Revision() != want || got.Conformance() != yang.ConformanceImplemented || implemented(schema) != "a b c n" {
				t.Errorf("implemented modules = %q with revision %s of n, want only %s of n", implemented(schema), got.Revision(), want)
			}
			mustFind(t, schema, "/n:top/a:a")
		}
	}
	set().inEveryOrder(check("2021-01-01"))
	set().implement("n.yang", revision("2019-01-01")).inEveryOrder(check("2019-01-01"))
}

// The deviations of a module that is promoted are applied.
func TestPromotedModuleWithDeviations(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", importTarget+`augment /x:top { leaf a { type string; } }`)).
		unlisted("lib/n.yang", module("n", "1.1", `container top; leaf gone { type string; } deviation /n:gone { deviate not-supported; }`)).
		search("lib").
		compileStrict(t)
	if got := names(schema.SchemaChildren()); got != "top" {
		t.Errorf("SchemaChildren() = %q, want only top", got)
	}
}

// A promoted module can refer to a newer revision than the one that a listed
// module refers to. What only the older one refers to is then not needed.
func TestPromotedRevisionOfLaterRound(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import b { prefix b; } import n { prefix n; revision-date 2020-01-01; }
augment /b:top { leaf m { type string; } } augment /n:top { leaf m { type string; } }`)).
		implement("k.yang", module("k", "1.1", `import n { prefix n; revision-date 2021-01-01; } augment /n:top { leaf k { type string; } }`)).
		unlisted("lib/b.yang", module("b", "1.1", `import n { prefix n; revision-date 2022-01-01; } container top; augment /n:top/n:new { leaf b { type string; } }`)).
		unlisted("lib/n@2020-01-01.yang", module("n", "1.1", `revision 2020-01-01; container top;`)).
		unlisted("lib/n@2021-01-01.yang", module("n", "1.1", `import o { prefix o; } revision 2021-01-01; container top; augment /o:top { leaf n { type string; } }`)).
		unlisted("lib/n@2022-01-01.yang", module("n", "1.1", `revision 2022-01-01; container top { container new; }`)).
		unlisted("lib/o.yang", module("o", "1.1", `container top;`)).
		search("lib").
		inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			if got := implemented(schema); got != "b k m n" || schema.Module("n").Revision() != "2022-01-01" {
				t.Errorf("implemented modules = %q with revision %s of n, want b k m n with the newest", got, schema.Module("n").Revision())
			}
			mustFind(t, schema, "/n:top/new/b:b")
		})
}

// Only the older revision of n leads to the reference to the newer one, so
// neither choice confirms itself. The newer one stays, and p, which leads to it.
func TestPromotionThatUndoesItself(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; revision-date 2020-01-01; } augment /n:top { leaf m { type string; } }`)).
		implement("k.yang", module("k", "1.1", ``)).
		unlisted("lib/n@2020-01-01.yang", module("n", "1.1", `import p { prefix p; } revision 2020-01-01; container top; augment /p:top { leaf n { type string; } }`)).
		unlisted("lib/n@2022-01-01.yang", module("n", "1.1", `revision 2022-01-01; container top;`)).
		unlisted("lib/p.yang", module("p", "1.1", `import n { prefix n; revision-date 2022-01-01; } container top; augment /n:top { leaf p { type string; } }`)).
		search("lib").
		inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			if got := implemented(schema); got != "k m n p" || schema.Module("n").Revision() != "2022-01-01" {
				t.Errorf("implemented modules = %q with revision %s of n, want k m n p with the newest", got, schema.Module("n").Revision())
			}
		})
}
