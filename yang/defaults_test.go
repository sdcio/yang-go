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

// TestDefaultValues checks one default for each type in a leaf, in a typedef and
// through a leafref. A code of zero means that it is valid.
func TestDefaultValues(t *testing.T) {
	const valid = yang.DiagnosticCode(0)
	const definitions = `identity base; identity other; identity a { base base; } identity b { base a; } identity both { base a; } `
	for _, tt := range []struct {
		versions   []string
		typ, value string
		want       yang.DiagnosticCode
	}{
		{bothVersions, `int8;`, `-128`, valid},
		{bothVersions, `int8;`, `-129`, invalidDefault},
		{bothVersions, `int8;`, `128`, invalidDefault},
		{bothVersions, `int8;`, `+5`, valid},
		{bothVersions, `int8;`, `+-5`, invalidDefault},
		{bothVersions, `int8;`, `--5`, invalidDefault},
		{bothVersions, `int8;`, ``, invalidDefault},
		{bothVersions, `int8;`, `-`, invalidDefault},
		{bothVersions, `int8;`, `- 1`, invalidDefault},
		{bothVersions, `int8;`, ` 1`, invalidDefault},
		{bothVersions, `int8;`, `1.0`, invalidDefault},
		{bothVersions, `int8;`, `1_0`, invalidDefault},
		{bothVersions, `int8;`, `0x7f`, valid},
		{bothVersions, `int8;`, `-0xF`, valid},
		{bothVersions, `int8;`, `0X7f`, invalidDefault},
		{bothVersions, `int8;`, `0x`, invalidDefault},
		{bothVersions, `int8;`, `0xg`, invalidDefault},
		{bothVersions, `int8;`, `0x80`, invalidDefault},
		{bothVersions, `int8;`, `0177`, valid},
		{bothVersions, `int8;`, `0200`, invalidDefault},
		{bothVersions, `int8;`, `08`, invalidDefault},
		{bothVersions, `int8;`, `0`, valid},
		{bothVersions, `int8;`, `00`, valid},
		{bothVersions, `uint8;`, `-0`, valid},
		{bothVersions, `uint8;`, `-1`, invalidDefault},
		{bothVersions, `int64;`, `-9223372036854775808`, valid},
		{bothVersions, `uint64;`, `18446744073709551615`, valid},
		{bothVersions, `uint64;`, `18446744073709551616`, invalidDefault},
		{bothVersions, `int8 { range "1..5 | 10"; }`, `5`, valid},
		{bothVersions, `int8 { range "1..5 | 10"; }`, `012`, valid},
		{bothVersions, `int8 { range "1..5 | 10"; }`, `6`, violatesDefault},
		{bothVersions, `int8 { range "1..5 | 10"; }`, `200`, invalidDefault},

		{bothVersions, `decimal64 { fraction-digits 2; }`, `3.14`, valid},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `-3`, valid},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `+3.1`, valid},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `3.140`, valid},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `3.141`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `3.`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `.5`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `+-5`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `0x5`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `1e2`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `92233720368547758.07`, valid},
		{bothVersions, `decimal64 { fraction-digits 2; }`, `92233720368547758.08`, invalidDefault},
		{bothVersions, `decimal64 { fraction-digits 2; range "1..2"; }`, `2.01`, violatesDefault},

		{bothVersions, `string;`, ``, valid},
		{bothVersions, `string { length "2"; }`, `äö`, valid},
		{bothVersions, `string { length "2"; }`, `äöü`, violatesDefault},
		{bothVersions, `string { pattern "a*"; pattern ".b*"; }`, `a`, valid},
		{bothVersions, `string { pattern "a*"; pattern ".b*"; }`, `ab`, violatesDefault},
		{only11, `string { pattern "a*" { modifier invert-match; } }`, `aa`, violatesDefault},
		{only11, `string { pattern "a*" { modifier invert-match; } }`, `b`, valid},

		{bothVersions, `boolean;`, `true`, valid},
		{bothVersions, `boolean;`, `True`, invalidDefault},
		{bothVersions, `boolean;`, `1`, invalidDefault},
		{bothVersions, `empty;`, ``, invalidDefault},
		{bothVersions, `binary;`, `AAE=`, valid},
		{bothVersions, `binary;`, ``, valid},
		{bothVersions, `binary;`, `AAE`, invalidDefault},
		{bothVersions, `binary;`, `A-_=`, invalidDefault},
		{bothVersions, `binary { length "2"; }`, `AAE=`, valid},
		{bothVersions, `binary { length "2"; }`, `AAEC`, violatesDefault},

		{bothVersions, `enumeration { enum a; enum "b c"; }`, `b c`, valid},
		{bothVersions, `enumeration { enum a; enum "b c"; }`, `A`, invalidDefault},
		{bothVersions, `enumeration { enum a; enum "b c"; }`, `0`, invalidDefault},
		{bothVersions, `bits { bit a; bit b; }`, `b a`, valid},
		{bothVersions, `bits { bit a; bit b; }`, ``, valid},
		{bothVersions, `bits { bit a; bit b; }`, `a c`, invalidDefault},
		{bothVersions, `bits { bit a; bit b; }`, `a b a`, invalidDefault},

		{bothVersions, `identityref { base base; }`, `a`, valid},
		{bothVersions, `identityref { base base; }`, `m:b`, valid},
		{bothVersions, `identityref { base base; }`, `base`, invalidDefault},
		{bothVersions, `identityref { base base; }`, `other`, invalidDefault},
		{bothVersions, `identityref { base base; }`, `absent`, invalidDefault},
		{bothVersions, `identityref { base base; }`, `x:a`, invalidDefault},
		{bothVersions, `identityref { base base; }`, ``, invalidDefault},

		{bothVersions, `instance-identifier;`, `/m:a/m:b`, valid},
		{bothVersions, `instance-identifier;`, `/m:a[m:k='x:/]'][ m:l = "2" ]/m:b`, valid},
		{bothVersions, `instance-identifier;`, `/m:a[.='x']`, valid},
		{bothVersions, `instance-identifier;`, `/m:a[3]/m:b`, valid},
		{only10, `instance-identifier;`, `/m:a[1][m:k='2']`, valid},
		{only11, `instance-identifier;`, `/m:a[1][m:k='2']`, invalidDefault},
		{only11, `instance-identifier;`, `/m:a[0]`, invalidDefault},
		{bothVersions, `instance-identifier;`, `/a`, invalidDefault},
		{bothVersions, `instance-identifier;`, `m:a`, invalidDefault},
		{bothVersions, `instance-identifier;`, ``, invalidDefault},
		{bothVersions, `instance-identifier;`, `/x:a`, invalidDefault},
		{bothVersions, `instance-identifier;`, `/m:a[m:k=x]`, invalidDefault},

		{bothVersions, `union { type int8; type enumeration { enum a; } }`, `a`, valid},
		{bothVersions, `union { type int8; type enumeration { enum a; } }`, `-5`, valid},
		{bothVersions, `union { type int8; type enumeration { enum a; } }`, `b`, invalidDefault},
		{bothVersions, `union { type int8; type union { type boolean; type int16; } }`, `300`, valid},
		{bothVersions, `union { type boolean; type int8 { range "1..5"; } }`, `6`, violatesDefault},
		{bothVersions, `union { type identityref { base base; } type string; }`, `http://x`, valid},
		{only11, `union { type empty; type int8; }`, ``, invalidDefault},
	} {
		for _, version := range tt.versions {
			t.Run(tt.typ+tt.value+"/"+version, func(t *testing.T) {
				value := `default "` + strings.ReplaceAll(tt.value, `"`, `\"`) + `"; } `
				mark := strings.Replace(value, `"`, `§"`, 1)
				var one, two codes
				if tt.want != valid {
					one, two = codes{tt.want}, codes{tt.want, tt.want}
				} else {
					mark = value
				}
				checkMarked(t, []string{module("m", version, definitions+`leaf l { type `+tt.typ+` `+mark)}, one...)
				checkMarked(t, []string{module("m", version, definitions+`typedef t { type `+tt.typ+` `+mark+`leaf l { type t; }`)}, one...)
				checkMarked(t, []string{module("m", version, definitions+`leaf l { type `+tt.typ+` } leaf r { type leafref { path "../l"; } `+mark+`leaf s { type leafref { path "/m:r"; } `+mark)}, two...)
				if version == "1.1" {
					checkMarked(t, []string{module("m", version, definitions+`leaf-list l { type `+tt.typ+` `+mark)}, one...)
				}
			})
		}
	}
}

