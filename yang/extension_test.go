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
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/internal/syntax"
	"github.com/sdcio/yang-go/yang"
)

// uses writes each extension as the module and name of its definition, or its own
// name in question marks if it has none, and its argument.
func uses(all iter.Seq[*yang.ExtensionInstance]) string {
	var texts []string
	for e := range all {
		texts = append(texts, use(e))
	}
	return strings.Join(texts, ", ")
}

func use(e *yang.ExtensionInstance) string {
	text := "?" + e.Name + "?"
	if e.Def != nil {
		text = e.Def.Module.Name() + ":" + e.Def.Name
	}
	if e.HasArgument {
		text += "=" + e.Argument
	}
	return text
}

// provided writes the extensions in the Provenance of n, each after its source.
func provided(n yang.Node) string {
	sources := map[yang.ExtensionSource]string{
		yang.ExtensionFromGrouping: "grouping ", yang.ExtensionFromUses: "uses ", yang.ExtensionFromAugment: "augment ",
	}
	var texts []string
	for _, e := range n.Provenance().Extensions {
		texts = append(texts, sources[e.Source]+use(e.Instance))
	}
	return strings.Join(texts, ", ")
}

func checkExtensions(t *testing.T, schema *yang.Schema, want map[string]string) {
	t.Helper()
	for path, extensions := range want {
		if got := uses(mustNode(t, schema, path).Extensions()); got != extensions {
			t.Errorf("Extensions() of %s = %q, want %q", path, got, extensions)
		}
	}
}

func checkProvided(t *testing.T, schema *yang.Schema, want map[string]string) {
	t.Helper()
	for path, extensions := range want {
		if got := provided(mustNode(t, schema, path)); got != extensions {
			t.Errorf("Provenance().Extensions of %s = %q, want %q", path, got, extensions)
		}
	}
}

// extending has a module x with the extensions e and f, which take an argument, and
// n, which takes none.
func extending() *fileSet {
	return newSet().importOnly("x.yang", module("x", "1.1", `extension e { argument a; } extension f { argument a; } extension n;`))
}

const importX = "import x { prefix x; }\n"

func TestExtensionDefs(t *testing.T) {
	for _, version := range bothVersions {
		schema := newSet().
			implement("m.yang", module("m", version, `include s;
extension full { argument name { yin-element true; } status deprecated; description "about full"; reference "RFC 1"; }
extension plain { argument name; }`)).
			unlisted("s.yang", submodule("s", version, `extension part;`)).
			mustCompile(t)
		m := schema.Module("m")
		defs := slices.Collect(m.ExtensionDefs())
		if len(defs) != 3 {
			t.Fatalf("YANG %s: %d definitions, want 3", version, len(defs))
		}
		location := defs[0].Location
		if location.File != "m.yang" || location.Line != 3 || location.Column != 1 {
			t.Errorf("Location = %+v, want m.yang:3:1", location)
		}
		for i, want := range []yang.ExtensionDef{
			{Name: "full", Module: m, Argument: "name", YinElement: true, Status: yang.StatusDeprecated, Description: "about full", Reference: "RFC 1"},
			{Name: "plain", Module: m, Argument: "name"},
			{Name: "part", Module: m},
		} {
			want.Location = defs[i].Location
			if *defs[i] != want {
				t.Errorf("YANG %s: definition %+v, want %+v", version, *defs[i], want)
			}
		}
	}
}

func TestExtensionsOnDefinitions(t *testing.T) {
	for _, version := range bothVersions {
		for _, schema := range extending().
			implement("m.yang", module("m", version, importX+`include s;
x:e module;
feature f { x:e feature; }
identity i { x:e identity; }
typedef t { x:e typedef; type string { x:e inner; length 1 { x:e hidden; } } }
leaf a { type t { x:e outer; } }
leaf b { type t; }`)).
			unlisted("s.yang", submodule("s", version, `import x { prefix y; } y:e submodule;`)).valid(t) {
			m := schema.Module("m")
			outer := leafType(t, schema, "/a")
			td := firstOf(m.Typedefs())
			for name, tt := range map[string]struct {
				got  iter.Seq[*yang.ExtensionInstance]
				want string
			}{
				"module":            {m.Extensions(), "x:e=module, x:e=submodule"},
				"feature":           {firstOf(m.Features()).Extensions(), "x:e=feature"},
				"identity":          {firstOf(m.Identities()).Extensions(), "x:e=identity"},
				"typedef":           {td.Extensions(), "x:e=typedef"},
				"type of a typedef": {td.Type().Extensions(), "x:e=inner"},
				"type of a leaf":    {outer.Extensions(), "x:e=outer"},
				"level below":       {outer.DerivedFrom().Extensions(), "x:e=inner"},
				"effective":         {outer.Effective().Extensions(), "x:e=inner"},
				"without any":       {leafType(t, schema, "/b").Extensions(), ""},
			} {
				if got := uses(tt.got); got != tt.want {
					t.Errorf("YANG %s: Extensions() of %s = %q, want %q", version, name, got, tt.want)
				}
			}
		}
	}
}

