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
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// identityNames lists identities as module:name.
func identityNames(ids iter.Seq[*yang.Identity]) string {
	var all []string
	for id := range ids {
		all = append(all, id.Module().Name()+":"+id.Name())
	}
	return strings.Join(all, " ")
}

func mustIdentity(t *testing.T, m *yang.Module, name string) *yang.Identity {
	t.Helper()
	for id := range m.Identities() {
		if id.Name() == name {
			return id
		}
	}
	t.Fatalf("module %s has no identity %q", m.Name(), name)
	return nil
}

func TestIdentityProperties(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1", `
identity full {
  base plain;
  status deprecated;
  description "about full";
  reference "RFC 1";
}
identity plain;`))
	m := schema.Module("m")
	full, plain := mustIdentity(t, m, "full"), mustIdentity(t, m, "plain")
	if full.Module() != m || full.Status() != yang.StatusDeprecated || full.Description() != "about full" || full.Reference() != "RFC 1" {
		t.Errorf("full = %v, %v, %q, %q", full.Module(), full.Status(), full.Description(), full.Reference())
	}
	if loc := full.Location(); loc.File != "test.yang" || loc.Module != "m" || loc.Line != 3 || loc.Column != 1 {
		t.Errorf("Location() = %+v, want test.yang:3:1 in m", loc)
	}
	if plain.Status() != yang.StatusCurrent || plain.Description() != "" || plain.Reference() != "" || identityNames(plain.Bases()) != "" {
		t.Errorf("plain = %v, %q, %q, bases %q", plain.Status(), plain.Description(), plain.Reference(), identityNames(plain.Bases()))
	}
}

func TestModuleIdentities(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `include s; identity b; identity a;`)).
		unlisted("s.yang", submodule("s", "1.1", `identity c;`)).
		importOnly("n.yang", module("n", "1", `identity d;`)).
		mustCompile(t)
	for name, want := range map[string]string{"m": "m:b m:a m:c", "n": "n:d"} {
		if got := identityNames(schema.Module(name).Identities()); got != want {
			t.Errorf("%s: Identities() = %q, want %q", name, got, want)
		}
	}
}

func TestIdentityBases(t *testing.T) {
	t.Run("YANG 1.0", func(t *testing.T) {
		schema := newSet().
			implement("m.yang", module("m", "1", `import n { prefix x; } include s;
identity a { base x:root; } identity b { base c; } identity d { base m:a; }`)).
			unlisted("s.yang", submodule("s", "1", `import o { prefix x; } identity c { base x:root; } identity e { base own:c; }`)).
			implement("n.yang", module("n", "1", `identity root;`)).
			implement("o.yang", module("o", "1", `identity root;`)).
			mustCompile(t)
		// The prefix x stands for another module in the submodule.
		for name, want := range map[string]string{"a": "n:root", "b": "m:c", "c": "o:root", "d": "m:a", "e": "m:c"} {
			if got := identityNames(mustIdentity(t, schema.Module("m"), name).Bases()); got != want {
				t.Errorf("%s: Bases() = %q, want %q", name, got, want)
			}
		}
	})
	t.Run("YANG 1.1", func(t *testing.T) {
		schema := newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } include s; include r;
identity a { base x:root; base c; base b; } identity b;`)).
			unlisted("s.yang", submodule("s", "1.1", `import n { prefix y; } identity c { base own:b; base d; base y:root; }`)).
			unlisted("r.yang", submodule("r", "1.1", `identity d;`)).
			implement("n.yang", module("n", "1", `identity root;`)).
			mustCompile(t)
		for name, want := range map[string]string{"a": "n:root m:c m:b", "c": "m:b m:d n:root"} {
			if got := identityNames(mustIdentity(t, schema.Module("m"), name).Bases()); got != want {
				t.Errorf("%s: Bases() = %q, want %q", name, got, want)
			}
		}
	})
	t.Run("several bases need YANG 1.1", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", `identity a; identity b; identity c { base a; base b; }`)).
			checkErrors(t, "m.yang syntax_error base 2:46")
	})
}

