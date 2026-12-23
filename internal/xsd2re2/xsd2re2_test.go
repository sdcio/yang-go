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

package xsd2re2_test

import (
	"strings"
	"testing"
	"time"

	"github.com/sdcio/yang-go/internal/xsd2re2"
)

func TestMatch(t *testing.T) {
	type all = []string
	for _, tt := range []struct {
		name    string
		pattern string
		match   []string
		reject  []string
	}{
		// The whole string has to match.
		{"anchored", `abc`, all{"abc"}, all{"", "xabc", "abcx", "abc\n", "\nabc", "abcabc"}},
		{"anchored alternatives", `a|bc`, all{"a", "bc"}, all{"ac", "ab", "abc", "bca"}},
		{"empty", ``, all{""}, all{"a", "\n"}},
		{"empty alternative", `a|`, all{"a", ""}, all{"b"}},
		{"empty group", `a()b`, all{"ab"}, all{"a", "a()b"}},
		{"nested groups", `(a(b|c))+d`, all{"abd", "acabd"}, all{"d", "abc"}},

		// ^ and $ are ordinary characters.
		{"caret and dollar", `^a$`, all{"^a$"}, all{"a", "^a", "a$"}},
		{"caret and dollar inside", `a^b$c`, all{"a^b$c"}, all{"abc"}},
		{"repeated dollar", `$*`, all{"", "$$"}, all{"a"}},

		{"dot", `.`, all{"a", " ", "\t", "é", "🙂", "\u2028"}, all{"", "\n", "\r", "ab"}},
		{"dot in a class", `[.]`, all{"."}, all{"a"}},

		// Quantifiers.
		{"optional", `ab?`, all{"a", "ab"}, all{"abb"}},
		{"star", `ab*`, all{"a", "abbb"}, all{""}},
		{"plus", `ab+`, all{"ab", "abb"}, all{"a"}},
		{"exact", `a{2}`, all{"aa"}, all{"a", "aaa"}},
		{"at least", `(ab){2,}`, all{"abab", "ababab"}, all{"ab", "abb"}},
		{"between", `a{1,3}`, all{"a", "aaa"}, all{"", "aaaa"}},
		{"zero", `ba{0}`, all{"b"}, all{"ba"}},
		{"leading zeros", `a{002}`, all{"aa"}, all{"a"}},
		{"quantified escape", `\.{2}`, all{".."}, all{"."}},
		{"quantified character above ASCII", `é+`, all{"éé"}, all{"e"}},

		// Escapes.
		{"white space escapes", `\n\r\t`, all{"\n\r\t"}, all{"nrt"}},
		{"escaped metacharacters", `\\\|\.\-\^\?\*\+\{\}\(\)\[\]`, all{`\|.-^?*+{}()[]`}, nil},
		{"escapes in a class", `[\\\|\.\-\^\?\*\+\{\}\(\)\[\]\n]+`, all{`\|.-^?*+{}()[]` + "\n"}, all{"n", "a"}},
		{"characters special only in RE2", `a#/ "'&~%`, all{`a#/ "'&~%`}, nil},
		{"control character", "a\u0085", all{"a\u0085"}, all{"a"}},

		// Classes.
		{"ranges", `[a-cx0-3]+`, all{"abcx0123"}, all{"d", "4", "-"}},
		{"negated", `[^a-c]`, all{"d", "^", "\n", "é"}, all{"a", "b", ""}},
		{"hyphen first", `[-a]+`, all{"-a"}, all{"b"}},
		{"hyphen last", `[a-]+`, all{"-a"}, all{"b"}},
		{"hyphen after a range", `[a-c-]+`, all{"-b"}, all{"d"}},
		{"hyphen first in a negated class", `[^-a]`, all{"b"}, all{"-", "a"}},
		{"escaped hyphen", `[a\-c]+`, all{"a-c"}, all{"b"}},
		{"escaped range ends", `[\[-\]]+`, all{`[\]`}, all{"a", "-"}},
		{"range to a hyphen", `[+--]+`, all{"+,-"}, all{"."}},
		{"caret not first", `[a^]+`, all{"a^"}, all{"b"}},
		{"negated caret", `[^^]`, all{"a"}, all{"^"}},
		{"metacharacters in a class", `[.?*+(){}|$]+`, all{".?*+(){}|$"}, all{"a", `\`}},
		{"case matters", `[k]k`, all{"kk"}, all{"KK", "\u212Ak"}},
		{"above ASCII", `[à-ý🙂]+`, all{"éô🙂"}, all{"e"}},

		// Subtraction.
		{"subtraction", `[a-z-[aeiou]]+`, all{"xyz"}, all{"a", "xe", "-", "x]", "["}},
		{"subtraction from a negated class", `[^a-c-[x-z]]`, all{"d", "-", "A"}, all{"a", "c", "x", "z"}},
		{"negated subtraction", `[a-z-[^a-c]]`, all{"a", "c"}, all{"d", "z", "-"}},
		{"nested subtraction", `[a-z-[d-f-[e]]]`, all{"c", "e", "g"}, all{"d", "f"}},
		{"subtraction after a hyphen", `[a--[a]]`, all{"-"}, all{"a", "["}},
		{"subtraction of an escape", `[\w-[\d]]+`, all{"aé+"}, all{"1", "٣", "_"}},
		{"subtraction from a category", `[\p{L}-[\p{Lu}]]+`, all{"aßя"}, all{"A", "Я", "1"}},
		{"subtraction leaves nothing", `[a-[a]]`, nil, all{"", "a", "b", "\x00", "\U0010FFFF"}},
		{"subtraction leaves nothing, optional", `[a-[a]]?b`, all{"b"}, all{"ab"}},
		{"nothing subtracted from a class", `[a-c-[a-[a]]]`, all{"a", "b"}, all{"-"}},

		// Blocks.
		{"block", `\p{IsBasicLatin}+`, all{"aZ~\n"}, all{"é", "\u0080"}},
		{"negated block", `\P{IsBasicLatin}+`, all{"é\u0080🙂"}, all{"a", "\u007f"}},
		{"block with a hyphen", `\p{IsLatin-1Supplement}`, all{"\u0080", "ÿ"}, all{"a", "Ā"}},
		{"block in a class", `[\p{IsGreek}0-9]+`, all{"αω1"}, all{"a", "я"}},
		{"negated block in a class", `[\P{IsGreek}α]+`, all{"aα"}, all{"β"}},
		{"block in two parts", `\p{IsSpecials}`, all{"\uFEFF", "\uFFFC"}, all{"\uFF00", "\uFFEF"}},
		{"block with unassigned characters", `\p{IsGreek}`, all{"\u0378"}, nil},

		// Categories.
		{"category", `\p{L}+`, all{"aÉяאʰ"}, all{"1", "_", " "}},
		{"negated category", `\P{L}+`, all{"1_ "}, all{"a", "я"}},
		{"subcategories", `\p{Lu}\p{Ll}\p{Nd}\p{Pd}\p{Zs}\p{Sc}`, all{"Aa1- €"}, all{"aA1- €"}},
		{"category in a class", `[\p{N}\p{P}x]+`, all{"1Ⅳ½_-x"}, all{"a", "+"}},
		{"category in a negated class", `[^\p{L}\s]+`, all{"1_+"}, all{"a", " "}},
		{"negated category in a class", `[\P{L}a]+`, all{"1a"}, all{"b"}},
		{"other characters", `\p{C}+`, all{"\u0007\u00AD\uE000\u0378"}, all{"a", " ", "\u2028", "é"}},
		{"no other characters", `\P{C}+`, all{"a é\u2028🙂"}, all{"\n", "\u00AD", "\uE000", "\u0378"}},
		{"unassigned", `\p{Cn}`, all{"\u0378"}, all{"a", "\u00AD", "\uE000", "\u0007"}},
		{"assigned", `\P{Cn}`, all{"a", "\u00AD", "\uE000"}, all{"\u0378"}},
		{"control characters", `\p{Cc}\p{Cf}\p{Co}`, all{"\u0007\u00AD\uE000"}, nil},

		// Multi-character escapes.
		{`\d`, `\d+`, all{"09", "٣", "९"}, all{"a", "½", "Ⅳ"}},
		{`\D`, `\D+`, all{"a½ "}, all{"0", "٣"}},
		{`\w`, `\w+`, all{"aZ0", "é", "a\u0301", "+$^", "½"}, all{"_", "-", ".", " ", "\n", "\u0378"}},
		{`\W`, `\W+`, all{"_-. ", "\u0378"}, all{"a", "0", "+", "é"}},
		{`\s`, `\s+`, all{" \t\n\r"}, all{"\f", "\v", "\u00A0", "a"}},
		{`\S`, `\S+`, all{"a\f\u00A0"}, all{" ", "\t", "\n", "\r"}},
		{`\i`, `\i`, all{"a", "Z", "_", ":", "é", "中", "א"}, all{"0", "-", ".", "\u0301", "·", " ", "×"}},
		{`\I`, `\I`, all{"0", "-", " "}, all{"a", "_", ":"}},
		{`\c`, `\c+`, all{"a0-._:", "é\u0301·", "٣"}, all{" ", "/", "+", "×", "\u037E"}},
		{`\C`, `\C`, all{" ", "/", "×"}, all{"a", "0", "-"}},
		{"XML name", `\i\c*`, all{"xs:a-1"}, all{"1a", "-a", ""}},
		{"XML name without a colon", `[\i-[:]][\c-[:]]*`, all{"a-1"}, all{"a:b", ":a"}},
		{"escapes in a class", `[\d\s,]+`, all{"1, 2"}, all{"a"}},
		{"negated escape in a class", `[\D1]+`, all{"a1"}, all{"2"}},
		{"negated escape in a negated class", `[^\D]+`, all{"12"}, all{"a"}},
		{"opposite escapes", `[\s\S]+`, all{"a \n🙂"}, all{""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			re, err := xsd2re2.Compile(tt.pattern)
			if err != nil {
				t.Fatalf("Compile(%q): %v", tt.pattern, err)
			}
			for _, s := range tt.match {
				if !re.MatchString(s) {
					t.Errorf("%q does not match %q; translation %s", tt.pattern, s, re)
				}
			}
			for _, s := range tt.reject {
				if re.MatchString(s) {
					t.Errorf("%q matches %q; translation %s", tt.pattern, s, re)
				}
			}
		})
	}
}

// TestRepeatCounts checks counts around each limit that a repeat has.
func TestRepeatCounts(t *testing.T) {
	const unlimited = -1
	for _, tt := range []struct {
		pattern     string
		unit        string
		least, most int
	}{
		{`a{1000}`, "a", 1000, 1000},
		{`a{1001}`, "a", 1001, 1001},
		{`a{2500}`, "a", 2500, 2500},
		{`a{0,1001}`, "a", 0, 1001},
		{`a{0,4096}`, "a", 0, 4096},
		{`a{999,1001}`, "a", 999, 1001},
		{`a{1500,3200}`, "a", 1500, 3200},
		{`a{1000,}`, "a", 1000, unlimited},
		{`a{2001,}`, "a", 2001, unlimited},
		{`.{1,16383}`, "é", 1, 16383},
		{`[ab]{1,2000}`, "b", 1, 2000},
		{`(ab|c){1200}`, "ab", 1200, 1200},
		// RE2 limits the product of nested counts, too.
		{`(a{10}){101}`, "a", 1010, 1010},
		{`((a{10}){10}){11}`, "a", 1100, 1100},
		{`(a{0,40}){0,50}`, "a", 0, 2000},
		{`(a{600}){2}`, "a", 1200, 1200},
		{`(a{1200}){3}`, "a", 3600, 3600},
		{`(a{2}){600,}`, "aa", 600, unlimited},
	} {
		re, err := xsd2re2.Compile(tt.pattern)
		if err != nil {
			t.Errorf("Compile(%q): %v", tt.pattern, err)
			continue
		}
		counts := map[int]bool{tt.least: true, tt.least - 1: false}
		if tt.most == unlimited {
			counts[tt.least+1500] = true
		} else {
			counts[tt.most] = true
			counts[(tt.least+tt.most)/2] = true
			counts[tt.most+1] = false
		}
		for n, want := range counts {
			if n >= 0 && re.MatchString(strings.Repeat(tt.unit, n)) != want {
				t.Errorf("%q: match of %d times %q is %v, want %v", tt.pattern, n, tt.unit, !want, want)
			}
		}
	}
}

func TestInvalid(t *testing.T) {
	for _, pattern := range []string{
		`(`, `(a`, `)`, `a)`, `(a))`,
		`[`, `[a`, `[]`, `[^]`, `]`, `a]`, `[]a]`, `[[a]`, `[a[b]`, `[[:alpha:]]`, `[-[a]]`,
		`[a-z-[a]b]`, `[a-z-[a]`, `[a-z-[]]`,
		`[z-a]`, `[a-c-e]`, `[a-\d]`, `[\d-z]`, `[a-\`,
		`*`, `+a`, `a|?`, `(*a)`, `a**`, `a+?`, `a??`, `a{2}{3}`,
		`{`, `}`, `{2}`, `a{`, `a{}`, `a{x}`, `a{2`, `a{2,`, `a{,2}`, `a{1,2,3}`, `a{-1}`, `a{3,2}`,
		`\`, `a\`, `\/`, `\$`, `\_`, `\a`, `\b`, `\A`, `\z`, `\1`, `\x41`, `\u0041`, `\Qa\E`, `\é`, `[\/]`,
		`\p`, `\pL`, `\p{`, `\p{L`, `\p{}`, `\p{^L}`, `\p{Cs}`, `\p{Greek}`, `\p{Any}`, `\p{l}`, `\p{LC}`,
		`\p{Is}`, `\p{IsNoBlock}`, `\p{IsHighSurrogates}`, `\p{isGreek}`,
		`(?:a)`, `(?i)a`, `(?P<n>a)`,
	} {
		if re, err := xsd2re2.Compile(pattern); err == nil {
			t.Errorf("Compile(%q) = %s, want an error", pattern, re)
		}
	}
}

// TestTooLarge has patterns that are valid, but beyond the limits of RE2. The
// error has to come before the translation uses much time or memory.
func TestTooLarge(t *testing.T) {
	for name, pattern := range map[string]string{
		"repeat":               `.{1,10000000}`,
		"huge number":          `a{99999999999999999999999999}`,
		"nested repeats":       `((((a{1000}){1000}){1000}){1000}){1000}`,
		"repeated empty group": `((((){1000}){1000}){1000}){1000}`,
		"repeated classes":     `(` + strings.Repeat(`\i`, 1000) + `a{501}){2000}`,
		"sequence of repeats":  strings.Repeat(`a{1000000}`, 5),
		"nesting":              strings.Repeat("(", 1_000_000) + strings.Repeat(")", 1_000_000),
		"nested quantifiers":   strings.Repeat("(a", 900) + strings.Repeat(")*", 900),
		"nested subtractions":  strings.Repeat("[a-", 1_000_000),
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, err := xsd2re2.Compile(pattern)
			if err == nil {
				t.Fatal("Compile() accepts the pattern")
			}
			if len(err.Error()) > 200 {
				t.Errorf("the error message has %d bytes", len(err.Error()))
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("Compile() took %v", took)
			}
		})
	}
}

func FuzzCompile(f *testing.F) {
	for _, seed := range []string{`^(a|[b-d-[c]])*$`, `\p{IsGreek}\P{Lu}\i\C[^\w.]`, `(a{40}){2,3000}`, `[\`, "\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, pattern string) {
		if len(pattern) < 100 {
			_, _ = xsd2re2.Compile(pattern)
		}
	})
}