// Every node statement keeps what stands directly in it, and nothing else.
func TestExtensionsOnNodes(t *testing.T) {
	for _, schema := range extending().implement("m.yang", module("m", "1.1", importX+`
container c { x:e c; x:n; config true { x:e hidden; }
  list l { x:e l; key k; leaf k { x:e k; type string; } action a { x:e a; input { x:e in; leaf i { type string; } } } }
  leaf-list ll { x:e ll; type string; }
  choice h { x:e h; case s { x:e s; leaf sa { type string; } } leaf short { x:e short; type string; } }
  anydata d { x:e d; } anyxml x { x:e x; } }
rpc r { x:e r; output { x:e out; leaf o { type string; } } }
notification e { x:e e; }`)).valid(t) {
		checkExtensions(t, schema, map[string]string{
			"/m:c": "x:e=c, x:n", "/m:c/l": "x:e=l", "/m:c/l/k": "x:e=k", "/m:c/l/a": "x:e=a", "/m:c/l/a/input": "x:e=in",
			"/m:c/l/a/output": "", "/m:c/l/a/input/i": "", "/m:c/ll": "x:e=ll", "/m:c/h": "x:e=h", "/m:c/h/s": "x:e=s",
			"/m:c/h/short": "", "/m:c/h/short/short": "x:e=short", "/m:c/d": "x:e=d", "/m:c/x": "x:e=x",
			"/m:r": "x:e=r", "/m:r/input": "", "/m:r/output": "x:e=out", "/m:e": "x:e=e",
		})
	}
}

func TestExtensionInstance(t *testing.T) {
	for _, retain := range []bool{false, true} {
		set := extending().implement("m.yang", module("m", "1", importX+`container c {
  x:e "a" + "b" { leaf l { type string; } x:n; other; } }`))
		schema, diags := yang.Compile(yang.SchemaSet{FS: set.files, Modules: set.inputs}, yang.CompileOptions{RetainAST: retain})
		if schema == nil || len(diags) != 0 {
			t.Fatalf("diagnostics = %+v", diags)
		}
		e := firstOf(mustNode(t, schema, "/m:c").Extensions())
		if e.Name != "x:e" || e.Def != firstOf(schema.Module("x").ExtensionDefs()) || e.Argument != "ab" || !e.HasArgument ||
			e.Location.File != "m.yang" || e.Location.Line != 4 || e.Location.Column != 3 {
			t.Errorf("instance = %+v", e)
		}
		subs := e.Substatements
		if len(subs) != 3 {
			t.Fatalf("Substatements = %+v, want three", subs)
		}
		if leaf := subs[0]; leaf.Prefix != "" || leaf.Keyword != "leaf" || leaf.Argument != "l" || !leaf.HasArgument || leaf.Location.Column != 19 ||
			len(leaf.Substatements) != 1 || leaf.Substatements[0].Keyword != "type" || leaf.Substatements[0].Argument != "string" {
			t.Errorf("first substatement = %+v", leaf)
		}
		if n := subs[1]; n.Prefix != "x" || n.Keyword != "n" || n.HasArgument || n.Substatements != nil {
			t.Errorf("second substatement = %+v", n)
		}
	}
}