func TestImportOnlyIdentities(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; }
identity a { base x:middle; } leaf l { type identityref { base x:root; } }`)).
		importOnly("n.yang", module("n", "1.1", `import o { prefix x; } identity root; identity middle { base root; base x:far; }`)).
		importOnly("o.yang", module("o", "1", `identity far;`)).
		mustCompile(t)
	a := mustIdentity(t, schema.Module("m"), "a")
	root, far := mustIdentity(t, schema.Module("n"), "root"), mustIdentity(t, schema.Module("o"), "far")
	if got := identityNames(a.Bases()); got != "n:middle" {
		t.Errorf("Bases() = %q, want n:middle", got)
	}
	if !a.IsDerivedFrom(root) || !a.IsDerivedFrom(far) {
		t.Error("a is not derived from the identities of import-only modules")
	}
	for base := range leafType(t, schema, "/m:l").IdentityBases() {
		if base != root {
			t.Errorf("IdentityBases() has %s:%s, want the identity of n", base.Module().Name(), base.Name())
		}
	}
}

func TestIsDerivedFrom(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; }
identity left { base n:root; } identity right { base n:root; base other; }
identity both { base left; base right; } identity below { base both; } identity other;`)).
		importOnly("n.yang", module("n", "1", `identity root;`)).
		mustCompile(t)
	ids := map[string]*yang.Identity{}
	for _, name := range []string{"m", "n"} {
		for id := range schema.Module(name).Identities() {
			ids[id.Name()] = id
		}
	}
	for name, ancestors := range map[string]string{
		"root":  "",
		"other": "",
		"left":  "root",
		"right": "root other",
		"both":  "left right root other",
		"below": "both left right root other",
	} {
		for base := range ids {
			want := false
			for _, ancestor := range strings.Fields(ancestors) {
				want = want || ancestor == base
			}
			if got := ids[name].IsDerivedFrom(ids[base]); got != want {
				t.Errorf("%s.IsDerivedFrom(%s) = %v, want %v", name, base, got, want)
			}
			want = want || name == base
			if got := ids[name].IsDerivedFromOrSelf(ids[base]); got != want {
				t.Errorf("%s.IsDerivedFromOrSelf(%s) = %v, want %v", name, base, got, want)
			}
		}
	}
}

// The number of ways from the last identity to the first doubles at each level.
func TestIsDerivedFromManyWays(t *testing.T) {
	var body strings.Builder
	body.WriteString("identity other; identity a0; identity b0;")
	const last = 100
	for i := 1; i <= last; i++ {
		fmt.Fprintf(&body, "identity a%d { base a%d; base b%d; } identity b%d { base a%d; base b%d; }\n", i, i-1, i-1, i, i-1, i-1)
	}
	m := mustCompile(t, yang.PolicyStrict, moduleText("1.1", body.String())).Module("m")
	top := mustIdentity(t, m, fmt.Sprintf("a%d", last))
	if !top.IsDerivedFrom(mustIdentity(t, m, "a0")) || top.IsDerivedFrom(mustIdentity(t, m, "other")) {
		t.Error("IsDerivedFrom() is wrong for identities with many common bases")
	}
}

func TestLongIdentityChain(t *testing.T) {
	var body strings.Builder
	const last = 10_000
	for i := last; i > 0; i-- {
		fmt.Fprintf(&body, "identity i%d { base i%d; }\n", i, i-1)
	}
	m := mustCompile(t, yang.PolicyStrict, moduleText("1", body.String()+"identity i0;")).Module("m")
	if !mustIdentity(t, m, fmt.Sprintf("i%d", last)).IsDerivedFrom(mustIdentity(t, m, "i0")) {
		t.Error("the last identity is not derived from the first")
	}
}

