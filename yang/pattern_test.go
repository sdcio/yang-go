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

// raws returns the patterns of typ as written.
func raws(typ *yang.Type) []string {
	var all []string
	for p := range typ.Patterns() {
		all = append(all, p.Raw)
	}
	return all
}

// allows reports whether s satisfies all patterns of typ.
func allows(typ *yang.Type, s string) bool {
	for p := range typ.Patterns() {
		if !p.MatchString(s) {
			return false
		}
	}
	return true
}

func onlyPattern(t *testing.T, typ *yang.Type) *yang.Pattern {
	t.Helper()
	all := slices.Collect(typ.Patterns())
	if len(all) != 1 {
		t.Fatalf("type has %d patterns, want 1", len(all))
	}
	return all[0]
}

func TestPattern(t *testing.T) {
	typ := typeOf(t, "1.1", `string { pattern '[a-z-[x]]+'; }`, "")
	p := onlyPattern(t, typ)
	if p.Raw != `[a-z-[x]]+` || !p.Active || p.InvertMatch || p.ErrorMessage != "" || p.ErrorAppTag != "" {
		t.Errorf("pattern = %+v", p)
	}
	if p.Regexp == nil || p.RE2 == "" || p.RE2 == p.Raw || p.Regexp.String() != p.RE2 {
		t.Errorf("RE2 = %q, Regexp = %v; want the translation of %q in both", p.RE2, p.Regexp, p.Raw)
	}
	for s, want := range map[string]bool{"abc": true, "axc": false, "": false, "abc1": false} {
		if got := p.MatchString(s); got != want {
			t.Errorf("MatchString(%q) = %v, want %v", s, got, want)
		}
		if got := p.Regexp.MatchString(s); got != want {
			t.Errorf("Regexp.MatchString(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestPatternProperties(t *testing.T) {
	typ := typeOf(t, "1.1", `string {
  pattern "[xX][mM][lL].*" {
    modifier invert-match;
    error-message "must not start with xml";
    error-app-tag "no-xml";
  }
  pattern "[xX][mM][lL].*" { error-message "must start with xml"; }
}`, "")
	all := slices.Collect(typ.Patterns())
	if len(all) != 2 {
		t.Fatalf("type has %d patterns, want 2", len(all))
	}
	inverted, plain := all[0], all[1]
	if !inverted.InvertMatch || inverted.ErrorMessage != "must not start with xml" || inverted.ErrorAppTag != "no-xml" {
		t.Errorf("first pattern = %+v", inverted)
	}
	if plain.InvertMatch || plain.ErrorMessage != "must start with xml" || plain.ErrorAppTag != "" {
		t.Errorf("second pattern = %+v", plain)
	}
	for s, matches := range map[string]bool{"xml-1": true, "abc": false, "": false} {
		if inverted.MatchString(s) == matches || plain.MatchString(s) != matches {
			t.Errorf("MatchString(%q) = %v and %v, want %v and %v", s, inverted.MatchString(s), plain.MatchString(s), !matches, matches)
		}
		if inverted.Regexp.MatchString(s) != matches {
			t.Errorf("Regexp of the inverted pattern: match of %q is %v, want %v", s, !matches, matches)
		}
	}
}

func TestPatternsOfAllLevels(t *testing.T) {
	const definitions = `
typedef word { type string { pattern "[a-z]+"; pattern ".*e.*"; } }
typedef same { type word { length "1..10"; } }
typedef short { type same { pattern ".{1,4}"; } }`
	for _, version := range bothVersions {
		typ := typeOf(t, version, `short { pattern "t.*"; }`, definitions)
		var levels [][]string
		for level := typ; level != nil; level = level.DerivedFrom() {
			levels = append(levels, raws(level))
		}
		want := [][]string{{"t.*"}, {".{1,4}"}, nil, {"[a-z]+", ".*e.*"}}
		if !slices.EqualFunc(levels, want, slices.Equal[[]string]) {
			t.Errorf("levels = %q, want %q", levels, want)
		}
		if got, want := raws(typ.Effective()), []string{"[a-z]+", ".*e.*", ".{1,4}", "t.*"}; !slices.Equal(got, want) {
			t.Errorf("Effective Type has %q, want %q", got, want)
		}
		if got := intervals(typ.Effective().Lengths()); got != "1..10" {
			t.Errorf("Effective Type has lengths %q", got)
		}
		for s, want := range map[string]bool{
			"tree": true, "te": true, "t": false, "trees": false, "free": false, "tre1": false,
		} {
			if got := allows(typ.Effective(), s); got != want {
				t.Errorf("patterns allow %q = %v, want %v", s, got, want)
			}
		}
	}
}

// TestPatternsOfSiblings checks that types derived from one typedef do not get
// each other's patterns.
func TestPatternsOfSiblings(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1", `
typedef base { type string { pattern "a.*"; pattern ".*b.*"; pattern ".*c"; } }
leaf x { type base { pattern "x"; } }
leaf y { type base { pattern "y"; } }
leaf z { type base; }`))
	for path, want := range map[string][]string{
		"/m:x": {"a.*", ".*b.*", ".*c", "x"},
		"/m:y": {"a.*", ".*b.*", ".*c", "y"},
		"/m:z": {"a.*", ".*b.*", ".*c"},
	} {
		if got := raws(leafType(t, schema, path).Effective()); !slices.Equal(got, want) {
			t.Errorf("%s: Effective Type has %q, want %q", path, got, want)
		}
	}
}

func TestPatternsOfUnionMembers(t *testing.T) {
	typ := typeOf(t, "1.1", `union { type string { pattern "a"; } type word; }`, `typedef word { type string { pattern "b+"; } }`)
	if got := raws(typ); got != nil {
		t.Errorf("the union has patterns %q", got)
	}
	var got []string
	for member := range typ.UnionMembers() {
		got = append(got, raws(member.Effective())...)
	}
	if want := []string{"a", "b+"}; !slices.Equal(got, want) {
		t.Errorf("patterns of the members = %q, want %q", got, want)
	}
}

func TestEqualPatternsAreShared(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `
leaf a { type string { pattern "x+"; } }
leaf b { type string { pattern "x+"; } }
leaf c { type string { pattern "x+" { modifier invert-match; } } }`))
	a, b, c := onlyPattern(t, leafType(t, schema, "/m:a")), onlyPattern(t, leafType(t, schema, "/m:b")), onlyPattern(t, leafType(t, schema, "/m:c"))
	if a != b {
		t.Error("equal patterns are not shared")
	}
	if a == c || a.Regexp != c.Regexp {
		t.Error("patterns that differ in the modifier have to share only the Regexp")
	}
}

// TestCorrectedPattern has patterns that are usable after the retry.
func TestCorrectedPattern(t *testing.T) {
	for raw, tt := range map[string]struct{ match, reject string }{
		`^[a-z]+\/[0-9]+$`: {"ab/12", "^ab/12$"},
		`[0-9]+\/[0-9]+`:   {"1/2", `1\/2`},
		`^a[\/]b`:          {"a/b", "^a/b"},
		`\/$`:              {"/", "/$"},
		`\\\/`:             {`\/`, "/"},
		`a^b\/$c$`:         {"a^b/$c", "ab/c"},
	} {
		for _, schema := range checkTolerated(t, bothVersions, "leaf a { type string { pattern '"+raw+"'; } }", yang.CodePatternLenient, "pattern 2:32") {
			p := onlyPattern(t, leafType(t, schema, "/m:a").Effective())
			if p.Raw != raw || !p.Active || p.Regexp == nil || p.RE2 != p.Regexp.String() {
				t.Errorf("%s: pattern = %+v", raw, p)
				continue
			}
			if !p.MatchString(tt.match) || p.MatchString(tt.reject) {
				t.Errorf("%s: want a match of %q and none of %q; translation %s", raw, tt.match, tt.reject, p.RE2)
			}
		}
	}
}

func TestInactivePattern(t *testing.T) {
	for _, raw := range []string{`(?i)abc`, `^[0-9]+(?=\/)$`, `a{1,10000000}`, `[a-z`, `\d+?`, `\`, `^\$`} {
		body := "leaf a { type string { pattern '" + raw + "'; pattern '.*[a-z]'; } }"
		for _, schema := range checkTolerated(t, bothVersions, body, yang.CodePatternLenient, "pattern 2:32") {
			all := slices.Collect(leafType(t, schema, "/m:a").Patterns())
			if len(all) != 2 {
				t.Fatalf("%s: type has %d patterns, want 2", raw, len(all))
			}
			p := all[0]
			if p.Raw != raw || p.Active || p.Regexp != nil || p.RE2 != "" {
				t.Errorf("%s: pattern = %+v, want an inactive one", raw, p)
			}
			if !p.MatchString("") || !p.MatchString("anything") {
				t.Errorf("%s: the inactive pattern rejects a string", raw)
			}
			if !all[1].Active || all[1].MatchString("1") {
				t.Errorf("%s: the other pattern does not apply", raw)
			}
		}
	}
}

func TestInactiveInvertedPattern(t *testing.T) {
	body := `leaf a { type string { pattern "(?i)xml.*" { modifier invert-match; } } }`
	for _, schema := range checkTolerated(t, []string{"1.1"}, body, yang.CodePatternLenient, "pattern 2:32") {
		if p := onlyPattern(t, leafType(t, schema, "/m:a")); !p.InvertMatch || p.Active || !p.MatchString("xml") {
			t.Errorf("pattern = %+v, want an inactive one that allows every string", p)
		}
	}
}

// TestInvalidPatternReportedPerStatement checks that each statement is reported
// once, however many nodes have its type, and that sharing hides none.
func TestInvalidPatternReportedPerStatement(t *testing.T) {
	checkTolerated(t, bothVersions, `typedef t { type string { pattern '('; } }
leaf a { type t; }
leaf b { type t { pattern 'b'; } }
leaf c { type string { pattern '('; } }`, yang.CodePatternLenient, "pattern 2:35", "pattern 5:32")
}

// TestAnchors checks that ^ and $ at the ends of a valid pattern are characters
// under Strict, as XSD says, and anchors under Tolerant.
func TestAnchors(t *testing.T) {
	for raw, tt := range map[string]struct{ literal, anchored string }{
		`^a$`:       {"^a$", "a"},
		`^a.*`:      {"^ab", "ab"},
		`a$`:        {"a$", "a"},
		`^(a|b)\\$`: {`^b\$`, `b\`},
		`^a|b$`:     {"b$", "b"},
		`^$`:        {"^$", ""},
	} {
		body := "leaf a { type string { pattern '" + raw + "'; } }"
		schemas := map[yang.PolicyMode]*yang.Schema{}
		for _, mode := range policyModes {
			schema, diags := compileText(t, mode, moduleText("1", body))
			var want []string
			if mode == yang.PolicyTolerant {
				want = []string{"pattern_lenient pattern 2:32"}
			}
			var got []string
			for _, d := range diags {
				got = append(got, finding(d))
				if d.Severity != yang.SeverityWarning {
					t.Errorf("%s: severity of %s is %v, want a warning", raw, finding(d), d.Severity)
				}
			}
			if schema == nil || !slices.Equal(got, want) {
				t.Fatalf("%s: schema = %v, findings = %q, want %q", raw, schema != nil, got, want)
			}
			schemas[mode] = schema
		}
		strict := onlyPattern(t, leafType(t, schemas[yang.PolicyStrict], "/m:a"))
		if !strict.MatchString(tt.literal) || strict.MatchString(tt.anchored) {
			t.Errorf("%s: Strict does not take the ends literally: %s", raw, strict.RE2)
		}
		tolerant := onlyPattern(t, leafType(t, schemas[yang.PolicyTolerant], "/m:a"))
		if tolerant.MatchString(tt.literal) || !tolerant.MatchString(tt.anchored) || tolerant.Raw != raw {
			t.Errorf("%s: Tolerant does not take the ends as anchors: %+v", raw, tolerant)
		}
	}
}

// TestNoAnchors has valid patterns that mean the same under both policies.
func TestNoAnchors(t *testing.T) {
	for raw, match := range map[string]string{
		`\^a`:       "^a",
		`$1$[a-z]+`: "$1$x", // as in iana-crypt-hash
		`a^b$c`:     "a^b$c",
		`[$]`:       "$",
		`^*`:        "^^", // nothing to repeat without the ^
	} {
		for name, mode := range policyModes {
			schema, diags := compileText(t, mode, moduleText("1", "leaf a { type string { pattern '"+raw+"'; } }"))
			if schema == nil || len(diags) > 0 {
				t.Fatalf("%s, %s: findings = %+v", name, raw, diags)
			}
			if p := onlyPattern(t, leafType(t, schema, "/m:a")); !p.MatchString(match) {
				t.Errorf("%s, %s: no match of %q; translation %s", name, raw, match, p.RE2)
			}
		}
	}
}
