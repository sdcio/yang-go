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

// leafType returns the type of the leaf or leaf-list at path.
func leafType(t *testing.T, schema *yang.Schema, path string) *yang.Type {
	t.Helper()
	switch n := mustFind(t, schema, path).(type) {
	case *yang.Leaf:
		return n.Type()
	case *yang.LeafList:
		return n.Type()
	default:
		t.Fatalf("%s is a %T, which has no type", path, n)
		return nil
	}
}

// levels lists the typedefs from typ down to its builtin type as module:name,
// and "-" for a level without a typedef.
func levels(typ *yang.Type) string {
	var all []string
	for ; typ != nil; typ = typ.DerivedFrom() {
		if td := typ.Typedef(); td != nil {
			all = append(all, td.Module().Name()+":"+td.Name())
		} else {
			all = append(all, "-")
		}
	}
	return strings.Join(all, " ")
}

func TestTypeLevels(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; }
typedef second { type first; }
typedef first { type x:base; }
leaf a { type second; }
leaf b { type m:first; }
leaf c { type uint8; }
leaf-list d { type x:base; }`)).
		importOnly("n.yang", module("n", "1", `typedef base { type uint8; }`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/m:a": "m:second m:first n:base -",
		"/m:b": "m:first n:base -",
		"/m:c": "-",
		"/m:d": "n:base -",
	} {
		typ := leafType(t, schema, path)
		if got := levels(typ); got != want {
			t.Errorf("%s: levels = %q, want %q", path, got, want)
		}
		for level := typ; level != nil; level = level.DerivedFrom() {
			if level.BuiltinKind() != yang.BuiltinUint8 {
				t.Errorf("%s: BuiltinKind() = %v at %q, want BuiltinUint8 at every level", path, level.BuiltinKind(), levels(level))
			}
		}
		effective := typ.Effective()
		if effective.BuiltinKind() != yang.BuiltinUint8 || levels(effective) != "-" || effective.Effective() != effective {
			t.Errorf("%s: Effective() = %q of kind %v, want a uint8 without levels", path, levels(effective), effective.BuiltinKind())
		}
	}
	if a, b := leafType(t, schema, "/m:a"), leafType(t, schema, "/m:b"); a.Typedef().Type() != a.DerivedFrom() || a.DerivedFrom().Typedef() != b.Typedef() {
		t.Error("levels do not lead to the types of the typedefs, or leaves do not share typedefs")
	}
}

func TestTypedefProperties(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1", `
typedef full {
  type string;
  units "seconds";
  default "x";
  status deprecated;
  description "about full";
  reference "RFC 1";
}
typedef plain { type string; }
leaf a { type full; }
leaf b { type plain; }`))
	full := leafType(t, schema, "/m:a").Typedef()
	if value, ok := full.Default(); value != "x" || !ok {
		t.Errorf("Default() = %q, %v; want x, true", value, ok)
	}
	if full.Units() != "seconds" || full.Status() != yang.StatusDeprecated || full.Description() != "about full" || full.Reference() != "RFC 1" {
		t.Errorf("full = %q, %v, %q, %q", full.Units(), full.Status(), full.Description(), full.Reference())
	}
	if loc := full.Location(); loc.File != "test.yang" || loc.Module != "m" || loc.Line != 3 || loc.Column != 1 {
		t.Errorf("Location() = %+v, want test.yang:3:1 in m", loc)
	}
	plain := leafType(t, schema, "/m:b").Typedef()
	if value, ok := plain.Default(); value != "" || ok {
		t.Errorf("Default() = %q, %v; want none", value, ok)
	}
	if plain.Units() != "" || plain.Status() != yang.StatusCurrent || plain.Description() != "" || plain.Reference() != "" {
		t.Errorf("plain = %q, %v, %q, %q", plain.Units(), plain.Status(), plain.Description(), plain.Reference())
	}
}

// Module.Typedefs has what other modules can use, from the module and its
// submodules.
func TestModuleTypedefs(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `include s; typedef b { type string; } container c { typedef local { type string; } } typedef a { type b; }`)).
		unlisted("s.yang", submodule("s", "1.1", `typedef c { type string; }`)).
		importOnly("n.yang", module("n", "1", `typedef d { type string; } grouping g { typedef local { type string; } }`)).
		mustCompile(t)
	for name, want := range map[string]string{"m": "b a c", "n": "d"} {
		m := schema.Module(name)
		var got []string
		for td := range m.Typedefs() {
			got = append(got, td.Name())
			if td.Module() != m {
				t.Errorf("typedef %s: Module() = %v, want %s", td.Name(), td.Module(), name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: Typedefs() = %q, want %q", name, got, want)
		}
	}
}

// Every definition named t or u has its own units, which tell where a name
// leads.
func TestTypedefScope(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; } include s;
typedef top { type string; units top; }
container a {
  typedef t { type string; units a; }
  leaf before { type t; }
  container inner {
    typedef u { type t; units inner; }
    list l { config false; leaf deep { type t; } leaf deeper { type u; } leaf highest { type m:top; } }
    leaf prefixed { type m:t; }
  }
  choice c { case d { leaf chosen { type t; } } }
}
container b {
  typedef t { type string; units b; }
  leaf other { type t; }
}
leaf imported { type x:t; }
leaf from-submodule { type sub; }`)).
		unlisted("s.yang", submodule("s", "1.1", `typedef sub { type top; units sub; } container s { typedef t { type string; units s; } leaf own { type own:t; } }`)).
		importOnly("n.yang", module("n", "1", `typedef t { type string; units n; }`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/m:a/before":          "a",
		"/m:a/inner/l/deep":    "a",
		"/m:a/inner/l/deeper":  "inner",
		"/m:a/inner/l/highest": "top",
		"/m:a/inner/prefixed":  "a",
		"/m:a/chosen":          "a",
		"/m:b/other":           "b",
		"/m:s/own":             "s",
		"/m:imported":          "n",
		"/m:from-submodule":    "sub",
	} {
		if got := leafType(t, schema, path).Typedef().Units(); got != want {
			t.Errorf("%s: the typedef has units %q, want %q", path, got, want)
		}
	}
}