func TestIdentityrefBases(t *testing.T) {
	const definitions = `identity a; identity b; typedef t { type identityref { base b; base m:a; } } typedef u { type t; }`
	for _, tt := range []struct{ typ, written, effective string }{
		{`identityref { base a; }`, "m:a", "m:a"},
		{`identityref { base b; base a; }`, "m:b m:a", "m:b m:a"},
		{`t;`, "", "m:b m:a"},
		{`u;`, "", "m:b m:a"},
		{`string;`, "", ""},
	} {
		typ := typeOf(t, "1.1", tt.typ, definitions)
		if got := identityNames(typ.IdentityBases()); got != tt.written {
			t.Errorf("%s: IdentityBases() = %q, want %q", tt.typ, got, tt.written)
		}
		if got := identityNames(typ.Effective().IdentityBases()); got != tt.effective {
			t.Errorf("%s: Effective().IdentityBases() = %q, want %q", tt.typ, got, tt.effective)
		}
	}

	var members []string
	for member := range typeOf(t, "1.1", `union { type identityref { base a; } type t; }`, definitions).UnionMembers() {
		members = append(members, identityNames(member.Effective().IdentityBases()))
	}
	if got := strings.Join(members, ", "); got != "m:a, m:b m:a" {
		t.Errorf("bases of the union members = %q", got)
	}
}

// The values are found at every level of a type. A base is no value of its own.
func TestIdentityrefValues(t *testing.T) {
	const definitions = `identity a; identity b; identity c; identity in-a { base a; } identity in-b { base b; }
identity both { base b; base a; } identity below { base both; } identity of-each { base in-b; base in-a; }
typedef t { type identityref { base b; base a; } } typedef u { type t; }
leaf target { type u; }`
	for _, tt := range []struct{ typ, want string }{
		{`identityref { base a; }`, "m:below m:both m:in-a m:of-each"},
		{`identityref { base both; }`, "m:below"},
		{`identityref { base a; base b; }`, "m:below m:both m:of-each"},
		{`identityref { base a; base both; }`, "m:below"},
		{`identityref { base a; base c; }`, ""},
		{`identityref { base c; }`, ""},
		{`t;`, "m:below m:both m:of-each"},
		{`u;`, "m:below m:both m:of-each"},
		{`leafref { path "/m:target"; }`, "m:below m:both m:of-each"},
		{`string;`, ""},
		{`union { type t; type string; }`, ""},
	} {
		typ := typeOf(t, "1.1", tt.typ, definitions)
		if got := identityNames(typ.Identities()); got != tt.want {
			t.Errorf("%s: Identities() = %q, want %q", tt.typ, got, tt.want)
		}
		if got := identityNames(typ.Effective().Identities()); got != tt.want {
			t.Errorf("%s: Effective().Identities() = %q, want %q", tt.typ, got, tt.want)
		}
	}
}

// The order is that of the names of the modules and then of the identities, however
// the files are listed. Modules that no other one imports count too.
func TestIdentityrefValuesOfAllModules(t *testing.T) {
	add := []func(*fileSet){
		func(s *fileSet) {
			s.implement("1.yang", module("m", "1.1", `import base { prefix b; } include s;
identity z { base b:root; } identity a { base z; } leaf l { type identityref { base b:root; } }`))
		},
		func(s *fileSet) {
			s.importOnly("2.yang", module("base", "1.1", `identity root; identity own { base root; }`))
		},
		func(s *fileSet) {
			s.importOnly("3.yang", module("alone", "1.1", `import m { prefix m; } identity x { base m:part; }`))
		},
	}
	const want = "alone:x base:own m:a m:part m:z"
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}} {
		set := newSet().unlisted("s.yang", submodule("s", "1.1", `import base { prefix r; } identity part { base r:root; }`))
		for _, i := range order {
			add[i](set)
		}
		if got := identityNames(leafType(t, set.mustCompile(t), "/m:l").Identities()); got != want {
			t.Errorf("files in the order %v: Identities() = %q, want %q", order, got, want)
		}
	}
}

