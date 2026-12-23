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
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// nestedChoices has data nodes before, inside and after a choice that contains
// further choices, one of them directly.
const nestedChoices = `
container top {
  leaf zulu { type string; }
  choice outer {
    case written {
      leaf yankee { type string; }
      choice in-case { leaf xray { type string; } }
    }
    choice inner {
      container whiskey { leaf below { type string; } }
      leaf-list victor { type string; }
    }
    list uniform { key id; leaf id { type string; } }
    case empty;
    anydata tango;
    anyxml sierra;
  }
  leaf alpha { type string; }
}
choice root-choice { leaf romeo { type string; } }
`

func TestSchemaViewKeepsChoicesAndCases(t *testing.T) {
	for modeName, mode := range policyModes {
		t.Run(modeName, func(t *testing.T) {
			schema := mustCompile(t, mode, moduleText("1.1", nestedChoices))
			if got := names(schema.SchemaChildren()); got != "top root-choice" {
				t.Errorf("top level = %q", got)
			}
			for path, want := range map[string]string{
				"/m:top":                          "zulu outer alpha",
				"/m:top/outer":                    "written inner uniform empty tango sierra",
				"/m:top/outer/written":            "yankee in-case",
				"/m:top/outer/inner":              "inner",
				"/m:top/outer/inner/inner":        "whiskey victor",
				"/m:top/outer/empty":              "",
				"/m:root-choice":                  "romeo",
				"/m:top/outer/inner/inner/victor": "victor",
			} {
				branch := mustFindSchema[yang.BranchNode](t, schema, path)
				if got := names(branch.SchemaChildren()); got != want {
					t.Errorf("%s: SchemaChildren() = %q, want %q", path, got, want)
				}
			}
		})
	}
}

func TestDataViewSkipsChoicesAndCases(t *testing.T) {
	for modeName, mode := range policyModes {
		t.Run(modeName, func(t *testing.T) {
			schema := mustCompile(t, mode, moduleText("1.1", nestedChoices))
			if got := names(schema.DataChildren()); got != "top romeo" {
				t.Errorf("top level = %q", got)
			}
			for path, want := range map[string]string{
				"/m:top":                   "zulu yankee xray whiskey victor uniform tango sierra alpha",
				"/m:top/outer":             "yankee xray whiskey victor uniform tango sierra",
				"/m:top/outer/written":     "yankee xray",
				"/m:top/outer/inner/inner": "whiskey victor",
				"/m:top/outer/empty":       "",
			} {
				branch := mustFindSchema[yang.BranchNode](t, schema, path)
				if got := names(branch.DataChildren()); got != want {
					t.Errorf("%s: DataChildren() = %q, want %q", path, got, want)
				}
			}

			top := mustFind(t, schema, "/m:top").(*yang.Container)
			whiskey := top.DataChild("urn:m", "whiskey")
			if whiskey == nil || whiskey != mustFind(t, schema, "/m:top/whiskey") ||
				whiskey != mustFindSchema[yang.Node](t, schema, "/m:top/outer/inner/inner/whiskey/whiskey") {
				t.Errorf("DataChild(whiskey) = %v, want the node that both views have", whiskey)
			}
			if top.DataChild("urn:m", "outer") != nil || top.DataChildrenByName("outer") != nil {
				t.Error("the Data View has a choice")
			}
			if top.SchemaChild("urn:m", "outer") == nil || top.SchemaChild("urn:m", "whiskey") != nil {
				t.Error("the Schema View does not have the choice in place of its nodes")
			}
			for _, path := range []string{"/m:top/outer", "/m:top/outer/inner", "/m:root-choice/romeo"} {
				if node, err := schema.FindDataPath(path); err == nil {
					t.Errorf("FindDataPath(%q) = %v, want an error", path, node)
				}
			}
		})
	}
}