func TestInactivePatternOfDefault(t *testing.T) {
	schema, diags := compileText(t, yang.PolicyTolerant, moduleText("1.1", `leaf a { type string { pattern "["; pattern "a"; } default a; }`))
	if schema == nil || len(diags) != 1 || diags[0].Code != yang.CodePatternLenient {
		t.Errorf("schema = %v, diagnostics = %+v, want one for the pattern", schema != nil, diags)
	}
}

func TestDefaultsOfTypedefs(t *testing.T) {
	const base = `typedef base { type int8; default 5; } `
	runMarked(t, []markedTest{
		{"unused", bothVersions, `typedef t { type int8; default §x; }`, codes{invalidDefault}},
		{"reported once", bothVersions, `typedef t { type int8; default §x; } typedef u { type t; } typedef v { type u { range "1..2"; } } leaf a { type t; } leaf b { type v; } leaf c { type t { range "1..2"; } }`, codes{invalidDefault}},
		{"nested scope", bothVersions, `container c { typedef t { type int8; default §x; } } grouping g { typedef u { type int8; default §x; } }`, codes{invalidDefault, invalidDefault}},
		{"narrowed typedef", bothVersions, base + `typedef t { §type base { range "1..2"; } } typedef u { type t { range "1"; } } leaf a { type t; } leaf b { type u; }`, codes{violatesDefault}},
		{"narrowed with its own default", bothVersions, base + `typedef t { type base { range "1..2"; } default 2; } leaf a { type t; }`, nil},
		{"narrowed below its own default", bothVersions, base + `typedef t { type base { range "1..2"; } default §3; }`, codes{violatesDefault}},
		{"narrowed leaf", bothVersions, base + `leaf a { §type base { range "1..2"; } }`, codes{violatesDefault}},
		{"narrowed leaf with default", bothVersions, base + `leaf a { type base { range "1..2"; } default 1; }`, nil},
		{"narrowed leaf-list", only11, base + `leaf-list a { §type base { range "1..2"; } }`, codes{violatesDefault}},
		{"narrowed leaf-list in YANG 1.0", only10, base + `leaf-list a { type base { range "1..2"; } }`, nil},
		{"narrowed in a union", bothVersions, base + `leaf a { type union { type base { range "1..2"; } } }`, nil},
		{"narrowed string", bothVersions, `typedef s { type string; default abc; } leaf a { §type s { length "1"; } } leaf b { §type s { pattern "b*"; } }`, codes{violatesDefault, violatesDefault}},
		{"narrowed enumeration", only11, `typedef e { type enumeration { enum a; enum b; } default a; } leaf a { §type e { enum b; } } leaf b { type e { enum a; } }`, codes{invalidDefault}},
		{"narrowed bits", only11, `typedef e { type bits { bit a; bit b; } default "a b"; } leaf a { §type e { bit b; } }`, codes{invalidDefault}},
		{"narrowed in a grouping", bothVersions, base + `grouping g { leaf a { §type base { range "1..2"; } } } container c { uses g; } container d { uses g; }`, codes{violatesDefault}},
		{"refined away", bothVersions, base + `grouping g { leaf a { type base { range "1..2"; } } } uses g { refine a { default 1; } }`, nil},
		{"broken default", bothVersions, base + `typedef t { type base { range "1..2"; } §default; } leaf a { type t; }`, codes{syntaxError}},
		{"broken type", bothVersions, `typedef t { type §none; default x; } leaf a { type t; default y; }`, codes{yang.CodeUnknownType}},

		{"leafref without a leaf", bothVersions, `leaf b { type int8; } typedef t { type leafref { path "/m:b"; } default x; }`, nil},
		{"leafref", bothVersions, `leaf b { type int8; } typedef t { type leafref { path "/m:b"; } default §x; } leaf a { type t; } leaf c { type t; } leaf d { type t; default 1; } leaf e { type t; mandatory true; }`, codes{invalidDefault}},
		{"leafref in a union", only11, `leaf b { type int8; } typedef t { type union { type leafref { path "../b"; } type boolean; } default §x; } leaf a { type t; }`, codes{invalidDefault}},
		{"relative leafref", bothVersions, `typedef t { type leafref { path "../b"; } default §x; } container c { leaf b { type string; } leaf a { type t; } } container d { leaf b { type int8; } leaf a { type t; } }`, codes{invalidDefault}},
	})
	for _, mode := range policyModes {
		_, diags := compileText(t, mode, moduleText("1.1", `typedef base { type int8; default 5; }
leaf a { type base {
range 1; } }`))
		if len(diags) != 1 || finding(diags[0]) != "default_violates_restriction type 3:10" || lines(diags[0].Related) != "test.yang:2" {
			t.Errorf("diagnostics = %+v, want the type, related to the default", diags)
		}
	}
}