func TestIdentityrefValuesPerRevision(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix old; revision-date 2020-01-01; } import n { prefix new; } import o { prefix o; }
leaf old { type identityref { base old:root; } } leaf new { type identityref { base new:root; } }
leaf all { type identityref { base o:root; } }`)).
		importOnly("n2.yang", module("n", "1.1", `import o { prefix o; } revision 2021-01-01; identity root { base o:root; } identity added { base root; }`)).
		importOnly("n1.yang", module("n", "1.1", `import o { prefix o; } revision 2020-01-01; identity root { base o:root; } identity removed { base root; }`)).
		importOnly("o.yang", module("o", "1.1", `identity root;`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/m:old": "n@2020-01-01:removed",
		"/m:new": "n@2021-01-01:added",
		"/m:all": "n@2020-01-01:removed n@2020-01-01:root n@2021-01-01:added n@2021-01-01:root",
	} {
		var all []string
		for id := range leafType(t, schema, path).Identities() {
			all = append(all, id.Module().Name()+"@"+id.Module().Revision()+":"+id.Name())
		}
		if got := strings.Join(all, " "); got != want {
			t.Errorf("%s: Identities() = %q, want %q", path, got, want)
		}
	}
}

// The same names and prefixes mean other identities where the types are used.
func TestIdentityrefBasesResolveWhereWritten(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix y; } import p { prefix x; } include s;
identity id; leaf a { type y:prefixed; } leaf b { type y:unprefixed; } leaf c { type part; } leaf d { type identityref { base x:id; } }`)).
		unlisted("s.yang", submodule("s", "1.1", `import o { prefix x; } typedef part { type identityref { base x:id; } }`)).
		importOnly("n.yang", module("n", "1.1", `import o { prefix x; } identity id;
typedef prefixed { type identityref { base x:id; } } typedef unprefixed { type identityref { base id; } }`)).
		importOnly("o.yang", module("o", "1.1", `identity id;`)).
		importOnly("p.yang", module("p", "1.1", `identity id;`)).
		mustCompile(t)
	for path, want := range map[string]string{"/m:a": "o:id", "/m:b": "n:id", "/m:c": "o:id", "/m:d": "p:id"} {
		if got := identityNames(leafType(t, schema, path).Effective().IdentityBases()); got != want {
			t.Errorf("%s: bases = %q, want %q", path, got, want)
		}
	}
}