func TestUnknownExtension(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix p; } container c { p:gone a; m:own; p:there; }`)).
		importOnly("n.yang", module("n", "1.1", `extension there;`)).
		check(t, yang.SeverityWarning, "m.yang unknown_extension p:gone 2:38", "m.yang unknown_extension m:own 2:48")
	checkExtensions(t, schema, map[string]string{"/m:c": "?p:gone?=a, ?m:own?, n:there"})
}

func TestExtensionArguments(t *testing.T) {
	for _, version := range bothVersions {
		extending().implement("m.yang", module("m", version, importX+`x:e; x:n a; x:e ""; x:n;`)).
			checkErrors(t, "m.yang syntax_error x:e 3:1", "m.yang syntax_error x:n 3:10")
	}
	newSet().implement("m.yang", module("m", "1.1", `leaf a { y:e; type string; }`)).
		checkErrors(t, "m.yang syntax_error y:e 2:10")
}

// Extensions are checked once wherever they stand, used or not.
func TestExtensionsAreCheckedEverywhere(t *testing.T) {
	for name, tt := range map[string]struct{ body, want string }{
		"unused grouping":         {`grouping g { leaf a { m:x; type string; } }`, "2:23"},
		"grouping used twice":     {`grouping g { m:x; leaf a { type string; } } container a { uses g; } container b { uses g; }`, "2:14"},
		"substatement of a type":  {`typedef t { type string { length 1 { m:x; } } }`, "2:38"},
		"description":             {`description "d" { m:x; }`, "2:19"},
		"import":                  {`import o { prefix o { m:x; } }`, "2:23"},
		"uses":                    {`grouping g; uses g { m:x; }`, "2:22"},
		"refine":                  {`grouping g { leaf a { type string; } } uses g { refine a { m:x; } }`, "2:60"},
		"deviation":               {`leaf a { type string; } deviation /m:a { m:x; deviate add; }`, "2:42"},
		"deviate not-supported":   {`leaf a { type string; } leaf b { type string; } deviation /m:a { deviate not-supported { m:x; } }`, "2:90"},
		"extension":               {`extension e; m:e { m:x; }`, "2:20"},
		"statement in extension":  {`extension e; m:e { container c { m:x; } }`, "2:34"},
		"extension in definition": {`extension e { m:x; }`, "2:15"},
	} {
		for _, version := range bothVersions {
			for modeName, mode := range policyModes {
				_, diags := newSet().implement("m.yang", module("m", version, tt.body)).
					importOnly("o.yang", module("o", "1", ``)).compile(mode)
				var got []string
				for _, d := range diags {
					if d.Code != yang.CodeDeviateNotSupportedRetained {
						got = append(got, located(d))
					}
				}
				if want := "m.yang unknown_extension m:x " + tt.want; !slices.Equal(got, []string{want}) {
					t.Errorf("%s/%s/%s: findings = %q, want %q", name, version, modeName, got, want)
				}
			}
		}
	}
	newSet().importOnly("m.yang", module("m", "1.1", `leaf a { type string; m:x; } augment /m:a { m:y; }`)).
		check(t, yang.SeverityWarning, "m.yang empty_augment augment 2:30", "m.yang unknown_extension m:x 2:23", "m.yang unknown_extension m:y 2:45")
}

// Statements in an extension can give prefixes another meaning, and those that
// YANG does not have can mean anything.
func TestContentOfExtensions(t *testing.T) {
	for name, tt := range map[string]struct {
		versions []string
		body     string
		want     []string
	}{
		"undeclared prefix": {bothVersions, `m:e { y:z; }`, []string{"m.yang syntax_error y:z 2:20"}},
		"wrong argument":    {bothVersions, `m:e { leaf a { m:e b; type string; } }`, []string{"m.yang syntax_error m:e 2:33"}},
		"module":            {bothVersions, `m:e { module n { namespace "urn:n"; prefix m; m:z; y:z; container c { y:z; } } }`, nil},
		"import":            {bothVersions, `m:e { import o { prefix y; } y:z; m:z; }`, nil},
		"unknown statement": {[]string{"1"}, `m:e { anything { y:z; m:z; } }`, nil},
		"below another one": {bothVersions, `m:e { m:z { m:y; } }`, []string{"m.yang unknown_extension m:z 2:20", "m.yang unknown_extension m:y 2:26"}},
	} {
		for _, version := range tt.versions {
			_, diags := newSet().implement("m.yang", module("m", version, `extension e; `+tt.body)).compile(yang.PolicyStrict)
			var got []string
			for _, d := range diags {
				got = append(got, located(d))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s/%s: findings = %q, want %q", name, version, got, tt.want)
			}
		}
	}
}

// Nothing is reported that can be a consequence of another error.
func TestExtensionsAfterErrors(t *testing.T) {
	for name, tt := range map[string]struct {
		set  *fileSet
		want []string
	}{
		"missing module": {newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; } n:a; n:b c;`)),
			[]string{"m.yang missing_import import 2:8"}},
		"broken module": {newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; } n:a;`)).importOnly("n.yang", `module n { prefix n; }`),
			[]string{"n.yang syntax_error module 1:1"}},
		"missing submodule": {newSet().implement("m.yang", module("m", "1.1", `include s; m:a;`)),
			[]string{"m.yang missing_import include 2:9"}},
		"misspelled definition": {newSet().implement("m.yang", module("m", "1.1", `extention a; m:a;`)),
			[]string{"m.yang syntax_error extention 2:1"}},
		"broken definition": {newSet().implement("m.yang", module("m", "1.1", `extension a { status x; argument b c; } extension 1; m:a; m:b;`)),
			[]string{"m.yang syntax_error argument 2:36", "m.yang syntax_error status 2:22", "m.yang syntax_error extension 2:51"}},
		"broken argument": {newSet().implement("m.yang", module("m", "1.1", `extension a { argument 1; } m:a b; m:a;`)),
			[]string{"m.yang syntax_error argument 2:24"}},
		"broken import": {newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; prefix o; } import 1 { prefix p; } p:a;`)).importOnly("n.yang", module("n", "1.1", ``)),
			[]string{"m.yang syntax_error prefix 2:22", "m.yang syntax_error import 2:41"}},
		"two definitions": {newSet().implement("m.yang", module("m", "1.1", `extension a; extension a { argument b; } m:a; m:a b;`)),
			[]string{"m.yang syntax_error extension 2:24"}},
		"one prefix for two modules": {newSet().implement("m.yang", module("m", "1.1", `import n { prefix m; } m:a;`)).importOnly("n.yang", module("n", "1.1", ``)),
			[]string{"m.yang syntax_error prefix 2:19"}},
	} {
		t.Run(name, func(t *testing.T) { tt.set.checkErrors(t, tt.want...) })
	}
}