func TestConditionalDefaults(t *testing.T) {
	const enum = `feature f; typedef e { type enumeration { enum a { if-feature f; } enum b; } } typedef b { type bits { bit a { if-feature f; } bit b; } } `
	runMarked(t, []markedTest{
		{"enum", only11, enum + `leaf a { type e; default §a; } leaf b { type e; default b; }`, codes{invalidDefault}},
		{"bit", only11, enum + `leaf a { type b; default §"b a"; } leaf-list b { type b; default b; default §a; }`, codes{invalidDefault, invalidDefault}},
		{"typedef", only11, enum + `typedef t { type e; default §a; } leaf a { type t; }`, codes{invalidDefault}},
		{"below a restriction", only11, enum + `leaf a { type e { enum a; } default §a; }`, codes{invalidDefault}},
		{"in the restriction", only11, `feature f; typedef e { type enumeration { enum a; } default a; } leaf a { §type e { enum a { if-feature f; } } }`, codes{invalidDefault}},
		{"union", only11, enum + `leaf a { type union { type e; type string; } default a; }`, nil},
	})
	// The version of the file with the default counts.
	checkMarked(t, []string{module("t", "1.1", enum), module("m", "1", `import t { prefix t; } leaf a { type t:e; default a; }`)})
}

func TestDefaultsAfterChanges(t *testing.T) {
	runMarked(t, []markedTest{
		{"grouping", bothVersions, `grouping g { leaf a { type int8; default §x; } } container c { uses g; } container d { uses g; }`, codes{invalidDefault}},
		{"unused grouping", bothVersions, `grouping g { leaf a { type int8; default §x; } }`, codes{invalidDefault}},
		{"refine", bothVersions, `grouping g { leaf a { type int8; default 1; } } container c { uses g { refine a { default §x; } } } container d { uses g; }`, codes{invalidDefault}},
		{"refine repairs", bothVersions, `grouping g { leaf a { type int8; default x; } } uses g { refine a { default 1; } }`, nil},
		{"refine of a leaf-list", only11, `grouping g { leaf-list a { type int8; default x; } } uses g { refine a { default 1; default §y; default §z; } }`, codes{invalidDefault, invalidDefault}},
		{"augment", bothVersions, `container c; augment /m:c { leaf a { type int8; default §x; } }`, codes{invalidDefault}},
		{"augment in a uses", bothVersions, `grouping g { container c; } uses g { augment c { leaf a { type int8; default §x; } } }`, codes{invalidDefault}},
		{"operations", bothVersions, `rpc r { input { leaf a { type int8; default §x; } } } notification n { leaf a { type int8; default §x; } }`, codes{invalidDefault, invalidDefault}},
		{"leafref to a sibling in a grouping", bothVersions, `grouping g { leaf a { type int8; } leaf b { type leafref { path "../a"; } default §x; } } container c { uses g; } container d { uses g; }`, codes{invalidDefault}},
		{"leafref without target", bothVersions, `grouping g { leaf b { type leafref { path "../a"; } default x; } }`, nil},
	})
	for _, tt := range []struct {
		target, deviation string
		want              codes
	}{
		{`leaf a { type int8; }`, `deviate add { default §x; }`, codes{invalidDefault}},
		{`leaf a { type int8; default x; }`, `deviate replace { default 1; }`, nil},
		{`leaf a { type int8; default x; }`, `deviate delete { default x; }`, nil},
		{`leaf a { type string; default §x; }`, `deviate replace { type int8; }`, codes{invalidDefault}},
		{`leaf a { type string; default x; }`, `deviate replace { type int8; default 1; }`, nil},
		{`leaf-list a { type int8; default x; default 2; default §y; }`, `deviate delete { default x; } deviate add { default §z; }`, codes{invalidDefault, invalidDefault}},
		{`leaf-list a { type int8; default x; }`, `deviate replace { default 1; }`, nil},
	} {
		checkMarked(t, []string{module("m", "1.1", tt.target),
			module("d", "1.1", `import m { prefix m; } deviation /m:a { `+tt.deviation+` }`)}, tt.want...)
	}

	// The same fault is reported for each place that causes it.
	for modeName, mode := range policyModes {
		set := newSet().implement("m.yang", module("m", "1.1", `grouping g { leaf b { type leafref { path "../a"; } default x; } }
container c { leaf a { type int8; } uses g; }
container d { leaf a { type string; } uses g; }
container e { leaf a { type int8; } uses g; }
container f { uses h; }
grouping h { leaf t { type string; default x; } }
container i { uses h; }`)).
			implement("n.yang", module("n", "1.1", `import m { prefix m; }
deviation /m:i/m:t { deviate replace {
type int8; } }`))
		_, diags := set.compile(mode)
		var got []string
		for _, d := range diags {
			got = append(got, fmt.Sprintf("%s [%s] <- %s", located(d), lines(d.UsesChain), lines(d.Related)))
		}
		want := []string{
			"m.yang invalid_default default 2:61 [m.yang:3] <- ",
			"m.yang invalid_default default 2:61 [m.yang:5] <- ",
			"m.yang invalid_default default 7:44 [m.yang:8] <- n.yang:4",
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: findings = %q, want %q", modeName, got, want)
		}
	}
}

