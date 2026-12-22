package yang_test

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

// FuzzCompile compiles two arbitrary files as one Schema Set. The bits of
// options select the policy and how the files are listed.
func FuzzCompile(f *testing.F) {
	for _, name := range []string{"every-statement-10.yang", "every-statement-11.yang"} {
		text, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(text), submodule("s", "1.1", `leaf a { type string }`), uint8(0))
	}
	for _, version := range bothVersions {
		for options := range uint8(8) {
			f.Add(
				module("m", version, `import n { prefix x; } include s; leaf a { type x:t } list l { key "a b"; unique c/d; leaf a; uses g; }`),
				submodule("s", version, `include s; typedef t { type string; } choice c { default a; case a { leaf d { type own:t; } } }`), options)
			f.Add(
				module("m", version, `leaf a"b { units it's; pattern "\d" + 'x'; } container c { config maybe; }; { x } 1a b; augment /m:c;`),
				module("m", version, `revision 2020-01-01; import m { prefix n; revision-date 2020-01-01; } // c`+"\r\n"), options)
			f.Add(
				module("m", version, "leaf a { description \"open;\n type string;\n units \"u\"; } leaf b { units one two\"; type string { pattern 'a'  +\n 'b + 'c'; } }"),
				module("s", version, `usse g; inclde m; yang-version "1.1" + x; list l { key "a b; leaf a x; }`), options)
		}
	}
	for _, set := range codeFixtures {
		texts := []string{"", ""}
		for i, path := range slices.Sorted(maps.Keys(set.files)) {
			texts[i] = string(set.files[path].Data)
		}
		f.Add(texts[0], texts[1], uint8(1))
	}

	f.Fuzz(func(t *testing.T, first, second string, options uint8) {
		set := yang.SchemaSet{
			FS:      fstest.MapFS{"m.yang": {Data: []byte(first)}, "s.yang": {Data: []byte(second)}},
			Modules: []yang.ModuleInput{{Path: "m.yang"}},
		}
		if options&1 != 0 {
			set.Modules = append(set.Modules, yang.ModuleInput{Path: "s.yang", Conformance: yang.Conformance(options >> 1 & 1)})
		}
		policy := yang.CompilePolicy{Mode: yang.PolicyMode(options >> 2 & 1)}
		if options&8 != 0 {
			policy.Overrides = map[yang.DiagnosticCode]yang.RuleAction{}
			for code := range codeFixtures {
				policy.Overrides[code] = yang.RuleAction(options >> 4 & 3)
			}
		}

		schema, diags := yang.Compile(set, yang.CompileOptions{Policy: policy})
		failed := false
		for _, d := range diags {
			failed = failed || d.Severity == yang.SeverityError
			text := first
			if d.Location.File == "s.yang" {
				text = second
			}
			if d.Message == "" || d.Location.Line < 1 || d.Location.Column < 1 ||
				d.Location.ByteStart < 0 || d.Location.ByteStart > d.Location.ByteEnd || d.Location.ByteEnd > len(text) {
				t.Errorf("incomplete diagnostic %+v", d)
			}
		}
		if (schema == nil) != failed {
			t.Errorf("schema = %v with diagnostics %+v", schema != nil, diags)
		}
		if _, again := yang.Compile(set, yang.CompileOptions{Policy: policy}); !reflect.DeepEqual(diags, again) {
			t.Errorf("diagnostics differ between runs:\n%+v\n%+v", diags, again)
		}
		if schema != nil {
			for _, n := range descendants(schema) {
				_, _ = schema.FindSchemaPath(n.SchemaPath())
				_, _ = schema.FindDataPath(n.DataPath())
			}
		}
	})
}