// In YANG 1.0 a submodule must include what it uses (RFC 6020 §6.3.1).
func TestExtensionsOfSubmodules(t *testing.T) {
	set := func(version, includes string) *fileSet {
		return newSet().
			implement("m.yang", module("m", version, `include s; include u; extension top; m:part; container c { uses g; }`)).
			unlisted("s.yang", submodule("s", version, includes+` own:part; grouping g { leaf a { own:part; type string; } }`)).
			unlisted("u.yang", submodule("u", version, `extension part;`))
	}
	for _, version := range bothVersions {
		schema := set(version, `include u;`).mustCompile(t)
		checkExtensions(t, schema, map[string]string{"/m:c/a": "m:part"})
		if got := uses(schema.Module("m").Extensions()); got != "m:part, m:part" {
			t.Errorf("YANG %s: Extensions() of the module = %q", version, got)
		}
	}
	set("1.1", ``).mustCompile(t)
	schema := set("1", ``).check(t, yang.SeverityWarning, "s.yang unknown_extension own:part 2:2", "s.yang unknown_extension own:part 2:34")
	checkExtensions(t, schema, map[string]string{"/m:c/a": "?own:part?"})

	top := func(version string) *fileSet {
		return newSet().implement("m.yang", module("m", version, `include s; extension top;`)).unlisted("s.yang", submodule("s", version, `own:top;`))
	}
	top("1.1").mustCompile(t)
	top("1").check(t, yang.SeverityWarning, "s.yang unknown_extension own:top 2:1")
}

// A submodule that revisions of a module share is reported once, but has the
// definitions of each revision.
func TestExtensionsOfSharedSubmodule(t *testing.T) {
	schema := newSet().
		implement("m2.yang", module("m", "1.1", `include s; revision 2022-01-01; extension e;`)).
		importOnly("m1.yang", module("m", "1.1", `include s; revision 2021-01-01; extension e;`)).
		unlisted("s.yang", submodule("s", "1.1", `own:e; own:gone;`)).
		check(t, yang.SeverityWarning, "s.yang unknown_extension own:gone 2:8")
	for m := range schema.Modules() {
		if e := firstOf(m.Extensions()); e.Def == nil || e.Def.Module != m {
			t.Errorf("revision %s: definition = %+v, want its own", m.Revision(), e.Def)
		}
	}
}