func TestIdentitiesPerRevision(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix old; revision-date 2020-01-01; } import n { prefix new; }
identity a { base old:root; } identity b { base new:root; }`)).
		importOnly("n1.yang", module("n", "1.1", `revision 2020-01-01; identity root;`)).
		importOnly("n2.yang", module("n", "1.1", `revision 2021-01-01; identity root;`)).
		mustCompile(t)
	m, root := schema.Module("m"), mustIdentity(t, schema.Module("n"), "root")
	if mustIdentity(t, m, "a").IsDerivedFrom(root) || !mustIdentity(t, m, "b").IsDerivedFrom(root) {
		t.Error("only b is derived from the root of the newest revision")
	}
}

func TestUnknownIdentity(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"base of an identity", `identity a { base b; }`, []string{"unknown_identity base 19"}},
		{"base of an identityref", `leaf a { type identityref { base b; } }`, []string{"unknown_identity base 34"}},
		{"with the prefix of the module", `leaf a { type identityref { base m:b; } }`, []string{"unknown_identity base 34"}},
		{"each base", `identity a; leaf l { type identityref { base b; base a; base c; } }`,
			[]string{"unknown_identity base 46", "unknown_identity base 62"}},
		{"in a union", `leaf a { type union { type int8; type identityref { base b; } } }`, []string{"unknown_identity base 58"}},
		{"name of a typedef", `typedef b { type string; } identity a { base b; }`, []string{"unknown_identity base 46"}},
		{"inside an extension", `m:e { identity b; } identity a { base b; } extension e;`, []string{"unknown_identity base 39"}},
		{"undeclared prefix", `identity a { base x:b; }`, []string{"syntax_error base 19"}},

		// Whatever depends on the missing identity is not reported again.
		{"users of a broken typedef", `typedef t { type identityref { base b; } } leaf a { type t; }`, []string{"unknown_identity base 37"}},
		{"users of a broken identity", `identity a { base b; } identity c { base a; } leaf d { type identityref { base a; } }`,
			[]string{"unknown_identity base 19"}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}

	t.Run("in another module", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } identity b; identity a { base x:b; }`)).
			importOnly("n.yang", module("n", "1.1", `identity c;`)).
			checkErrors(t, "m.yang unknown_identity base 2:54")
	})
	t.Run("not if the module is missing", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } identity a { base x:b; }`)).
			checkErrors(t, "m.yang missing_import import 2:8")
	})
	t.Run("not if a submodule is missing", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `include s; identity a { base b; }`)).
			checkErrors(t, "m.yang missing_import include 2:9")
	})
}

// In YANG 1.0 a file sees only the submodules that it includes. No rule of the
// Tolerant policy relaxes this for identities.
func TestIdentityOfOtherFile(t *testing.T) {
	set := func(version, include string) *fileSet {
		return newSet().
			implement("m.yang", module("m", version, `include r; include s; identity top;`)).
			unlisted("r.yang", submodule("r", version, include+`
identity a { base b; } leaf l { type identityref { base own:top; } }`)).
			unlisted("s.yang", submodule("s", version, `identity b;`))
	}
	set("1.1", "").mustCompile(t)
	set("1", "").checkErrors(t, "r.yang unknown_identity base 3:19", "r.yang unknown_identity base 3:57")
	set("1", "include s;").checkErrors(t, "r.yang unknown_identity base 3:57")
}

func TestIdentityCycle(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"itself", `identity a { base a; }`, []string{"identity_cycle base 19"}},
		{"two", `identity a { base b; } identity b { base a; }`, []string{"identity_cycle base 42 -> 14"}},
		{"three with users", `identity x { base c; } identity a { base b; } identity b { base c; } identity c { base a; } leaf l { type identityref { base x; } }`,
			[]string{"identity_cycle base 65 -> 83 -> 37"}},
		{"through a second base", `identity r; identity a { base r; base b; } identity b { base r; base a; }`,
			[]string{"identity_cycle base 70 -> 34"}},
		{"two circles", `identity a { base a; base b; } identity b { base a; }`,
			[]string{"identity_cycle base 19", "identity_cycle base 50 -> 22"}},
		{"shared without a circle", `identity a { base b; base c; } identity b { base c; } identity c;`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
	t.Run("across submodules", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `include s; identity a { base b; }`)).
			unlisted("s.yang", submodule("s", "1.1", `identity b { base a; }`)).
			checkErrors(t, "s.yang identity_cycle base 2:19")
	})
	t.Run("across modules that import each other", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } identity a { base x:b; }`)).
			importOnly("n.yang", module("n", "1.1", `import m { prefix x; } identity b { base x:a; }`)).
			checkErrors(t, "n.yang syntax_error import 2:8", "n.yang identity_cycle base 2:42")
	})
}

func TestDuplicateIdentity(t *testing.T) {
	checkFindings(t, `identity a; identity a; identity b { base a; } typedef a { type string; }`, "syntax_error identity 22 -> 1")
	newSet().
		implement("m.yang", module("m", "1.1", `include s; identity a;`)).
		unlisted("s.yang", submodule("s", "1.1", `identity a;`)).
		checkErrors(t, "s.yang syntax_error identity 2:10")
}
