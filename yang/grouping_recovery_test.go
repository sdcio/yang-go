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
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sdcio/yang-go/yang"
)

// What was left out of a grouping, a uses statement or an identity does not make
// the statements that depend on it wrong.
func TestBrokenGroupingCausesNoFurtherErrors(t *testing.T) {
	const g = ` grouping g { leaf a { type string; } container c; }`
	for name, tt := range map[string]struct{ body, want string }{
		"identity":                {`leaf a { type identityref { base i; } } identity i x;`, "identity 2:52"},
		"misspelled identity":     {`identity b { base i; } identit i;`, "identit 2:24"},
		"unnamed identity":        {`identity b { base i; } identity;`, "identity 2:24"},
		"base of an identity":     {`identity b { base c x; } identity c; leaf a { type identityref { base b; } }`, "base 2:21"},
		"grouping":                {`uses g; grouping g x { leaf a { type string; } }`, "grouping 2:20"},
		"misspelled grouping":     {`uses g; groupng g { leaf a { type string; } }`, "groupng 2:9"},
		"swallowed grouping":      {`description "d" grouping g { leaf a { type string; } } uses g;`, "description 2:17"},
		"prefix":                  {`import o { prefix x y; } uses x:g; identity i { base x:i; }`, "prefix 2:21"},
		"inner grouping":          {`container x { grouping h x { leaf b { type string; } } uses h { refine b { description "d"; } } }` + g, "grouping 2:26"},
		"one of two groupings":    {`grouping g { leaf a { type string; } } grouping g x { leaf b { type string; } } uses g { refine b { description "d"; } }`, "grouping 2:51"},
		"refined node":            {`uses g { refine a { config false; } } grouping g { leaf a x { type string; } }`, "leaf 2:59"},
		"unnamed refined node":    {`uses g { refine a { config false; } } grouping g { leaf { type string; } }`, "leaf 2:52"},
		"type of a refined node":  {`uses g { refine a { must "x"; } } grouping g { leaf a { type t x; } }`, "type 2:64"},
		"uses in a grouping":      {`uses g { refine c/a { config false; } } grouping g { container c { uses; } }`, "uses 2:68"},
		"augmented node":          {`uses g { augment a { leaf x { type string; } } } grouping g { container a x; }`, "container 2:75"},
		"node of another augment": {`uses g { augment c { container k x; } augment c/k { leaf z { type string; } } }` + g, "container 2:34"},
		"other augment":           {`uses g { augment c { container k; } augment c/k/m { leaf z { type string; } } augment c/k x; }` + g, "augment 2:91"},
		"key from a grouping":     {`list l { key a; uses g; } grouping g { leaf a x { type string; } }`, "leaf 2:47"},
		"unique from an augment":  {`list l { key a; unique c/x; uses g { augment c x { leaf x { type string; } } } }` + g, "augment 2:48"},
		"key in an augment":       {`uses g { augment c { list l { key k; leaf k x; } } }` + g, "leaf 2:45"},
		"refined config":          {`container s { config false; uses g { refine a { config fals; } } } grouping g { container a { config true; } }`, "config 2:56"},
		"refine without end":      {`container s { config false; uses g { refine a x { config false; } } } grouping g { container a { config true; } }`, "refine 2:47"},
		"refined default":         {`uses g { refine c { default b x; } } grouping g { choice c { default z; case b; } }`, "default 2:31"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				newSet().implement("m.yang", module("m", version, tt.body)).
					importOnly("o.yang", module("o", version, `grouping g; identity i;`)).
					checkErrors(t, "m.yang syntax_error "+tt.want)
			}
		})
	}
	checkRecovery(t, []string{"1.1"}, `uses g { refine a { description "d"; } } grouping g { action a x; }`, "syntax_error action 2:64")
}

// Problems that no broken statement can explain are still reported.
func TestProblemsBesideBrokenGroupings(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"other identity":            {`identity a x; identity b { base c; }`, []string{"syntax_error identity 2:12", "unknown_identity base 2:33"}},
		"other grouping":            {`grouping a x; uses b;`, []string{"syntax_error grouping 2:12", "unknown_grouping uses 2:20"}},
		"other node":                {`grouping g { leaf a x; container b; } uses g { refine c { description "d"; } }`, []string{"syntax_error leaf 2:21", "unknown_child_name refine 2:55"}},
		"node of another container": {`list l { key a; leaf b { type string; } } container c { uses g x; } grouping g { leaf a { type string; } }`, []string{"syntax_error uses 2:64", "unknown_child_name key 2:14"}},
		"other property":            {`uses g { refine c { default b; config x; } } grouping g { choice c { case a; } }`, []string{"syntax_error config 2:39", "unknown_child_name default 2:29"}},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want...) })
	}
}