// A prefix has the meaning of the file with the grouping, not of the one that uses it.
func TestExtensionsInGrouping(t *testing.T) {
	for _, schema := range newSet().
		implement("m.yang", module("m", "1.1", `import g { prefix g; } import y { prefix p; } uses g:g; container o { uses g:g; p:e; }`)).
		importOnly("g.yang", module("g", "1.1", `import x { prefix p; } grouping g { p:e grouping; container c { p:e c; leaf a { g:own; type string; } } } extension own;`)).
		importOnly("x.yang", module("x", "1.1", `extension e { argument a; }`)).
		importOnly("y.yang", module("y", "1.1", `extension e;`)).valid(t) {
		checkExtensions(t, schema, map[string]string{"/m:c": "x:e=c", "/m:o/c": "x:e=c", "/m:c/a": "g:own", "/m:o/c/a": "g:own", "/m:o": "y:e"})
		if first, second := firstOf(mustNode(t, schema, "/m:c").Extensions()), firstOf(mustNode(t, schema, "/m:o/c").Extensions()); first != second {
			t.Error("two uses of a grouping do not share the extension")
		}
	}
}

func TestExtensionsInRefine(t *testing.T) {
	for _, version := range bothVersions {
		for _, schema := range extending().implement("m.yang", module("m", version, importX+`
grouping g { container c { x:e own; leaf a { type string; } } }
grouping h { uses g { refine c { x:e inner; } } }
container o { uses h { refine c { x:e outer; x:n; } refine c/a { x:e a; } refine c { x:f last; } } }
container p { uses g; }`)).valid(t) {
			checkExtensions(t, schema, map[string]string{
				"/m:o/c": "x:e=own, x:e=inner, x:e=outer, x:n, x:f=last", "/m:o/c/a": "x:e=a", "/m:p/c": "x:e=own", "/m:p/c/a": "",
			})
		}
	}
}

func TestExtensionsInDeviate(t *testing.T) {
	const target = `import x { prefix p; } leaf a { p:e one; p:e two; p:f one; p:n; type string; }`
	for change, want := range map[string]string{
		`deviate add { x:e one; x:n; }`:                                   "x:e=one, x:e=two, x:f=one, x:n, x:e=one, x:n",
		`deviate replace { x:e three; x:e four; }`:                        "x:f=one, x:n, x:e=three, x:e=four",
		`deviate replace { x:n; }`:                                        "x:e=one, x:e=two, x:f=one, x:n",
		`deviate delete { x:e one; x:n; }`:                                "x:e=two, x:f=one",
		`deviate delete { x:e three; x:f two; }`:                          "x:e=one, x:e=two, x:f=one, x:n",
		`deviate delete { x:e one; } deviate add { x:e one; units "u"; }`: "x:e=two, x:f=one, x:n, x:e=one",
	} {
		for _, version := range bothVersions {
			set := extending().
				implement("m.yang", module("m", version, target)).
				implement("d.yang", module("d", version, importX+"import m { prefix t; }\ndeviation /t:a { x:e ignored; "+change+" }"))
			for _, schema := range set.valid(t) {
				checkExtensions(t, schema, map[string]string{"/m:a": want})
				if got := len(mustNode(t, schema, "/m:a").Provenance().Deviations); got != 1 {
					t.Errorf("%s: %d deviations, want 1", change, got)
				}
			}
		}
	}
}

// A deviation concerns one expansion of a grouping, and comes after its refines.
func TestDeviatedExtensionsOfGrouping(t *testing.T) {
	for _, schema := range extending().
		implement("m.yang", module("m", "1.1", importX+`grouping g { x:e g; leaf a { x:e own; type string; } }
container c { uses g { refine a { x:e refined; } } } container d { uses g; } choice h { leaf s { x:e s; type string; } } rpc r;`)).
		implement("d.yang", module("d", "1.1", importX+`import m { prefix t; }
deviation /t:c/t:a { deviate delete { x:e refined; x:e g; } }
deviation /t:h/t:s { deviate add { x:e case; } }
deviation /t:r/t:input { deviate add { x:e input; } }`)).valid(t) {
		checkExtensions(t, schema, map[string]string{
			"/m:c/a": "x:e=own", "/m:d/a": "x:e=own", "/m:h/s": "x:e=case", "/m:h/s/s": "x:e=s", "/m:r/input": "x:e=input", "/m:r/output": "",
		})
		checkProvided(t, schema, map[string]string{"/m:c/a": "grouping x:e=g", "/m:d/a": "grouping x:e=g"})
	}
}

