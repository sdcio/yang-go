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
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sdcio/yang-go/yang"
)

// What was left out of a type or typedef does not make the rest of it, or a type
// that depends on it, wrong.
func TestBrokenTypeCausesNoFurtherErrors(t *testing.T) {
	for name, tt := range map[string]struct{ body, want string }{
		"enum value":                 {`leaf a { type enumeration { enum a { value x; } enum b { value 0; } } }`, "syntax_error value 2:44"},
		"enum value without end":     {`leaf a { type enumeration { enum a; enum b { value 5 x; } enum c; enum d { value 1; } } }`, "syntax_error value 2:54"},
		"misspelled enum value":      {`leaf a { type enumeration { enum a { valeu 7; } enum b { value 0; } } }`, "syntax_error valeu 2:38"},
		"bit name":                   {`leaf a { type bits { bit a; bit 1b { position 5; } bit c; bit d { position 1; } } }`, "syntax_error bit 2:33"},
		"misspelled enum":            {`leaf a { type enumeration { enum a; enun b { value 5; } enum c; enum d { value 1; } } }`, "syntax_error enun 2:37"},
		"repeated enum":              {`leaf a { type enumeration { enum a; enum a { value 5; } enum c; enum d { value 1; } } }`, "syntax_error enum 2:42"},
		"only enum":                  {`leaf a { type enumeration { enum a b; } }`, "syntax_error enum 2:36"},
		"stray block of enums":       {`leaf a { type enumeration; { enum a; } }`, "syntax_error leaf 2:28"},
		"fraction digits":            {`leaf a { type decimal64 { fraction-digits 19; range "1.5..2"; } }`, "syntax_error fraction-digits 2:43"},
		"fraction digits, no end":    {`leaf a { type decimal64 { fraction-digits 2 range "1.5..2"; } }`, "syntax_error fraction-digits 2:45"},
		"base":                       {`leaf a { type identityref { base 1x; } }`, "syntax_error base 2:34"},
		"misspelled path":            {`leaf a { type leafref { pth "../b"; } }`, "syntax_error pth 2:25"},
		"only union member":          {`leaf a { type union { type 1x; } }`, "syntax_error type 2:28"},
		"enum of a typedef":          {`typedef t { type enumeration { enum a; enum b x; } } leaf a { type t { enum b; } }`, "syntax_error enum 2:47"},
		"enum value of a typedef":    {`typedef t { type enumeration { enum a { value 3 x; } } } leaf a { type t { enum a { value 3; } } }`, "syntax_error value 2:49"},
		"fraction digits of typedef": {`typedef t { type decimal64 { fraction-digits 19; } } leaf a { type t { range "1.5..2"; } }`, "syntax_error fraction-digits 2:46"},
		"range of a typedef":         {`typedef t { type int8 { range 1; range 2; } } leaf a { type t { range 2; } }`, "syntax_error range 2:34"},
		"second type of a typedef":   {`typedef t { type int8; type string; } leaf a { type t { length 1; } }`, "syntax_error type 2:24"},
		"member of a typedef":        {`typedef t { type union { type string; type x y; } } leaf a { type t; }`, "syntax_error type 2:46"},
		"typedef in an inner scope":  {`typedef t { type string; } container c { typedef t { type int8 x; } leaf a { type t { range 1; } } }`, "syntax_error type 2:64"},
		"one of two typedefs":        {`typedef t { type string; } typedef t { type int8 x; } leaf a { type t { range 1; } }`, "syntax_error type 2:50"},
		"typedef in a circle":        {`typedef a { type b x; } typedef b { type a; } leaf a { type b; }`, "syntax_error type 2:20"},
		"typedef without semicolon":  {`description "d" typedef t { type string; } leaf a { type t { length 1; } }`, "syntax_error description 2:17"},
		"prefix used twice":          {`import o { prefix o; } import p { prefix o; } leaf a { type o:p; }`, "syntax_error prefix 2:42"},
		"prefix of the module":       {`import o { prefix m; } leaf a { type m:o; }`, "syntax_error prefix 2:19"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				newSet().implement("m.yang", module("m", version, tt.body)).
					importOnly("o.yang", module("o", version, `typedef o { type string; }`)).
					importOnly("p.yang", module("p", version, `typedef p { type string; }`)).
					checkErrors(t, "m.yang "+tt.want)
			}
		})
	}
}