func TestUnknownType(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"nowhere", `leaf a { type t; }`, []string{"unknown_type type 15"}},
		{"sibling scope", `container a { typedef t { type string; } } container b { leaf c { type t; } }`,
			[]string{"unknown_type type 72"}},
		{"inner scope", `container a { container b { typedef t { type string; } } leaf c { type t; } }`,
			[]string{"unknown_type type 72"}},
		{"scope of a grouping", `grouping g { typedef t { type string; } } leaf a { type t; }`,
			[]string{"unknown_type type 57"}},
		{"inside an extension", `m:e { typedef t { type string; } } leaf a { type t; } extension e;`,
			[]string{"unknown_type type 50"}},
		{"union member", `leaf a { type union { type int8; type t; } }`, []string{"unknown_type type 39"}},
		{"unused typedef", `typedef a { type t; }`, []string{"unknown_type type 18"}},
		{"unused typedef in a grouping", `grouping g { container c { typedef a { type t; } } }`, []string{"unknown_type type 45"}},
		{"unused typedef in an rpc", `rpc r { input { typedef a { type t; } leaf b { type a; } } }`, []string{"unknown_type type 34"}},
		{"builtin type with a prefix", `leaf a { type m:string; }`, []string{"unknown_type type 15"}},
		{"undeclared prefix", `typedef a { type x:t; }`, []string{"syntax_error type 18"}},

		// Whatever depends on the missing type is not reported again.
		{"users of a broken typedef", `typedef a { type t; } typedef b { type a { range 1; } } leaf c { type b { length 1; } } leaf d { type union { type b; } }`,
			[]string{"unknown_type type 18"}},
		{"independent errors", `typedef a { type t; } typedef b { type union { type u; type a; type v; } }`,
			[]string{"unknown_type type 18", "unknown_type type 53", "unknown_type type 69"}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

func TestCircularTypedef(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"itself", `typedef a { type a; }`, []string{"syntax_error type 18"}},
		{"two", `typedef a { type b; } typedef b { type a; }`, []string{"syntax_error type 40 -> 13"}},
		{"three with users", `leaf x { type c { length 1; } } typedef d { type a; } typedef a { type b; } typedef b { type c; } typedef c { type a; }`,
			[]string{"syntax_error type 116 -> 67 -> 89"}},
		{"through a union", `typedef a { type union { type int8; type b; } } typedef b { type a { pattern x; } }`,
			[]string{"syntax_error type 66 -> 37"}},
		{"two circles", `typedef a { type union { type a; type b; } } typedef b { type a; }`,
			[]string{"syntax_error type 31", "syntax_error type 63 -> 34"}},
		{"shared without a circle", `typedef a { type union { type b; type b; type c; } } typedef b { type c; } typedef c { type int8; }`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
	t.Run("across modules that import each other", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } typedef a { type x:b; } leaf c { type a; }`)).
			importOnly("n.yang", module("n", "1.1", `import m { prefix x; } typedef b { type x:a; }`)).
			checkErrors(t, "n.yang syntax_error import 2:8", "n.yang syntax_error type 2:41")
	})
	t.Run("across submodules", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `include s; typedef a { type b; }`)).
			unlisted("s.yang", submodule("s", "1.1", `typedef b { type a; } leaf c { type b; }`)).
			checkErrors(t, "s.yang syntax_error type 2:18")
	})
}

func TestTypedefNames(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"builtin type", `typedef string { type int8; } leaf a { type string { length 1; } }`, []string{"syntax_error typedef 9"}},
		{"twice at the top level", `typedef t { type string; } typedef t { type int8; } leaf a { type t { length 1; } } leaf b { type t { range 1; } }`,
			[]string{"syntax_error typedef 36 -> 1"}},
		{"twice in a container", `container c { typedef t { type string; } typedef t { type int8; } leaf a { type t { range 1; } } }`,
			[]string{"syntax_error typedef 50 -> 15"}},
		{"three times", `typedef t { type int8; } typedef t { type int8; } typedef t { type int8; }`,
			[]string{"syntax_error typedef 34 -> 1", "syntax_error typedef 59 -> 1"}},
		{"also at the top level", `container c { typedef t { type string; } leaf a { type t { length 1; } } } typedef t { type int8; }`,
			[]string{"syntax_error typedef 23 -> 76"}},
		{"also in a higher scope", `container c { typedef t { type string; } container d { container e { typedef t { type string; } } } }`,
			[]string{"syntax_error typedef 78 -> 15"}},
		{"in separate scopes", `container c { typedef t { type string; } } grouping g { typedef t { type int8; } } rpc r { typedef t { type int8; } }`, nil},
		{"same name as a node or grouping", `typedef t { type string; } grouping t { container t; } container t { leaf t { type t; } }`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}

	for _, version := range bothVersions {
		newSet().
			implement("m.yang", module("m", version, `include s; include r; typedef t { type string; } leaf a { type u; }`)).
			unlisted("s.yang", submodule("s", version, `typedef t { type int8; } container c { typedef u { type string; } } leaf b { type t { range 1; } }`)).
			unlisted("r.yang", submodule("r", version, `typedef u { type string; }`)).
			importOnly("n.yang", module("n", version, `import m { prefix x; } typedef t { type x:t { range 1; } }`)).
			checkErrors(t, "s.yang syntax_error typedef 2:9", "s.yang syntax_error typedef 2:48")
	}
}

func TestTypedefInUnincludedSubmodule(t *testing.T) {
	for _, tt := range []struct {
		name    string
		module  string // the rest of the text after the includes of r and s
		user    string // the text of submodule r
		want    string
		related string
	}{
		{"from another submodule", ``, "leaf a { type t; }", "r.yang typedef_in_unincluded_submodule type 2:15", "s.yang"},
		{"with a prefix and a restriction", ``, `leaf a { type own:t { length 1; } }`, "r.yang typedef_in_unincluded_submodule type 2:15", "s.yang"},
		{"in a typedef", `leaf a { type u; }`, `typedef u { type t; }`, "r.yang typedef_in_unincluded_submodule type 2:18", "s.yang"},
		{"in a union", ``, `leaf a { type union { type int8; type t; } }`, "r.yang typedef_in_unincluded_submodule type 2:39", "s.yang"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			set := newSet().
				implement("m.yang", module("m", "1", `include r; include s; `+tt.module)).
				unlisted("r.yang", submodule("r", "1", tt.user)).
				unlisted("s.yang", submodule("s", "1", `typedef t { type string; units found; }`))
			schema := set.check(t, yang.SeverityWarning, tt.want)
			mustFind(t, schema, "/m:a")
			_, diags := set.compile(yang.PolicyTolerant)
			if related := diags[0].Related; len(related) != 1 || related[0].File != tt.related {
				t.Errorf("Related = %+v, want the typedef in %s", related, tt.related)
			}
		})
	}

	t.Run("the typedef is used", func(t *testing.T) {
		schema := newSet().
			implement("m.yang", module("m", "1", `include r; include s;`)).
			unlisted("r.yang", submodule("r", "1", `leaf a { type t; }`)).
			unlisted("s.yang", submodule("s", "1", `typedef t { type string; units found; }`)).
			check(t, yang.SeverityWarning, "r.yang typedef_in_unincluded_submodule type 2:15")
		if got := leafType(t, schema, "/m:a").Typedef().Units(); got != "found" {
			t.Errorf("the typedef has units %q, want those in s", got)
		}
	})
	t.Run("the module includes it only through another submodule", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", `include r; leaf a { type t; }`)).
			unlisted("r.yang", submodule("r", "1", `include s;`)).
			unlisted("s.yang", submodule("s", "1", `typedef t { type string; }`)).
			check(t, yang.SeverityWarning, "m.yang typedef_in_unincluded_submodule type 2:26")
	})
	t.Run("not in YANG 1.1", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `include r; include s; typedef u { type string; }`)).
			unlisted("r.yang", submodule("r", "1.1", `leaf a { type t; } leaf b { type u; }`)).
			unlisted("s.yang", submodule("s", "1.1", `typedef t { type string; }`)).
			mustCompile(t)
	})
	t.Run("not for another module", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", `include s;`)).
			unlisted("s.yang", submodule("s", "1", `typedef t { type string; }`)).
			implement("n.yang", module("n", "1", `import m { prefix x; } leaf a { type x:t; }`)).
			mustCompile(t)
	})
	t.Run("not if the include itself fails", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", `include r; include s { revision-date 2021-01-01; }`)).
			unlisted("r.yang", submodule("r", "1", `include s { revision-date 2020-01-01; } leaf a { type t; }`)).
			unlisted("s1.yang", submodule("s", "1", `revision 2021-01-01; typedef t { type string; }`)).
			unlisted("s2.yang", submodule("s", "1", `revision 2020-01-01; typedef t { type string; }`)).
			checkErrors(t, "r.yang syntax_error include 2:9")
	})
}

// RFC 6020 gives a submodule no access to its module; RFC 7950 does.
func TestTypedefOfModuleInSubmodule(t *testing.T) {
	set := func(version string) *fileSet {
		return newSet().
			implement("m.yang", module("m", version, `include s; typedef t { type string; }`)).
			unlisted("s.yang", submodule("s", version, `leaf a { type t; } leaf b { type own:t; }`))
	}
	set("1.1").mustCompile(t)
	set("1").checkErrors(t, "s.yang unknown_type type 2:15", "s.yang unknown_type type 2:34")
}

func TestInheritedUnitsAndDefault(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; }
typedef mine { type x:base; }
typedef own { type mine; units minutes; default 7; }
typedef bare { type int8; }
typedef either { type union { type x:base; type string; } }
leaf inherits { type mine; }
leaf restricted { type mine { range "1..10"; } }
leaf overrides { type mine; units hours; default 9; }
typedef text { type string; units seconds; default 5; } leaf empty-units { type text; units ""; default ""; }
leaf from-own { type own; }
leaf nothing { type bare; }
leaf union { type either; }
leaf needed { type mine; mandatory true; }
leaf optional { type mine; mandatory false; }
list l { key k; leaf k { type mine; } }
leaf-list many { type mine; }
leaf-list many-own { type mine; units hours; default 1; default 2; }
leaf-list zero-or-more { type mine; min-elements 0; }
leaf-list at-least-one { type mine; min-elements 1; }
leaf-list many-bare { type bare; }`)).
		importOnly("n.yang", module("n", "1", `typedef base { type int8; units seconds; default 5; }`)).
		mustCompile(t)
	for path, want := range map[string]struct{ units, defaults string }{
		"/m:inherits":     {"seconds", "5"},
		"/m:restricted":   {"seconds", "5"},
		"/m:overrides":    {"hours", "9"},
		"/m:from-own":     {"minutes", "7"},
		"/m:nothing":      {"", "none"},
		"/m:union":        {"", "none"},
		"/m:needed":       {"seconds", "none"},
		"/m:optional":     {"seconds", "5"},
		"/m:l/k":          {"seconds", "none"},
		"/m:empty-units":  {"", ""},
		"/m:many":         {"seconds", "5"},
		"/m:many-own":     {"hours", "1 2"},
		"/m:zero-or-more": {"seconds", "5"},
		"/m:at-least-one": {"seconds", "none"},
		"/m:many-bare":    {"", "none"},
	} {
		var units string
		var defaults []string
		switch n := mustFind(t, schema, path).(type) {
		case *yang.Leaf:
			units = n.Units()
			if value, ok := n.Default(); ok {
				defaults = append(defaults, value)
			}
		case *yang.LeafList:
			units, defaults = n.Units(), slices.Collect(n.Defaults())
		}
		got := strings.Join(defaults, " ")
		if defaults == nil {
			got = "none"
		}
		if units != want.units || got != want.defaults {
			t.Errorf("%s: units %q and defaults %q, want %q and %q", path, units, got, want.units, want.defaults)
		}
	}

	mine := leafType(t, schema, "/m:inherits").Typedef()
	if value, ok := mine.Default(); value != "5" || !ok || mine.Units() != "seconds" {
		t.Errorf("typedef mine has default %q, %v and units %q; want those of base", value, ok, mine.Units())
	}
}