// Without a definition, the module and name still tell which uses are the same.
func TestDeviatedUnknownExtensions(t *testing.T) {
	schema := extending().
		implement("m.yang", module("m", "1.1", `import x { prefix p; } leaf a { p:gone; p:lost; type string; }`)).
		implement("d.yang", module("d", "1.1", importX+`import m { prefix t; } deviation /t:a { deviate delete { x:gone; } }`)).
		check(t, yang.SeverityWarning, "m.yang unknown_extension p:gone 2:33", "m.yang unknown_extension p:lost 2:41", "d.yang unknown_extension x:gone 3:58")
	checkExtensions(t, schema, map[string]string{"/m:a": "?p:lost?"})
}

// An input that is not supported becomes like one that is not written.
func TestExtensionsOfUnsupportedInput(t *testing.T) {
	set := extending().implement("m.yang", module("m", "1.1", importX+
		`rpc r { input { x:e in; leaf a { type string; } } } deviation /m:r/m:input { deviate not-supported; }`))
	checkExtensions(t, set.compileStrict(t), map[string]string{"/m:r/input": ""})
}

func TestExtensionsInProvenance(t *testing.T) {
	for _, version := range bothVersions {
		for _, schema := range extending().implement("m.yang", module("m", version, importX+`
grouping inner { x:e g1; container c { leaf a { type string; } } leaf b { x:e own; type string; } }
grouping outer { x:e g2; x:n; uses inner { x:e u1; augment c { x:e a1; leaf d { type string; } } } leaf f { type string; } }
container t { uses outer { x:e u2; } leaf plain { type string; } choice h { case i { leaf j { type string; } } } }
augment /m:t { x:e a2; leaf k { type string; } container l { leaf m { type string; } } }
augment /m:t/m:h { x:e a3; leaf short { type string; } case long { leaf n { type string; } } }`)).valid(t) {
			const nested = "grouping x:e=g1, uses x:e=u1, grouping x:e=g2, grouping x:n, uses x:e=u2"
			checkProvided(t, schema, map[string]string{
				"/m:t": "", "/m:t/c": nested, "/m:t/b": nested, "/m:t/c/a": "", "/m:t/c/d": "augment x:e=a1",
				"/m:t/f": "grouping x:e=g2, grouping x:n, uses x:e=u2", "/m:t/plain": "",
				"/m:t/k": "augment x:e=a2", "/m:t/l": "augment x:e=a2", "/m:t/l/m": "",
				"/m:t/h/short": "augment x:e=a3", "/m:t/h/short/short": "", "/m:t/h/long": "augment x:e=a3", "/m:t/h/long/n": "", "/m:t/h/i": "",
			})
			checkExtensions(t, schema, map[string]string{"/m:t/c": "", "/m:t/b": "x:e=own", "/m:t/k": "", "/m:t/c/d": ""})
		}
	}
	// A uses inside an augment comes before it.
	for _, schema := range extending().
		implement("b.yang", module("b", "1.1", `container t;`)).
		implement("m.yang", module("m", "1.1", importX+`import b { prefix b; }
grouping g { x:e g; leaf a { type string; } } augment /b:t { x:e augment; uses g { x:e uses; } }`)).valid(t) {
		checkProvided(t, schema, map[string]string{"/b:t/m:a": "grouping x:e=g, uses x:e=uses, augment x:e=augment"})
	}
}

// Callers cannot change the schema through a Provenance.
func TestProvenanceExtensionsAreCopied(t *testing.T) {
	for _, schema := range extending().implement("m.yang", module("m", "1.1", importX+`grouping g { x:n; leaf a { type string; } } uses g;`)).valid(t) {
		a := mustNode(t, schema, "/m:a")
		a.Provenance().Extensions[0] = yang.ProvenanceExtension{}
		if got := provided(a); got != "grouping x:n" {
			t.Errorf("after a change of the result: %q", got)
		}
	}
}

func TestExtensionsInMust(t *testing.T) {
	for _, schema := range extending().implement("m.yang", module("m", "1.1", importX+`
grouping g { leaf a { type string; must "1" { x:e own; error-message "m" { x:e hidden; } } must "1" { error-message "m"; } must "1" { error-message "m"; } } }
container c { uses g { refine a { must "2" { x:n; } } } } container d { uses g; }
deviation /m:d/m:a { deviate add { must "3" { x:f d; } } }`)).valid(t) {
		for path, want := range map[string][]string{"/m:c/a": {"x:e=own", "", "", "x:n"}, "/m:d/a": {"x:e=own", "", "", "x:f=d"}} {
			var got []string
			for must := range mustNode(t, schema, path).Must() {
				got = append(got, uses(slices.Values(must.Extensions)))
			}
			if !slices.Equal(got, want) {
				t.Errorf("extensions in the must statements of %s = %q, want %q", path, got, want)
			}
		}
		first := slices.Collect(mustNode(t, schema, "/m:c/a").Must())
		if second := firstOf(mustNode(t, schema, "/m:d/a").Must()); first[0] != second || first[1] != first[2] {
			t.Error("equal must expressions are not shared")
		}
	}
}