// A name in a default has the meaning that it has in the file of the default.
func TestPrefixesOfIdentityDefaults(t *testing.T) {
	const identities = `identity base; identity a { base base; } identity b { base base; } typedef r { type identityref { base base; } } `
	other := module("o", "1.1", `import i { prefix i; } identity c { base i:base; }`)
	for name, tt := range map[string]struct {
		extra, body string
		want        codes
	}{
		"imported":                   {``, `leaf a { type x:r; default x:a; } leaf b { type x:r; default y:c; }`, nil},
		"unprefixed":                 {``, `leaf a { type x:r; default §a; } identity d { base x:base; } leaf b { type x:r; default d; } leaf c { type x:r; default m:d; }`, codes{invalidDefault}},
		"prefix of the other module": {``, `leaf a { type x:r; default §i:a; }`, codes{invalidDefault}},
		"typedef":                    {`typedef t { type r; default i:a; } typedef u { type r; default b; }`, `leaf a { type x:t; } leaf b { type x:u; }`, nil},
		"grouping":                   {`grouping g { leaf a { type r; default a; } }`, `uses x:g;`, nil},
		"refine":                     {`grouping g { leaf a { type r; } }`, `container c { uses x:g { refine a { default x:a; } } } uses x:g { refine a { default §a; } }`, codes{invalidDefault}},
	} {
		t.Run(name, func(t *testing.T) {
			checkMarked(t, []string{module("i", "1.1", identities+tt.extra), other,
				module("m", "1.1", `import i { prefix x; } import o { prefix y; }`+"\n"+tt.body)}, tt.want...)
		})
	}
	target := module("m", "1.1", `import i { prefix x; } leaf a { type x:r; } leaf b { type x:r; }`)
	checkMarked(t, []string{module("i", "1.1", identities), target, module("d", "1.1", `import m { prefix m; } import i { prefix z; }
deviation /m:a { deviate add { default z:a; } } deviation /m:b { deviate add { default §x:a; } }`)}, invalidDefault)
}

