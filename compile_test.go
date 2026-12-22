package yang_test

import (
	"testing"
	"testing/fstest"

	yang "github.com/sdcio/yang-go"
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

// compileText compiles one implemented module stored as test.yang.
func compileText(t *testing.T, mode yang.PolicyMode, text string) (*yang.Schema, []yang.Diagnostic) {
	t.Helper()
	return yang.Compile(yang.SchemaSet{
		FS:      fstest.MapFS{"test.yang": {Data: []byte(text)}},
		Modules: []yang.ModuleInput{{Path: "test.yang"}},
	}, yang.CompileOptions{Policy: yang.CompilePolicy{Mode: mode}})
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
		"/system",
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
