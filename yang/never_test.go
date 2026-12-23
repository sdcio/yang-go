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
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// Module n is needed for its typedef, but its nodes are never there. Its own
// augments, which are ignored, are no reason to say nothing.
func TestReferencesToNeverImplementedModule(t *testing.T) {
	const own = `import o { prefix o; } typedef t { type string; } container top { leaf name { type string; } } augment /o:top { container of-n; } augment /n:top { container more; }`
	for _, tt := range []struct {
		name, body, want string
	}{
		{"augment", "augment /x:top { leaf b { type string; } }", "m.yang unapplied_augment augment 3:9"},
		{"augment of its augment", "augment /o:top/x:of-n { leaf b { type string; } }", "m.yang unapplied_augment augment 3:9"},
		{"deviation", "deviation /x:top/x:name { deviate not-supported; }", "m.yang unapplied_deviation deviation 3:11"},
		{"deviation of its augment", "deviation /o:top/x:of-n { deviate not-supported; }", "m.yang unapplied_deviation deviation 3:11"},
		{"leafref", `leaf b { type leafref { path "/x:top/x:name"; } }`, "m.yang unresolved_leafref path 3:30"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schema := newSet().
				implement("m.yang", module("m", "1.1", "import n { prefix x; } import o { prefix o; } leaf a { type x:t; }\n"+tt.body)).
				neverImplement("tools/n.yang", module("n", "1.1", own)).
				unlisted("lib/o.yang", module("o", "1.1", `container top;`)).
				search("lib").
				check(t, yang.SeverityWarning, tt.want)
			if got := schema.Module("n").Conformance(); got != yang.ConformanceImportOnly {
				t.Errorf("Conformance() = %v, want import-only", got)
			}
			if node, err := schema.FindDataPath("/n:top"); err == nil {
				t.Errorf("found %v, want no node of n", node)
			}
			if b, err := schema.FindDataPath("/m:b"); err == nil && b.(*yang.Leaf).Type().LeafrefPath().Target != nil {
				t.Errorf("the leafref has the target %v, want none", b.(*yang.Leaf).Type().LeafrefPath().Target)
			}
		})
	}
}

// A deviation is reported although an augment of the same node is, too.
func TestDeviationBesideAugmentOfNeverImplementedModule(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; }
augment /n:top { leaf a { type string; } }
deviation /n:top/n:name { deviate not-supported; }`)).
		neverImplement("n.yang", module("n", "1.1", `container top { leaf name { type string; } }`)).
		check(t, yang.SeverityWarning, "m.yang unapplied_augment augment 3:9", "m.yang unapplied_deviation deviation 4:11")
}

// Files are found without search paths, by name or by content, also submodules.
func TestNeverImplementedFileIsUsedIfNeeded(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } include s; leaf a { type n:t; }`)).
		neverImplement("tools/other-name.yang", typed("n", "1.1", "2020-01-01", ``)).
		neverImplement("tools/s.yang", submodule("s", "1.1", `leaf b { type string; }`)).
		mustCompile(t)
	if got := names(schema.SchemaChildren()); got != "a b" {
		t.Errorf("SchemaChildren() = %q, want a and b", got)
	}
}

func TestNeverImplementedFileThatNothingNeeds(t *testing.T) {
	const broken = `not YANG {`
	set := newSet().
		implement("m.yang", module("m", "1.1", `container c;`)).
		implement("tools/listed.yang", broken).
		neverImplement("tools/listed.yang", broken).
		neverImplement("tools/n.yang", broken).
		search("tools").
		schemaSet()
	var names, content []string
	set.FS = readLog{set.FS, &names, &content}
	schema, diags := yang.Compile(set, yang.CompileOptions{})
	if schema == nil || len(diags) > 0 {
		t.Fatalf("Compile() = %v, %+v", schema, diags)
	}
	if !slices.Equal(content, []string{"m.yang"}) {
		t.Errorf("files read: %q, want only m.yang", content)
	}
	if len(set.Modules) != 2 {
		t.Errorf("the set of the caller has changed to %+v", set.Modules)
	}
}

func TestNeverImplementedModuleWithDeviations(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } leaf a { type n:t; } leaf b { type string; }`)).
		implement("n.yang", ``).
		neverImplement("n.yang", module("n", "1.1", `import o { prefix o; } typedef t { type string; } deviation /o:c { deviate not-supported; }`)).
		implement("o.yang", module("o", "1.1", `container c;`)).
		mustCompile(t)
	if got := names(schema.SchemaChildren()); got != "a b c" {
		t.Errorf("SchemaChildren() = %q, want the node of the deviation to stay", got)
	}
}

// Other files come first, also older ones, because they can be implemented.
func TestOtherFileIsPreferredToNeverImplementedOne(t *testing.T) {
	text := func(revision string) string {
		return module("n", "1.1", `revision `+revision+`; container top;`)
	}
	newSet().
		implement("a.yang", module("a", "1.1", `import n { prefix n; } augment /n:top { leaf a { type string; } }`)).
		implement("b.yang", module("b", "1.1", `import n { prefix n; revision-date 2022-01-01; } augment /n:top { leaf b { type string; } }`)).
		neverImplement("lib/n.yang", text("2022-01-01")).
		unlisted("lib/old/n.yang", text("2020-01-01")).
		search("lib").
		inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			if got := schema.Module("n"); got.Revision() != "2020-01-01" || got.Conformance() != yang.ConformanceImplemented {
				t.Errorf("Module(n) has revision %s and conformance %v, want 2020-01-01 to be implemented", got.Revision(), got.Conformance())
			}
			mustFind(t, schema, "/n:top/a:a")
			mustFind(t, schema, "/n:top/b:b")
		})
}