func TestIdentityDefaultNeedsAllBases(t *testing.T) {
	checkMarked(t, []string{module("m", "1.1", `
identity a; identity b; identity one { base a; } identity two { base a; base b; } identity three { base two; }
leaf x { type identityref { base a; base b; } default §one; }
leaf y { type identityref { base a; base b; } default two; }
leaf z { type identityref { base a; base b; } default three; }`)}, invalidDefault)
	runMarked(t, []markedTest{ // an identity with an error can have more bases
		{"unknown base", bothVersions, `identity a; identity b { base §c; } identity d { base b; } leaf x { type identityref { base a; } default d; }`, codes{yang.CodeUnknownIdentity}},
		{"broken base", bothVersions, `identity a; identity b { base §1; } leaf x { type identityref { base a; } default b; }`, codes{syntaxError}},
		{"circle", bothVersions, `identity a; identity b { base c; } identity c { base §b; } leaf x { type identityref { base a; } default b; } leaf y { type identityref { base b; } default c; }`, codes{yang.CodeIdentityCycle}},
		{"broken identity", bothVersions, `identity a; identity b { base a; §foo; } §identty c; leaf x { type identityref { base a; } default b; }`, codes{syntaxError, syntaxError}},
	})
	set := newSet().
		implement("m.yang", module("m", "1", `include s; include t; leaf a { type identityref { base b; } default c; }`)).
		unlisted("s.yang", submodule("s", "1", `identity b; leaf x { type identityref { base b; } default c; }`)).
		unlisted("t.yang", submodule("t", "1", `include s; identity c { base b; }`))
	set.checkErrors(t, "s.yang invalid_default default 2:59")
}

func TestManyDefaults(t *testing.T) {
	// The members of nested unions are examined once.
	var body strings.Builder
	body.WriteString(`typedef u0 { type union { type int8; type boolean; } } `)
	for i := range 60 {
		fmt.Fprintf(&body, `typedef u%d { type union { type u%d; type u%d; } } `, i+1, i, i)
	}
	checkMarked(t, []string{module("m", "1.1", body.String()+`leaf a { type u60; default §x; }`)}, invalidDefault)
}

func TestDefaultsInImportOnlyModules(t *testing.T) {
	newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; }`)).
		importOnly("n.yang", module("n", "1.1", `leaf a { type int8; default x; } typedef t { type int8; default y; } leaf b { type leafref { path "../a"; } default z; }`)).
		checkErrors(t, "n.yang invalid_default default 2:29", "n.yang invalid_default default 2:65")
}