// The extensions of these RFCs define data, but not that of the module.
func TestStructuresStayExtensions(t *testing.T) {
	for _, schema := range newSet().
		importOnly("ietf-yang-structure-ext.yang", module("ietf-yang-structure-ext", "1.1", `extension structure { argument name; } extension augment-structure { argument path; }`)).
		importOnly("ietf-restconf.yang", module("ietf-restconf", "1.1", `extension yang-data { argument name; }`)).
		importOnly("ietf-yang-metadata.yang", module("ietf-yang-metadata", "1.1", `extension annotation { argument name; }`)).
		implement("m.yang", module("m", "1.1", `
import ietf-yang-structure-ext { prefix sx; } import ietf-restconf { prefix rc; } import ietf-yang-metadata { prefix md; }
grouping g { leaf a { type string; } } leaf only { type string; }
sx:structure s { container c { uses g; } } sx:augment-structure "/m:s/m:c" { leaf b { type string; } }
rc:yang-data y { container d { leaf a { type string; } } } md:annotation n { type string; }`)).valid(t) {
		if got := names(schema.SchemaChildren()); got != "only" {
			t.Errorf("nodes = %q, want only the leaf", got)
		}
		const want = "ietf-yang-structure-ext:structure=s, ietf-yang-structure-ext:augment-structure=/m:s/m:c, ietf-restconf:yang-data=y, ietf-yang-metadata:annotation=n"
		if got := uses(schema.Module("m").Extensions()); got != want {
			t.Errorf("Extensions() = %q, want %q", got, want)
		}
		if e := firstOf(schema.Module("m").Extensions()); len(e.Substatements) != 1 || e.Substatements[0].Argument != "c" {
			t.Errorf("content of the structure = %+v", e.Substatements)
		}
	}
}

// compileRetaining compiles s with the source statements.
func (s *fileSet) compileRetaining(t *testing.T, mode yang.PolicyMode) *yang.Schema {
	t.Helper()
	schema, diags := yang.Compile(s.schemaSet(),
		yang.CompileOptions{Policy: yang.CompilePolicy{Mode: mode}, RetainAST: true})
	if schema == nil {
		t.Fatalf("no schema: %+v", diags)
	}
	return schema
}

// source writes st as YANG on one line.
func source(st *yang.RawStatement) string {
	if st == nil {
		return ""
	}
	text := st.Keyword
	if st.Prefix != "" {
		text = st.Prefix + ":" + text
	}
	if st.HasArgument {
		text += fmt.Sprintf(" %q", st.Argument)
	}
	if len(st.Substatements) == 0 {
		return text + ";"
	}
	text += " {"
	for i := range st.Substatements {
		text += " " + source(&st.Substatements[i])
	}
	return text + " }"
}

