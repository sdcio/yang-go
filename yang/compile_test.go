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
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

const systemModule = `module example-system {
  yang-version 1.1;
  namespace "urn:example:" + 'system';
  prefix sys;

  /* The header ends here. */
  revision 2026-01-31 { description "First revision."; }

  container system { // top level
    leaf hostname {
      type string;
    }
  }
}
`

var policyModes = map[string]yang.PolicyMode{
	"Strict":   yang.PolicyStrict,
	"Tolerant": yang.PolicyTolerant,
}

// compileText compiles one implemented module stored as test.yang. Modules that
// it imports as o or other, and submodules that it includes as s or part, exist
// in its YANG version and define only what the fixtures use.
func compileText(t *testing.T, mode yang.PolicyMode, text string) (*yang.Schema, []yang.Diagnostic) {
	t.Helper()
	version := "1"
	if strings.Contains(text, "yang-version 1.1") {
		version = "1.1"
	}
	set := newSet().implement("test.yang", text)
	for _, name := range []string{"o", "other"} {
		if strings.Contains(text, "import "+name+" {") {
			set.implement(name+".yang", module(name, version, `revision 2020-01-01; identity k; container top {
choice choice; leaf gone { type string; } leaf leaf { type string; } leaf-list values { type string; }
list list { config false; leaf a { type string; } } }`))
		}
	}
	for name, owner := range map[string]string{"s": "m", "part": "every-statement"} {
		if strings.Contains(text, "include "+name) {
			set.unlisted(name+".yang", fmt.Sprintf(
				"submodule %s { yang-version %s; belongs-to %s { prefix p; } revision 2020-01-01; }", name, version, owner))
		}
	}
	return set.compile(mode)
}

func mustCompile(t *testing.T, mode yang.PolicyMode, text string) *yang.Schema {
	t.Helper()
	schema, diags := compileText(t, mode, text)
	if schema == nil || len(diags) != 0 {
		t.Fatalf("Compile() = %v, %+v; want a schema and no diagnostics", schema, diags)
	}
	return schema
}

func mustFind(t *testing.T, schema *yang.Schema, path string) yang.Node {
	t.Helper()
	node, err := schema.FindDataPath(path)
	if err != nil {
		t.Fatalf("FindDataPath(%q): %v", path, err)
	}
	return node
}

func TestFindLeafByPath(t *testing.T) {
	for name, mode := range policyModes {
		t.Run(name, func(t *testing.T) {
			schema := mustCompile(t, mode, systemModule)

			leaf, ok := mustFind(t, schema, "/example-system:system/hostname").(*yang.Leaf)
			if !ok {
				t.Fatal("hostname is not a *Leaf")
			}
			if got := leaf.Type().BuiltinKind(); got != yang.BuiltinString {
				t.Errorf("BuiltinKind() = %v, want BuiltinString", got)
			}
			if got := mustFind(t, schema, "/example-system:system/example-system:hostname"); got != yang.Node(leaf) {
				t.Error("redundantly qualified path finds a different node")
			}
		})
	}
}

func TestStrictIsZeroValue(t *testing.T) {
	if got := (yang.CompileOptions{}).Policy.Mode; got != yang.PolicyStrict {
		t.Errorf("zero Mode = %v, want PolicyStrict", got)
	}
}

