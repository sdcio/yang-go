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
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

// FuzzCompile compiles three arbitrary files as one Schema Set. The bits of
// options select the policy and how the files are listed; the third never is.
func FuzzCompile(f *testing.F) {
	for _, name := range []string{"every-statement-10.yang", "every-statement-11.yang"} {
		text, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(text), submodule("s", "1.1", `leaf a { type string }`), "", uint8(0))
	}
	for _, version := range bothVersions {
		for options := range uint8(8) {
			f.Add(
				module("m", version, `import n { prefix x; } include s; leaf a { type x:t } list l { key "a b"; unique c/d; leaf a; uses g; }`),
				submodule("s", version, `include s; typedef t { type string; } choice c { default a; case a { leaf d { type own:t; } } }`), "", options)
			f.Add(
				module("m", version, `leaf a"b { units it's; pattern "\d" + 'x'; } container c { config maybe; }; { x } 1a b; augment /m:c;`),
				module("m", version, `revision 2020-01-01; import m { prefix n; revision-date 2020-01-01; } // c`+"\r\n"), "", options)
			f.Add(
				module("m", version, `include s; typedef a { type b { range "1..max"; } } typedef b { type u { range 0..9; } default 1; } leaf l { type union { type a; type e { enum x; } type s:q; } } leaf-list m { type a x; }`),
				submodule("s", version, `include u; typedef e { type enumeration { enum x { value 3; } enum y; enum z { value } } } leaf d { type decimal64 { fraction-digits 2; range "min..-1.5 | 2"; } }`),
				submodule("u", version, `typedef u { type uint64 { range "0|1|2..max"; } units "k"; } typedef p { type q; } typedef q { type union { type p; type bits { bit a; bit b { position 7; } } } } leaf r { type string { length "1..5 } }`), options)
			f.Add(
				module("m", version, `include s; list l { key a; uses g { refine c { config false; default x y; } augment c/d { leaf e { type t; } } augment c { container d; } } } identity i { base j; } leaf p { type identityref { base i; } }`),
				submodule("s", version, `include u; grouping g { leaf a { type string { pattern "[a-z]{2,3}" { modifier x; } } } container c { uses h; } } identity j { base k x; }`),
				submodule("u", version, `grouping h { grouping n { uses o; } leaf-list f { type string { pattern 'a+'; } } uses n; } grouping o { choice q { case r; } action s; } identity k { base i; }`), options)
			f.Add(
				module("m", version, `import s { prefix s; } augment "/s:c/m:d/m:h" { case k { leaf e { type t; } } leaf b { type string; mandatory true; } } augment /s:c { container d { choice h; } uses g; } augment /s:r/s:input { leaf a; } augmnt /s:c x; list l { key k; } augment "/m:l" { leaf k { type string; } }`),
				module("s", version, `container c { list l { key a; leaf a { type string; } } } rpc r; augment /s:c/s:l { leaf-list b { type string; min-elements 1; } }`), "", options)
			f.Add(
				module("m", version, `include s; rpc r { typedef t { type string; } input { uses g; leaf a { type t; config true; } } inptu; } notification n { uses g; list l { key a; } } uses h; choice c { case d { uses h; } } augment /m:r/m:output { uses h; } augment "/m:c/m:d/m:e/m:input" { leaf f { type t; } }`),
				submodule("s", version, `grouping g { container b { uses h; } } grouping h { action e { output { leaf a; } output; } notification f; list k { action i; } }`), "", options)
			f.Add(
				module("m", version, `import s { prefix s; } typedef t { type s:u; } deviation /s:c/s:l { deviate add { unique "a m:b"; min-elements 1; must "1"; } deviate delete { must "1"; } } deviation /s:c/s:l/s:a { deviate delete { type string; } deviate add { type t; } } deviation /s:h/s:a/s:a { deviate not-supported; } deviation /s:r/s:input { deviate not-supported; } deviatoin /s:c { deviate ad; } augment /s:c/s:l { leaf b { type t; } }`),
				module("s", version, `typedef u { type int8; } container c { list l { key k; unique a; leaf k { type string; } leaf a { type string; } } } choice h { default a; leaf a { type u; } } rpc r { input { leaf a { type u; mandatory true; } } } deviation /s:h { deviate replace { default b; } deviate delete { default a x; } } deviation /s:c { deviate replace { config false; type u; } }`), "", options)
			f.Add(
				module("m", version, `include s; feature f { if-feature g; } feature not; container c { if-feature "not not or (f and own:g)"; if-feature x:f; } uses h { if-feature f; refine a { if-feature g; } } leaf e { type enumeration { enum a { if-feature f; } } }`),
				submodule("s", version, `feature g { if-feature "f or g"; } grouping h { leaf a { if-feature "not (f"; type string; } container b { if-feature k; } } identity i { if-feature g; }`), "", options)
			f.Add(
				module("m", version, `import s { prefix s; } typedef r { type leafref { path "../a"; } } grouping g { leaf b { type r; } container c { leaf d { type leafref { path "../../s:l[s:k = current()/../b]/s:v"; } } } } container t { uses g; leaf a { type union { type r; type leafref { path "/t/c/d"; } } } } uses g; choice h { leaf a { type string; } }`),
				module("s", version, `list l { key k; leaf k { type string; } leaf v { type leafref { path "../k"; } } } rpc q { input { leaf a { type leafref { path "/q/b"; } } leaf b { type leafref { path "../../l/v"; } } } }`), "", options)
			f.Add(
				module("m", version, `import s { prefix s; } extension e { argument a; } extension n; m:e x { m:n; s:g { s:x; y:z; } module q { prefix q; q:q; } } grouping g { s:g; leaf a { m:n; m:gone; type string { m:e t; } must "1" { m:n; } } choice c { m:n; leaf b { type string; } } } container t { uses g { m:e u; refine a { m:e r; s:x v; } augment c { m:n; leaf d { type string; } } } } augment /m:t { m:n; uses g { m:n; } } rpc r { input { m:n; } }`),
				module("s", version, `import m { prefix t; } extension g; extentoin x; deviation /t:t/t:a { deviate delete { t:n; t:gone; } } deviation /t:t/t:c { deviate replace { t:n; } deviate add { t:e "a"; t:e; } } deviation /t:r/t:input { deviate not-supported { t:n; } }`), "", options|options<<4&64)
			f.Add(
				module("m", version, `import s { prefix s; } typedef t { type s:u { range "1..2"; } default 0x9; } list l { key "a b"; leaf a { type empty; default ""; } uses s:g { when "c"; refine b { default s:i; mandatory true; } } } leaf-list n { type t; min-elements 3; max-elements 2; } leaf r { type leafref { path "/s:c/s:d"; } default 1.5; }`),
				module("s", version, `typedef u { type int8; default 5; } identity j; identity i { base j; } grouping g { leaf b { type identityref { base j; } } } container c { config false; leaf d { type decimal64 { fraction-digits 1; } default 1.25; } list e { leaf f { type union { type u; type bits { bit a; } type instance-identifier; } default "a a"; } } } deviation /s:c { deviate replace { config true; } }`), "", options)
			f.Add(
				module("m", version, "leaf a { description \"open;\n type string;\n units \"u\"; } leaf b { units one two\"; type string { pattern 'a'  +\n 'b + 'c'; } }"),
				module("s", version, `usse g; inclde m; yang-version "1.1" + x; list l { key "a b; leaf a x; }`), "", options)
		}
	}
	for i, e := range []string{
		`(a | s:b)[1]/c[position() = last()]//@*`, `current()/../a and not(deref(.)/x:b) or -1.5 * * div 2`, `$v[processing-instruction('p')] | /`, `child::a[text( )`,
	} {
		f.Add(module("m", "1.1", `import s { prefix s; } choice c { when "`+e+`"; case d { when '`+e+`'; } } uses s:g { when "a" + "`+e+`"; refine a { must "`+e+`"; } }`),
			module("s", "1.1", `grouping g { leaf a { type string; when "`+e+`"; must "a\n `+e+`"; } } rpc r { input { must "`+e+`"; } }`), "", uint8(i<<1|1))
	}
	for _, set := range codeFixtures {
		texts := []string{"", "", ""}
		for i, path := range slices.Sorted(maps.Keys(set.files)) {
			texts[i] = string(set.files[path].Data)
		}
		f.Add(texts[0], texts[1], texts[2], uint8(1))
	}

	f.Fuzz(func(t *testing.T, first, second, third string, options uint8) {
		set := yang.SchemaSet{
			FS:      fstest.MapFS{"m.yang": {Data: []byte(first)}, "s.yang": {Data: []byte(second)}, "u.yang": {Data: []byte(third)}},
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

		opts := yang.CompileOptions{Policy: policy, RetainAST: options&64 != 0}
		schema, diags := yang.Compile(set, opts)
		failed := false
		for _, d := range diags {
			failed = failed || d.Severity == yang.SeverityError
			text := map[string]string{"m.yang": first, "s.yang": second, "u.yang": third}[d.Location.File]
			if d.Message == "" || d.Location.Line < 1 || d.Location.Column < 1 ||
				d.Location.ByteStart < 0 || d.Location.ByteStart > d.Location.ByteEnd || d.Location.ByteEnd > len(text) {
				t.Errorf("incomplete diagnostic %+v", d)
			}
		}
		if (schema == nil) != failed {
			t.Errorf("schema = %v with diagnostics %+v", schema != nil, diags)
		}
		if _, again := yang.Compile(set, opts); !reflect.DeepEqual(diags, again) {
			t.Errorf("diagnostics differ between runs:\n%+v\n%+v", diags, again)
		}
		if schema != nil {
			view := schema.View(everything{})
			known := !slices.ContainsFunc(diags, func(d yang.Diagnostic) bool {
				return d.Code == yang.CodeUnresolvedLeafref || d.Code == yang.CodeLeafrefDerefInPath
			})
			undefined := slices.ContainsFunc(diags, func(d yang.Diagnostic) bool { return d.Code == yang.CodeUnknownExtension })
			seen := map[*yang.Type]bool{}
			for _, n := range descendants(schema) {
				_, _ = schema.FindSchemaPath(n.SchemaPath())
				_, _ = schema.FindDataPath(n.DataPath())
				for when := range n.When() {
					_ = show(when.Expr)
				}
				for must := range n.Must() {
					_ = show(must.Expr)
				}
				_ = view.IsEnabled(n)
				for e := range n.Extensions() {
					if e.Def == nil && !undefined {
						t.Errorf("extension %s of %s has no definition, which is not reported", e.Name, n.SchemaPath())
					}
				}
				for _, e := range n.Provenance().Extensions {
					if e.Instance == nil || e.Source == 0 {
						t.Errorf("incomplete extension in the provenance of %s", n.SchemaPath())
					}
				}
				if st := n.Statement(); st != nil && (!opts.RetainAST || st.Location != n.Location()) {
					t.Errorf("Statement() of %s = %+v", n.SchemaPath(), st)
				}
				if typed, ok := n.(interface{ Type() *yang.Type }); ok && known {
					if path := typed.Type().LeafrefPath(); path != nil && path.Target == nil {
						t.Errorf("leafref %q of %s has no target, which is not reported", path.Raw, n.SchemaPath())
					}
				}
				switch n := n.(type) {
				case *yang.Leaf:
					checkType(t, n.Type(), seen)
					_, _ = n.Default()
				case *yang.LeafList:
					checkType(t, n.Type(), seen)
					_ = slices.Collect(n.Defaults())
				}
			}
			for m := range schema.Modules() {
				for td := range m.Typedefs() {
					checkType(t, td.Type(), seen)
				}
			}
		}
	})
}

// checkType fails if typ or a type that it depends on is incomplete. It adds the
// types that it has visited to seen, because types can share others many times.
func checkType(t *testing.T, typ *yang.Type, seen map[*yang.Type]bool) {
	t.Helper()
	if seen[typ] {
		return
	}
	if typ == nil || typ.BuiltinKind() == 0 || typ.Effective() == nil {
		t.Fatalf("incomplete type %+v", typ)
	}
	seen[typ] = true
	for member := range typ.UnionMembers() {
		checkType(t, member, seen)
	}
	if typ.DerivedFrom() != nil {
		checkType(t, typ.DerivedFrom(), seen)
	}
}