// Problems that no broken statement can explain are still reported.
func TestProblemsBesideBrokenTypes(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"rest of the type":     {`leaf a { type int8 { foo x; range "300"; } }`, []string{"syntax_error foo 2:22", "syntax_error range 2:35"}},
		"written enum values":  {`leaf a { type enumeration { enum a { value 1; } enun b; enum c { value 1; } } }`, []string{"syntax_error enun 2:49", "syntax_error value 2:72"}},
		"other union member":   {`typedef t { type union { type u; type 1x; } }`, []string{"syntax_error type 2:39", "unknown_type type 2:31"}},
		"typedef out of scope": {`typedef t { type string; } container c { typedef t { type int8 x; } } leaf a { type t { range 1; } }`, []string{"syntax_error type 2:64", "syntax_error range 2:89"}},
		"other circle":         {`typedef a { type b; } typedef b { type a; } typedef c { type a x; }`, []string{"syntax_error type 2:64", "syntax_error type 2:40"}},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want...) })
	}
}

// An error in one file does not make the types in another look wrong.
func TestBrokenTypesAcrossFiles(t *testing.T) {
	const older, newer = `revision 2020-01-01; typedef t { type string; }`, `revision 2021-01-01;`
	const quote = "typedef t {\n type string {\n  length \"1;\n }\n description \"x\";\n}"
	for _, v := range bothVersions {
		importer := module("m", v, `import n { prefix n; } leaf a { type n:t { length 2; } }`)
		includer := module("m", v, `include s; leaf a { type t { length 2; } }`)
		for name, tt := range map[string]struct {
			set  *fileSet
			want string
		}{
			"imported": {newSet().implement("m.yang", importer).importOnly("n.yang", module("n", v, quote)),
				"n.yang syntax_error length 6:15"},
			"included": {newSet().implement("m.yang", includer).unlisted("s.yang", submodule("s", v, quote)),
				"s.yang syntax_error length 6:15"},
			"included without end": {newSet().implement("m.yang", includer).unlisted("s.yang", submodule("s", v, `typedef t { type string { length "1; } }`)),
				"s.yang syntax_error length 2:34"},
			"included by the imported": {newSet().implement("m.yang", importer).importOnly("n.yang", module("n", v, `include r;`)).
				unlisted("r.yang", `submodule r { yang-version `+v+`; belongs-to n { prefix n; } typedef t { type string length 1; } }`),
				"r.yang syntax_error type " + map[string]string{"1": "1:82", "1.1": "1:84"}[v]},
			"revision-date of an import": {newSet().implement("m.yang", module("m", v, `import n { prefix n; revision-date 2020-1-1; } leaf a { type n:t; }`)).
				importOnly("n1.yang", module("n", v, older)).importOnly("n2.yang", module("n", v, newer)),
				"m.yang syntax_error revision-date 2:36"},
			"revision of the imported": {newSet().implement("m.yang", importer).
				importOnly("n1.yang", module("n", v, `revision 2022-1-1; typedef t { type string; }`)).importOnly("n2.yang", module("n", v, newer)),
				"n1.yang syntax_error revision 2:10"},
			"newest of the imported": {newSet().implement("m.yang", importer).
				importOnly("n1.yang", `module n {`).importOnly("n2.yang", module("n", v, newer)),
				"n1.yang syntax_error module 1:11"},
			"revision-date of an include": {newSet().implement("m.yang", module("m", v, `include s { revision-date 2020-1-1; } leaf a { type t; }`)).
				unlisted("s1.yang", submodule("s", v, older)).unlisted("s2.yang", submodule("s", v, newer)),
				"m.yang syntax_error revision-date 2:27"},
			"revision of the included": {newSet().implement("m.yang", includer).
				implement("s1.yang", submodule("s", v, `revision 2022-1-1; typedef t { type string; }`)).implement("s2.yang", submodule("s", v, newer)),
				"s1.yang syntax_error revision 2:10"},
			"newest of the included": {newSet().implement("m.yang", includer).
				implement("s1.yang", `submodule s {`).implement("s2.yang", submodule("s", v, newer)),
				"s1.yang syntax_error submodule 1:14"},
			"include that resembles none": {newSet().implement("m.yang", module("m", v, `include s; bring-in u; leaf a { type t; }`)).
				unlisted("s.yang", submodule("s", v, `include u;`)).unlisted("u.yang", submodule("u", v, `typedef t { type string; }`)),
				"m.yang syntax_error bring-in 2:12"},
		} {
			t.Run(name+"/"+v, func(t *testing.T) { tt.set.checkErrors(t, tt.want) })
		}
	}
}