func TestNodeProperties(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, systemModule)
	module := schema.Module("example-system")
	if module == nil {
		t.Fatal("Module() = nil")
	}
	if module.Name() != "example-system" || module.Namespace() != "urn:example:system" || module.Prefix() != "sys" {
		t.Errorf("module = %q, %q, %q", module.Name(), module.Namespace(), module.Prefix())
	}

	container := mustFind(t, schema, "/example-system:system")
	leaf := mustFind(t, schema, "/example-system:system/hostname")

	tests := []struct {
		node          yang.Node
		kind          yang.NodeKind
		name          string
		qualifiedName string
		parent        yang.Node
		line, column  int
	}{
		{container, yang.KindContainer, "system", "example-system:system", nil, 9, 3},
		{leaf, yang.KindLeaf, "hostname", "example-system:hostname", container, 10, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.node.Kind(); got != tt.kind {
				t.Errorf("Kind() = %v, want %v", got, tt.kind)
			}
			if got := tt.node.Name(); got != tt.name {
				t.Errorf("Name() = %q, want %q", got, tt.name)
			}
			if got := tt.node.Namespace(); got != "urn:example:system" {
				t.Errorf("Namespace() = %q", got)
			}
			if got := tt.node.Module(); got != module {
				t.Errorf("Module() = %v, want %v", got, module)
			}
			if got := tt.node.QualifiedName(); got != tt.qualifiedName {
				t.Errorf("QualifiedName() = %q, want %q", got, tt.qualifiedName)
			}
			if got := tt.node.Parent(); got != tt.parent {
				t.Errorf("Parent() = %v, want %v", got, tt.parent)
			}
			loc := tt.node.Location()
			if loc.File != "test.yang" || loc.Module != "example-system" || loc.Line != tt.line || loc.Column != tt.column {
				t.Errorf("Location() = %+v, want test.yang:%d:%d in example-system", loc, tt.line, tt.column)
			}
		})
	}
}

func TestFindDataPathErrors(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, systemModule)
	for _, path := range []string{
		"",
		"/",
		"example-system:system",
		"/missing",
		"/other:system",
		"/example-system:missing",
		"/example-system:system/",
		"/example-system:system//hostname",
		"/example-system:system/other:hostname",
		"/example-system:system/hostname/below",
	} {
		if node, err := schema.FindDataPath(path); err == nil || node != nil {
			t.Errorf("FindDataPath(%q) = %v, %v; want nil and an error", path, node, err)
		}
	}
}

// compileSet compiles one implemented module per text, in order.
func compileSet(mode yang.PolicyMode, texts ...string) (*yang.Schema, []yang.Diagnostic) {
	files := fstest.MapFS{}
	set := yang.SchemaSet{FS: files}
	for i, text := range texts {
		path := string(rune('a'+i)) + ".yang"
		files[path] = &fstest.MapFile{Data: []byte(text)}
		set.Modules = append(set.Modules, yang.ModuleInput{Path: path})
	}
	return yang.Compile(set, yang.CompileOptions{Policy: yang.CompilePolicy{Mode: mode}})
}

// compileModules is compileSet for modules that must yield a schema.
func compileModules(t *testing.T, texts ...string) *yang.Schema {
	t.Helper()
	schema, diags := compileSet(yang.PolicyStrict, texts...)
	if schema == nil {
		t.Fatalf("Compile() returned no schema: %+v", diags)
	}
	return schema
}

func TestUnqualifiedRootSegment(t *testing.T) {
	schema := compileModules(t,
		`module m { namespace "urn:m"; prefix m; container shared; container only-m { leaf x { type string; } } }`,
		`module n { namespace "urn:n"; prefix n; container shared; }`,
	)
	if got := mustFind(t, schema, "/only-m/x").QualifiedName(); got != "m:x" {
		t.Errorf("found %q, want m:x", got)
	}

	node, err := schema.FindDataPath("/shared")
	var ambiguous *yang.AmbiguousPathError
	if node != nil || !errors.As(err, &ambiguous) {
		t.Fatalf("FindDataPath() = %v, %v; want nil and *AmbiguousPathError", node, err)
	}
	if ambiguous.Path != "/shared" || ambiguous.Segment != "shared" {
		t.Errorf("error = %+v", ambiguous)
	}
	if c := ambiguous.Candidates; len(c) != 2 || c[0].QualifiedName() != "m:shared" || c[1].QualifiedName() != "n:shared" {
		t.Errorf("Candidates = %v, want m:shared and n:shared", c)
	}
}

func TestQualifiedSegmentNamesTheModule(t *testing.T) {
	schema, diags := compileSet(yang.PolicyTolerant,
		`module m { namespace "urn:same"; prefix m; container a; }`,
		`module n { namespace "urn:same"; prefix n; container b; }`,
	)
	if schema == nil {
		t.Fatalf("Compile() returned no schema: %+v", diags)
	}
	if node, err := schema.FindDataPath("/m:b"); err == nil {
		t.Errorf("FindDataPath(/m:b) = %v, want an error", node.QualifiedName())
	}
	mustFind(t, schema, "/n:b")
}
