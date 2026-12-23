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
	"slices"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// defaultsAt returns the defaults of the leaf or leaf-list at path.
func defaultsAt(t *testing.T, schema *yang.Schema, path string) []string {
	t.Helper()
	switch n := mustFind(t, schema, path).(type) {
	case *yang.Leaf:
		if value, ok := n.Default(); ok {
			return []string{value}
		}
	case *yang.LeafList:
		return slices.Collect(n.Defaults())
	}
	return nil
}

func TestDefaultWhitespace(t *testing.T) {
	const (
		strict   = "m.yang invalid_default "
		tolerant = "m.yang default_whitespace "
	)
	const types = `identity i; typedef e { type enumeration { enum on; } } `
	for name, tt := range map[string]struct {
		body string
		at   []string // of the findings, which are the same under both policies
		want map[string][]string
	}{
		"after":   {`leaf a { type uint32 { range "1..999"; } default "10 "; }`, []string{"default 2:50"}, map[string][]string{"/m:a": {"10"}}},
		"before":  {`leaf a { type int8; default " 10"; }`, []string{"default 2:29"}, map[string][]string{"/m:a": {"10"}}},
		"tabs":    {`leaf a { type int8; default "\t10\n"; }`, []string{"default 2:29"}, map[string][]string{"/m:a": {"10"}}},
		"boolean": {`leaf a { type boolean; default "true "; }`, []string{"default 2:32"}, map[string][]string{"/m:a": {"true"}}},
		"decimal": {`leaf a { type decimal64 { fraction-digits 1; } default " 1.5"; }`, []string{"default 2:56"}, map[string][]string{"/m:a": {"1.5"}}},
		"enum":    {types + `leaf a { type e; default "on "; }`, []string{"default 2:82"}, map[string][]string{"/m:a": {"on"}}},
		"union":   {`leaf a { type union { type int8; type boolean; } default "10 "; }`, []string{"default 2:58"}, map[string][]string{"/m:a": {"10"}}},
		"leaf-list": {`leaf-list a { type int8; default 1; default "2 "; default " 3"; }`, []string{"default 2:45", "default 2:59"},
			map[string][]string{"/m:a": {"1", "2", "3"}}},
		"typedef": {`typedef t { type int8; default "10 "; } typedef u { type t; } leaf a { type t; } leaf b { type u; } leaf-list c { type u; }`,
			[]string{"default 2:32"}, map[string][]string{"/m:a": {"10"}, "/m:b": {"10"}, "/m:c": {"10"}}},
		"restricted typedef": {`typedef t { type int8; default "10 "; } leaf a { type t { range "1..20"; } } typedef u { type t { range "1..30"; } } leaf b { type u; }`,
			[]string{"default 2:32"}, map[string][]string{"/m:a": {"10"}, "/m:b": {"10"}}},
		"grouping": {`grouping g { leaf a { type int8; default "10 "; } } container c { uses g; } container d { uses g; }`,
			[]string{"default 2:42"}, map[string][]string{"/m:c/a": {"10"}, "/m:d/a": {"10"}}},
		"refine": {`grouping g { leaf a { type int8; } } container c { uses g { refine a { default "10 "; } } } container d { uses g; }`,
			[]string{"default 2:80"}, map[string][]string{"/m:c/a": {"10"}, "/m:d/a": nil}},
		"refined leaf-list": {`grouping g { leaf-list a { type int8; default "9 "; } } uses g { refine a { default 1; default "2 "; } }`,
			[]string{"default 2:96"}, map[string][]string{"/m:a": {"1", "2"}}},
		"deviation": {`leaf-list a { type int8; default 1; default 2; } deviation /m:a { deviate delete { default 1; } deviate add { default "3 "; } }`,
			[]string{"default 2:119"}, map[string][]string{"/m:a": {"2", "3"}}},
		"leafref": {`leaf t { type int8; } leaf a { type leafref { path "../t"; } default "10 "; }`,
			[]string{"default 2:70"}, map[string][]string{"/m:a": {"10"}}},
		"typedef of a leafref": {`leaf t { type int8; } leaf s { type string; } typedef r { type leafref { path "../t"; } default "10 "; }
typedef q { type leafref { path "../s"; } default "10 "; } leaf a { type r; } leaf b { type q; } leaf-list c { type r; }`,
			[]string{"default 2:97"}, map[string][]string{"/m:a": {"10"}, "/m:b": {"10 "}, "/m:c": {"10"}}},
	} {
		t.Run(name, func(t *testing.T) {
			var wantStrict, wantTolerant []string
			for _, at := range tt.at {
				wantStrict, wantTolerant = append(wantStrict, strict+at), append(wantTolerant, tolerant+at)
			}
			schema := oneModule("1.1", tt.body).checkBoth(t, wantStrict, wantTolerant, true)
			for path, want := range tt.want {
				if got := defaultsAt(t, schema, path); !slices.Equal(got, want) {
					t.Errorf("defaults of %s = %q, want %q", path, got, want)
				}
			}
		})
	}
}

// Whitespace that a type allows is part of the value.
func TestDefaultWhitespaceOfValidValue(t *testing.T) {
	for body, want := range map[string]string{
		`leaf a { type string; default "x "; }`:                             "x ",
		`leaf a { type union { type int8; type string; } default " 10 "; }`: " 10 ",
		`leaf a { type bits { bit x; bit y; } default " x  y "; }`:          " x  y ",
	} {
		if got := defaultsAt(t, oneModule("1.1", body).mustCompile(t), "/m:a"); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: default = %q, want %q", body, got, want)
		}
	}
	schema := oneModule("1.1", `leaf a { type string { length 1; } default "x "; }`).
		check(t, yang.SeverityWarning, "m.yang default_violates_restriction default 2:44")
	if got := defaultsAt(t, schema, "/m:a"); !slices.Equal(got, []string{"x "}) {
		t.Errorf("default = %q, want it as written", got)
	}
}

func TestDefaultWhitespaceDoesNotExcuseAnotherFault(t *testing.T) {
	for body, at := range map[string]string{
		`leaf a { type int8; default " x "; }`:       "default 2:29",
		`leaf a { type int8; default " "; }`:         "default 2:29",
		`leaf a { type int8; default "1 0"; }`:       "default 2:29",
		"leaf a { type int8; default \"1\u00a0\"; }": "default 2:29",
		`leaf a { type int8; default "1000 "; }`:     "default 2:29",
		`leaf a { type empty; default " "; }`:        "default 2:30",
	} {
		oneModule("1", body).checkErrors(t, "m.yang invalid_default "+at)
	}
	// The value without the whitespace can violate a restriction, which is tolerated too.
	for body, want := range map[string]struct{ strict, tolerant []string }{
		`leaf a { type int8 { range "1..5"; } default "10 "; }`: {
			[]string{"m.yang invalid_default default 2:46"},
			[]string{"m.yang default_whitespace default 2:46", "m.yang default_violates_restriction default 2:46"}},
		`typedef t { type int8; default "10 "; } leaf a { type t { range "1..5"; } }`: {
			[]string{"m.yang invalid_default default 2:32"},
			[]string{"m.yang default_whitespace default 2:32", "m.yang default_violates_restriction type 2:50"}},
	} {
		schema := oneModule("1.1", body).checkBoth(t, want.strict, want.tolerant, true)
		if got := defaultsAt(t, schema, "/m:a"); !slices.Equal(got, []string{"10"}) {
			t.Errorf("%s: default = %q, want 10", body, got)
		}
	}
}