// A YANG 1.0 file is not blamed for a missing include that is there but broken.
func TestBrokenIncludeOfTypedef(t *testing.T) {
	for statement, want := range map[string][]string{
		`include u x;`:                {"syntax_error include 2:11"},
		`inclde u;`:                   {"syntax_error inclde 2:1"},
		`include;`:                    {"syntax_error include 2:1"},
		`organization "o" include u;`: {"syntax_error organization 2:18"},
		`typedef t x;`:                {"syntax_error typedef 2:11"},
		`organization "o" typedef t { type int8; }`: {"syntax_error organization 2:18"},
		`include other x;`:                          {"syntax_error include 2:15", "typedef_in_unincluded_submodule type 2:32"},
	} {
		_, diags := newSet().implement("m.yang", module("m", "1", `include s; include u;`)).
			unlisted("s.yang", submodule("s", "1", statement+` leaf a { type t; }`)).
			unlisted("u.yang", submodule("u", "1", `typedef t { type string; }`)).compile(yang.PolicyStrict)
		var got []string
		for _, d := range diags {
			got = append(got, finding(d))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: findings = %q, want %q", statement, got, want)
		}
	}
}

func TestTypeDiagnosticOrderIsStable(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(8))
	const count = 40
	set := newSet()
	var want []string
	for i := range count {
		name := fmt.Sprintf("n%02d", i)
		body := fmt.Sprintf(`import n%02d { prefix x; } `, (i+1)%count)
		if i == count-1 {
			body = `import absent { prefix x; } `
		}
		body += `typedef a { type b; } typedef b { type a; } typedef c { type int8 { range 5..1; } } typedef d { type string x; }
leaf e { type x:c; } leaf f { type x:d; } leaf g { type x:none; } leaf h { type c { range 9; } }
leaf i { type enumeration { enum a; enum a; } }`
		body += strings.Repeat(` container z { config maybe; }`, count-i) // the first files take the longest
		set.implement(name+".yang", module(name, "1.1", body))
	}
	for i := range count {
		want = append(want, fmt.Sprintf("n%02d.yang syntax_error type", i))
	}
	for i := range count {
		file := fmt.Sprintf("n%02d.yang ", i)
		want = append(want, file+"syntax_error type", file+"syntax_error range")
	}
	for i := range count {
		file := fmt.Sprintf("n%02d.yang ", i)
		if i < count-1 {
			want = append(want, file+"unknown_type type")
		}
		want = append(want, file+"syntax_error enum")
	}

	var first []yang.Diagnostic
	for run := range 20 {
		_, diags := set.compile(yang.PolicyStrict)
		if run > 0 {
			if !reflect.DeepEqual(diags, first) {
				t.Fatalf("run %d gives other diagnostics or another order", run)
			}
			continue
		}
		first = diags
		var got []string
		for _, d := range diags {
			if slices.Contains([]string{"type", "range", "enum"}, d.Statement) {
				got = append(got, d.Location.File+" "+d.Code.String()+" "+d.Statement)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("findings = %q\n    want = %q", got, want)
		}
	}
}