func TestImplicitCases(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
choice c {
  default short;
  config false;
  case long { leaf a { type string; } }
  leaf short { type string; status deprecated; description "about short"; }
  choice nested { container b; }
}`))
	choice := mustFindSchema[*yang.Choice](t, schema, "/m:c")
	if got := names(choice.Cases()); got != "long short nested" {
		t.Fatalf("Cases() = %q", got)
	}
	if mustFindSchema[*yang.Case](t, schema, "/m:c/long").Implicit() {
		t.Error("the written case is implicit")
	}

	short := mustFindSchema[*yang.Case](t, schema, "/m:c/short")
	leaf := mustFindSchema[*yang.Leaf](t, schema, "/m:c/short/short")
	if !short.Implicit() || short.Kind() != yang.KindCase || short.Parent() != yang.Node(choice) || leaf.Parent() != yang.Node(short) {
		t.Errorf("short = %+v, want an implicit case between the choice and the leaf", short)
	}
	if short.Location() != leaf.Location() || short.Namespace() != "urn:m" || short.QualifiedName() != "m:short" {
		t.Errorf("short is %s at %+v, want m:short at %+v", short.QualifiedName(), short.Location(), leaf.Location())
	}
	if short.Config() || leaf.Config() {
		t.Error("the config value of the choice does not reach its shorthand case")
	}
	if short.Description() != "" || short.Status() != yang.StatusCurrent {
		t.Error("the case has properties that only its leaf states")
	}
	if choice.DefaultCase() != short {
		t.Errorf("DefaultCase() = %v, want the implicit case", choice.DefaultCase())
	}
	if !mustFindSchema[*yang.Case](t, schema, "/m:c/nested").Implicit() {
		t.Error("a choice directly inside a choice has no implicit case")
	}
}

// The number of children covers both ways in which a branch looks them up.
func TestChildrenKeepDeclarationOrder(t *testing.T) {
	for _, count := range []int{3, 16, 17, 200} {
		var body strings.Builder
		var want []string
		for i := range count {
			name := fmt.Sprintf("n%d", i*7%count) // neither sorted nor reversed
			want = append(want, name)
			fmt.Fprintf(&body, "leaf %s { type string; }\n", name)
		}
		schema := mustCompile(t, yang.PolicyStrict, moduleText("1", "container c {\n"+body.String()+"}\n"+body.String()))
		all := strings.Join(want, " ")
		container := mustFind(t, schema, "/m:c").(*yang.Container)
		for view, got := range map[string]string{
			"DataChildren":          names(container.DataChildren()),
			"SchemaChildren":        names(container.SchemaChildren()),
			"Schema.DataChildren":   strings.TrimPrefix(names(schema.DataChildren()), "c "),
			"Schema.SchemaChildren": strings.TrimPrefix(names(schema.SchemaChildren()), "c "),
		} {
			if got != all {
				t.Errorf("%d nodes: %s() = %q, want %q", count, view, got, all)
			}
		}
		for i, name := range want {
			data, schemaChild := container.DataChild("urn:m", name), container.SchemaChild("urn:m", name)
			if data == nil || data.Name() != name || data != schemaChild || data.Location().Line != i+3 {
				t.Errorf("%d nodes: lookup of %s = %v and %v", count, name, data, schemaChild)
			}
			if container.DataChild("urn:other", name) != nil {
				t.Errorf("%d nodes: %s is found in another namespace", count, name)
			}
		}
		if container.DataChild("urn:m", "absent") != nil || container.SchemaChild("urn:m", "absent") != nil {
			t.Errorf("%d nodes: found a node that does not exist", count)
		}
	}
}

// sharedNames are two modules without imports that define the same local names
// at the top level, one of them inside a choice.
var sharedNames = []string{
	`module one { yang-version 1.1; namespace "urn:one"; prefix p; container shared { leaf x { type string; } } choice pick { leaf hidden { type string; } } }`,
	`module two { yang-version 1.1; namespace "urn:two"; prefix p; leaf hidden { type string; } container shared { leaf x { type string; } } choice pick { container two-only; } }`,
}

func qualifiedNames(nodes []yang.Node) string {
	var all []string
	for _, node := range nodes {
		all = append(all, node.QualifiedName())
	}
	return strings.Join(all, " ")
}

func TestSameNameInDifferentNamespaces(t *testing.T) {
	for modeName, mode := range policyModes {
		t.Run(modeName, func(t *testing.T) {
			schema, diags := compileSet(mode, sharedNames...)
			if schema == nil || len(diags) != 0 {
				t.Fatalf("Compile() = %v, %+v; want a schema and no diagnostics", schema, diags)
			}
			for got, want := range map[string]string{
				qualifiedNames(schema.DataChildrenByName("shared")):   "one:shared two:shared",
				qualifiedNames(schema.SchemaChildrenByName("shared")): "one:shared two:shared",
				qualifiedNames(schema.DataChildrenByName("hidden")):   "one:hidden two:hidden",
				qualifiedNames(schema.SchemaChildrenByName("hidden")): "two:hidden",
				qualifiedNames(schema.SchemaChildrenByName("pick")):   "one:pick two:pick",
				qualifiedNames(schema.DataChildrenByName("absent")):   "",
			} {
				if got != want {
					t.Errorf("candidates = %q, want %q", got, want)
				}
			}
			for _, module := range []string{"one", "two"} {
				for _, node := range []yang.Node{
					schema.DataChild("urn:"+module, "shared"),
					schema.SchemaChild("urn:"+module, "shared"),
					schema.DataChild("urn:"+module, "hidden"),
				} {
					if node == nil || node.Module().Name() != module {
						t.Errorf("lookup in urn:%s = %v", module, node)
					}
				}
			}
			if got := names(schema.Module("one").DataChildren()); got != "shared hidden" {
				t.Errorf("one: DataChildren() = %q", got)
			}
			if got := names(schema.Module("two").SchemaChildren()); got != "hidden shared pick" {
				t.Errorf("two: SchemaChildren() = %q", got)
			}
		})
	}
}

func TestAmbiguousRootSegment(t *testing.T) {
	for modeName, mode := range policyModes {
		schema, diags := compileSet(mode, sharedNames...)
		if schema == nil {
			t.Fatalf("Compile() returned no schema: %+v", diags)
		}
		for _, tt := range []struct {
			view       string
			find       func(string) (yang.Node, error)
			path       string
			segment    string
			candidates string // empty if the path is not ambiguous
		}{
			{"Data View", schema.FindDataPath, "/shared", "shared", "one:shared two:shared"},
			{"Data View", schema.FindDataPath, "/shared/x", "shared", "one:shared two:shared"},
			{"Data View", schema.FindDataPath, "/hidden", "hidden", "one:hidden two:hidden"},
			{"Data View", schema.FindDataPath, "/two-only", "", ""},
			{"Schema View", schema.FindSchemaPath, "/shared/x", "shared", "one:shared two:shared"},
			{"Schema View", schema.FindSchemaPath, "/pick/two-only", "pick", "one:pick two:pick"},
			{"Schema View", schema.FindSchemaPath, "/hidden", "", ""},
		} {
			t.Run(tt.view+tt.path+"/"+modeName, func(t *testing.T) {
				node, err := tt.find(tt.path)
				if tt.candidates == "" {
					if err != nil || node.Module().Name() != "two" {
						t.Errorf("found %v, %v; want the node of module two", node, err)
					}
					return
				}
				var ambiguous *yang.AmbiguousPathError
				if node != nil || !errors.As(err, &ambiguous) {
					t.Fatalf("found %v, %v; want nil and *AmbiguousPathError", node, err)
				}
				if got := qualifiedNames(ambiguous.Candidates); got != tt.candidates {
					t.Errorf("Candidates = %q, want %q", got, tt.candidates)
				}
				if ambiguous.Path != tt.path || ambiguous.Segment != tt.segment {
					t.Errorf("error = %+v", ambiguous)
				}
			})
		}
	}
}

func TestPathsOfNodes(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", nestedChoices))
	for _, tt := range []struct{ schemaPath, dataPath, dataParent string }{
		{"/m:top", "/m:top", ""},
		{"/m:top/zulu", "/m:top/zulu", "/m:top"},
		{"/m:top/outer", "", "/m:top"},
		{"/m:top/outer/written", "", "/m:top"},
		{"/m:top/outer/written/in-case/xray/xray", "/m:top/xray", "/m:top"},
		{"/m:top/outer/inner/inner/whiskey/whiskey/below", "/m:top/whiskey/below", "/m:top/whiskey"},
		{"/m:root-choice", "", ""},
		{"/m:root-choice/romeo/romeo", "/m:romeo", ""},
	} {
		node := mustFindSchema[yang.Node](t, schema, tt.schemaPath)
		if got := node.SchemaPath(); got != tt.schemaPath {
			t.Errorf("SchemaPath() = %q, want %q", got, tt.schemaPath)
		}
		if got := node.DataPath(); got != tt.dataPath {
			t.Errorf("%s: DataPath() = %q, want %q", tt.schemaPath, got, tt.dataPath)
		}
		parent := node.DataParent()
		if (parent == nil) != (tt.dataParent == "") || parent != nil && parent.DataPath() != tt.dataParent {
			t.Errorf("%s: DataParent() = %v, want %q", tt.schemaPath, parent, tt.dataParent)
		}
	}
}

// childrenOf returns the children of n in the Schema View, for an RPC or action
// its input and output.
func childrenOf(n yang.Node) []yang.Node {
	switch n := n.(type) {
	case yang.BranchNode:
		return slices.Collect(n.SchemaChildren())
	case *yang.RPC:
		return []yang.Node{n.Input(), n.Output()}
	case *yang.Action:
		return []yang.Node{n.Input(), n.Output()}
	}
	return nil
}

// descendants returns all nodes of the Schema View in declaration order.
func descendants(schema *yang.Schema) []yang.Node {
	nodes := slices.Collect(schema.SchemaChildren())
	for i := 0; i < len(nodes); i++ {
		nodes = append(nodes, childrenOf(nodes[i])...)
	}
	return nodes
}

func TestPathsFindTheirNode(t *testing.T) {
	for modeName, mode := range policyModes {
		for name, texts := range map[string][]string{
			"nested choices": {moduleText("1.1", nestedChoices)},
			"every kind":     {moduleText("1.1", everyKind)},
			"two modules":    sharedNames,
		} {
			t.Run(name+"/"+modeName, func(t *testing.T) {
				schema, diags := compileSet(mode, texts...)
				if schema == nil {
					t.Fatalf("Compile() returned no schema: %+v", diags)
				}
				nodes := descendants(schema)
				if len(nodes) < 10 {
					t.Fatalf("found only %d nodes", len(nodes))
				}
				for _, node := range nodes {
					if got, err := schema.FindSchemaPath(node.SchemaPath()); got != node {
						t.Errorf("FindSchemaPath(%q) = %v, %v; want the same node", node.SchemaPath(), got, err)
					}
					if node.Kind() == yang.KindChoice || node.Kind() == yang.KindCase {
						continue
					}
					if got, err := schema.FindDataPath(node.DataPath()); got != node {
						t.Errorf("FindDataPath(%q) = %v, %v; want the same node", node.DataPath(), got, err)
					}
				}
			})
		}
	}
}