// A list with a uses statement is not reported as empty, so its key is checked.
func TestKeyFromEmptyGrouping(t *testing.T) {
	checkRecovery(t, bothVersions, `list l { key a; uses g; } grouping g;`, "unknown_child_name key 2:14")
}

func TestBrokenGroupingsAcrossFiles(t *testing.T) {
	const user = `uses g; identity a { base i; }`
	for name, tt := range map[string]struct {
		statement string // of the submodule that uses the definitions of another
		want      []string
	}{
		"include":         {`include u x;`, []string{"s.yang syntax_error include 2:11"}},
		"spelling":        {`inclde u;`, []string{"s.yang syntax_error inclde 2:1"}},
		"no include":      {``, []string{"s.yang unknown_grouping uses 2:7", "s.yang unknown_identity base 2:28"}},
		"other statement": {`contact c x;`, []string{"s.yang syntax_error contact 2:11", "s.yang unknown_grouping uses 2:19", "s.yang unknown_identity base 2:40"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := newSet().implement("m.yang", module("m", "1", `include s; include u;`)).
				unlisted("s.yang", submodule("s", "1", tt.statement+` `+user)).
				unlisted("u.yang", submodule("u", "1", `grouping g; identity i;`)).compile(yang.PolicyStrict)
			var got []string
			for _, d := range diags {
				got = append(got, d.Location.File+" "+finding(d))
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings = %q, want %q", got, tt.want)
			}
		})
	}
	for _, v := range bothVersions {
		newSet().implement("m.yang", module("m", v, `import n { prefix n; } uses n:g { refine a { description "d"; } } identity b { base n:i; }`)).
			importOnly("n.yang", module("n", v, "grouping g {\n leaf a {\n  type string;\n  units \"u;\n }\n}\nidentity i;")).
			checkErrors(t, "n.yang syntax_error units 5:9")
	}
}

func TestGroupingDiagnosticOrderIsStable(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(8))
	const count = 30
	set := newSet()
	for i := range count {
		set.implement(fmt.Sprintf("n%02d.yang", i), module(fmt.Sprintf("n%02d", i), "1.1", fmt.Sprintf(
			`grouping g { leaf a x; list l { key k; leaf b { type string { pattern "["; } } } } uses g { refine z { config false; } } identity i { base j%d; } identity c { base c; }`, i)))
	}
	_, want := set.compile(yang.PolicyStrict)
	if len(want) < 5*count {
		t.Fatalf("%d diagnostics, want at least %d", len(want), 5*count)
	}
	for range 20 {
		if _, got := set.compile(yang.PolicyStrict); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("diagnostics differ between runs:\n%+v\n%+v", got, want)
		}
	}
}

// The time and memory for many errors must not grow with the square of their
// number.
func TestManyGroupingErrors(t *testing.T) {
	const count = 10000
	repeat := func(format string) string {
		var b strings.Builder
		for i := range count {
			fmt.Fprintf(&b, format+"\n", i, i+1)
		}
		return b.String()
	}
	for name, body := range map[string]string{
		"circular identities": repeat(`identity i%d { base i%d; base i0; }`) + fmt.Sprintf(`identity i%d;`, count),
		"circular groupings":  repeat(`grouping g%d { uses g%d; uses g0; }`) + fmt.Sprintf(`grouping g%d;`, count),
		"broken groupings":    repeat(`grouping g%d { leaf a x; uses h%d; }`),
		"broken refines":      `grouping g { container c; } uses g { ` + repeat(`refine c { config x%d; description y%d z; }`) + `}`,
		"broken nodes":        `uses g { ` + repeat(`refine a%d { config x%d; }`) + `} grouping g { ` + repeat(`leaf a%d x%d;`) + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, diags := newSet().implement("m.yang", module("m", "1.1", body)).compile(yang.PolicyStrict)
			took := time.Since(start)
			related := 0
			for _, d := range diags {
				related += len(d.Related)
			}
			if len(diags) < count-1 || related > 100*len(diags) {
				t.Errorf("%d diagnostics with %d related locations", len(diags), related)
			}
			if took > 10*time.Second {
				t.Errorf("Compile() took %v", took)
			}
			t.Log(took)
		})
	}
}