// In YANG 1.0 the default of a type has no effect in a leaf-list.
func TestLeafListOfYang10HasNoDefault(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1", `typedef t { type int8; units seconds; default 5; } leaf-list a { type t; } leaf b { type t; }`))
	a := mustFindSchema[*yang.LeafList](t, schema, "/m:a")
	if got := slices.Collect(a.Defaults()); len(got) != 0 || a.Units() != "seconds" {
		t.Errorf("leaf-list has defaults %q and units %q, want none and seconds", got, a.Units())
	}
	if value, ok := mustFindSchema[*yang.Leaf](t, schema, "/m:b").Default(); value != "5" || !ok {
		t.Errorf("leaf has default %q, %v; want 5", value, ok)
	}
}

func TestDeepTypedefsAndUnions(t *testing.T) {
	const depth = 10000

	t.Run("long typedef chain", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("leaf a { type t0; }\n")
		for i := range depth {
			fmt.Fprintf(&b, "typedef t%d { type t%d; }\n", i, i+1)
		}
		fmt.Fprintf(&b, "typedef t%d { type uint32 { range \"1..100\"; } units ms; default 42; }\n", depth)

		schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", b.String()))
		leaf := mustFindSchema[*yang.Leaf](t, schema, "/m:a")
		if leaf.Type().BuiltinKind() != yang.BuiltinUint32 {
			t.Fatalf("BuiltinKind() = %v, want BuiltinUint32", leaf.Type().BuiltinKind())
		}
		if got := intervals(leaf.Type().Effective().Ranges()); got != "1..100" {
			t.Errorf("Effective().Ranges() = %q, want 1..100", got)
		}
		if value, ok := leaf.Default(); value != "42" || !ok || leaf.Units() != "ms" {
			t.Errorf("Default() = %q, %v and Units() = %q; want 42, true and ms", value, ok, leaf.Units())
		}
		count := 0
		for level := leaf.Type(); level != nil; level = level.DerivedFrom() {
			count++
		}
		if want := depth + 2; count != want {
			t.Errorf("derivation depth = %d, want %d", count, want)
		}
	})

	t.Run("long union typedef chain", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("leaf a { type u0; }\n")
		for i := range depth {
			fmt.Fprintf(&b, "typedef u%d { type union { type u%d; } }\n", i, i+1)
		}
		fmt.Fprintf(&b, "typedef u%d { type int8; }\n", depth)

		schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", b.String()))
		typ := leafType(t, schema, "/m:a")
		if typ.BuiltinKind() != yang.BuiltinUnion {
			t.Fatalf("BuiltinKind() = %v, want BuiltinUnion", typ.BuiltinKind())
		}
		cur := typ
		for range depth {
			members := slices.Collect(cur.Effective().UnionMembers())
			if len(members) != 1 {
				t.Fatalf("expected 1 union member, got %d", len(members))
			}
			cur = members[0]
		}
		if cur.BuiltinKind() != yang.BuiltinInt8 {
			t.Errorf("innermost member kind = %v, want BuiltinInt8", cur.BuiltinKind())
		}
	})

	t.Run("long circular typedef chain", func(t *testing.T) {
		var b strings.Builder
		for i := range depth {
			fmt.Fprintf(&b, "typedef c%d { type c%d; }\n", i, (i+1)%depth)
		}
		schema, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", b.String()))
		if schema != nil {
			t.Fatal("expected compilation error for circular typedef chain")
		}
		if len(diags) != 1 || diags[0].Code != yang.CodeSyntaxError {
			t.Errorf("diagnostics = %+v, want one syntax_error", diags)
		}
	})

	t.Run("deeply nested inline union", func(t *testing.T) {
		nested := func(levels int) string {
			var b strings.Builder
			b.WriteString("leaf a { ")
			for range levels {
				b.WriteString("type union { ")
			}
			b.WriteString("type int8;")
			for range levels {
				b.WriteString(" }")
			}
			b.WriteString(" }")
			return moduleText("1.1", b.String())
		}

		// Within the 1000-level statement nesting limit (module + leaf + 990 unions + inner type = 993).
		schema := mustCompile(t, yang.PolicyStrict, nested(990))
		if got := leafType(t, schema, "/m:a").BuiltinKind(); got != yang.BuiltinUnion {
			t.Errorf("BuiltinKind() = %v, want BuiltinUnion", got)
		}

		// Beyond the 1000-level statement nesting limit.
		schema, diags := compileText(t, yang.PolicyStrict, nested(1005))
		if schema != nil || len(diags) != 1 || diags[0].Code != yang.CodeSyntaxError {
			t.Errorf("beyond nesting limit: schema = %v, diags = %+v; want nil schema and one syntax_error", schema, diags)
		}
	})
}