// repeated returns count copies of text with # replaced by the number of each.
func repeated(count int, text string) string {
	var b strings.Builder
	for i := range count {
		b.WriteString(strings.ReplaceAll(text, "#", fmt.Sprint(i)))
	}
	return b.String()
}

// The time to compile types grows no faster than their number, broken or not.
func TestManyTypes(t *testing.T) {
	const count = 30_000
	name := strings.Repeat("n", 100_000)
	for title, tt := range map[string]struct {
		set    *fileSet
		errors int
	}{
		"enums restricted often": {oneModule("1.1", `typedef b { type enumeration { `+repeated(count, `enum e#;`)+` } }`+
			repeated(count, `typedef d# { type b { enum e1; } }`)), 0},
		"ranges restricted often": {oneModule("1.1", `typedef b { type uint32 { range "0`+intervalList(count)+`"; } }`+
			repeated(count, `typedef d# { type b { range max; } }`)), 0},
		"typedefs of a submodule that is not included": {newSet().
			implement("m.yang", module("m", "1", `include s;`+repeated(count, `leaf a# { type t; }`))).
			unlisted("s.yang", submodule("s", "1", `include u;`)).
			unlisted("u.yang", submodule("u", "1", `typedef t { type string; }`)), count},
		"broken restrictions on one line": {oneModule("1.1", `typedef b { type int8 x; } leaf l { type union {`+
			repeated(count, `type b { range "#x"; } type int8 { range "#" y; } type t# { enum a; }`)+` } }`), 3*count + 1},
		"broken enums": {oneModule("1.1", `leaf l { type enumeration {`+repeated(count, `enum e# x; enum f# { value y; }`)+` } }`), 2 * count},
		"missing quotes": {oneModule("1.1", repeated(count,
			"leaf a# { units \"u; type string; }\nleaf b# { units \"u\"; type string { length \"1; } }\n")), 1},
		"restrictions of a long name": {oneModule("1.1", `typedef `+name+` { type enumeration { enum q; } } leaf x { type `+name+` { `+
			repeated(count, `enum e#;`)+` } }`), count},
	} {
		t.Run(title, func(t *testing.T) {
			start := time.Now()
			_, diags := tt.set.compile(yang.PolicyStrict)
			took := time.Since(start)
			errors := 0
			for _, d := range diags {
				if d.Severity == yang.SeverityError {
					errors++
				}
			}
			if errors != tt.errors {
				t.Errorf("%d errors, want %d", errors, tt.errors)
			}
			if took > 15*time.Second {
				t.Errorf("Compile() took %v", took)
			}
		})
	}
}

// intervalList returns the rest of a range of count more intervals.
func intervalList(count int) string {
	var b strings.Builder
	for i := range count {
		fmt.Fprintf(&b, "|%d", 2*i+2)
	}
	return b.String()
}

// Many circles through one long derivation give one diagnostic each, whose size
// does not depend on the length of the derivation.
func TestManyCircularTypedefs(t *testing.T) {
	const count = 3_000
	var body strings.Builder
	for i := range count - 1 {
		fmt.Fprintf(&body, "typedef t%d { type t%d; } ", i, i+1)
	}
	fmt.Fprintf(&body, "typedef t%d { type union { %s } }", count-1, repeated(count, "type t#; "))
	_, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", body.String()))
	if len(diags) != count {
		t.Errorf("%d diagnostics, want one for each member", len(diags))
	}
	for _, d := range diags {
		if len(d.Related) > 100 {
			t.Fatalf("%d related locations", len(d.Related))
		}
	}
}