func TestRetainedStatements(t *testing.T) {
	set := extending().
		implement("m.yang", module("m", "1.1", importX+`include s;
grouping g { leaf a { x:e own; type string; } }
container c { uses g { refine a { x:e refined; description "d"; } } }
uses g; choice h { leaf s { type string; } } rpc r { input { leaf i { type int8; } } }
deviation /m:c/m:a { deviate replace { type int8; } }`)).
		unlisted("s.yang", submodule("s", "1.1", `leaf b { type string; }`))

	for _, schema := range set.valid(t) {
		for _, n := range descendants(schema) {
			if n.Statement() != nil {
				t.Errorf("Statement() of %s = %+v without RetainAST", n.SchemaPath(), n.Statement())
			}
		}
		for st := range schema.Module("m").Statements() {
			t.Errorf("Statements() has %s without RetainAST", st.Argument)
		}
	}

	for _, mode := range policyModes {
		schema := set.compileRetaining(t, mode)
		const leaf = `leaf "a" { x:e "own"; type "string"; }`
		for path, want := range map[string]string{
			"/m:c": `container "c" { uses "g" { refine "a" { x:e "refined"; description "d"; } } }`,
			"/m:a": leaf, "/m:c/a": leaf, "/m:b": `leaf "b" { type "string"; }`,
			"/m:h/s": "", "/m:h/s/s": `leaf "s" { type "string"; }`,
			"/m:r": `rpc "r" { input { leaf "i" { type "int8"; } } }`, "/m:r/input": `input { leaf "i" { type "int8"; } }`, "/m:r/output": "",
		} {
			if got := source(mustNode(t, schema, path).Statement()); got != want {
				t.Errorf("Statement() of %s = %s, want %s", path, got, want)
			}
		}
		a := mustNode(t, schema, "/m:a")
		if a.Statement() != mustNode(t, schema, "/m:c/a").Statement() {
			t.Error("the nodes of a grouping do not share the statement")
		}
		if a.Statement().Location != a.Location() {
			t.Errorf("Location = %+v, want %+v", a.Statement().Location, a.Location())
		}
		checkExtensions(t, schema, map[string]string{"/m:c/a": "x:e=own, x:e=refined"})

		sources := slices.Collect(schema.Module("m").Statements())
		if len(sources) != 2 || sources[0].Keyword != "module" || sources[1].Keyword != "submodule" {
			t.Fatalf("Statements() = %+v, want those of the module and its submodule", sources)
		}
		if got, want := source(sources[1]), `submodule "s" { yang-version "1.1"; belongs-to "m" { prefix "own"; } leaf "b" { type "string"; } }`; got != want {
			t.Errorf("source of the submodule = %s, want %s", got, want)
		}
		if &sources[1].Substatements[2] != mustNode(t, schema, "/m:b").Statement() {
			t.Error("a node and its module do not share the statement")
		}
		if x := slices.Collect(schema.Module("x").Statements()); len(x) != 1 || x[0].Argument != "x" {
			t.Errorf("source of the import-only module = %+v", x)
		}
	}
}

// No type in a schema can refer to a statement of the parser or to what the
// compiler works with, so nothing keeps them alive.
func TestSchemaHoldsNoParsedStatement(t *testing.T) {
	internal := reflect.TypeFor[syntax.Statement]().PkgPath()
	working := []string{"compiler", "draft", "unit", "extension"}
	seen := map[reflect.Type]bool{}
	var visit func(typ reflect.Type, path string)
	visit = func(typ reflect.Type, path string) {
		if seen[typ] {
			return
		}
		seen[typ] = true
		if typ.PkgPath() == internal || typ.PkgPath() == reflect.TypeFor[yang.Schema]().PkgPath() && slices.Contains(working, typ.Name()) {
			t.Errorf("%s is a %v", path, typ)
		}
		switch typ.Kind() {
		case reflect.Map:
			visit(typ.Key(), path)
			visit(typ.Elem(), path)
		case reflect.Pointer, reflect.Slice, reflect.Array:
			visit(typ.Elem(), path)
		case reflect.Struct:
			for i := range typ.NumField() {
				visit(typ.Field(i).Type, path+"."+typ.Field(i).Name)
			}
		}
	}
	for _, typ := range []reflect.Type{
		reflect.TypeFor[yang.Schema](), reflect.TypeFor[yang.Container](), reflect.TypeFor[yang.List](), reflect.TypeFor[yang.Leaf](),
		reflect.TypeFor[yang.LeafList](), reflect.TypeFor[yang.Choice](), reflect.TypeFor[yang.Case](), reflect.TypeFor[yang.AnyData](),
		reflect.TypeFor[yang.AnyXML](), reflect.TypeFor[yang.RPC](), reflect.TypeFor[yang.Action](), reflect.TypeFor[yang.Input](),
		reflect.TypeFor[yang.Output](), reflect.TypeFor[yang.Notification](),
	} {
		visit(typ, typ.Name())
	}
}

// Two revisions of a module share a file. One lacks the extension, the other one
// defines it in a way that does not fit. Neither finding hides the other.
func TestExtensionInFileOfSeveralModules(t *testing.T) {
	s := strings.Replace(submodule("s", "1.1", `own:x;`), "belongs-to m", "belongs-to n", 1)
	const lacks, differs = "s.yang unknown_extension own:x 2:1", "s.yang syntax_error own:x 2:1"
	newSet().importOnly("n1.yang", module("n", "1.1", `include s; revision 2020-01-01;`)).
		implement("n2.yang", module("n", "1.1", `include s; revision 2021-01-01; extension x { argument a; }`)).
		unlisted("s.yang", s).
		checkBoth(t, []string{lacks, differs}, []string{lacks, differs}, false)
}
