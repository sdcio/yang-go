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
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// revisionOf returns the revision that the prefix x has in module m.
func revisionOf(schema *yang.Schema) string { return schema.Module("m").ResolvePrefix("x").Revision() }

const (
	importOf2020 = `import n { prefix x; revision-date 2020-01-01; } `
	missing      = "m.yang missing_import import 2:8"
	mismatch     = "m.yang import_revision_mismatch import 2:8"
)

func TestImportOfMissingRevision(t *testing.T) {
	for name, tt := range map[string]struct {
		set  *fileSet
		want string
	}{
		"listed":           {newSet().importOnly("n.yang", typed("n", "1.1", "2021-01-01", "")), "2021-01-01"},
		"listed and older": {newSet().importOnly("n.yang", typed("n", "1.1", "2019-01-01", "")), "2019-01-01"},
		"newest listed": {newSet().
			importOnly("n1.yang", typed("n", "1.1", "2019-01-01", "")).
			importOnly("n3.yang", typed("n", "1.1", "2022-01-01", "")).
			importOnly("n2.yang", typed("n", "1.1", "2021-01-01", "")), "2022-01-01"},
		"without a revision": {newSet().importOnly("n.yang", module("n", "1.1", `typedef t { type string; }`)), ""},
		"found": {newSet().
			unlisted("lib/n@2019-01-01.yang", typed("n", "1.1", "2019-01-01", "")).
			unlisted("lib/n@2021-01-01.yang", typed("n", "1.1", "2021-01-01", "")).search("lib"), "2021-01-01"},
		"found by content": {newSet().unlisted("lib/other.yang", typed("n", "1.1", "2021-01-01", "")).search("lib"), "2021-01-01"},
		// As for an import without a revision.
		"listed before a newer one that is found": {newSet().
			importOnly("n.yang", typed("n", "1.1", "2019-01-01", "")).
			unlisted("lib/n@2021-01-01.yang", typed("n", "1.1", "2021-01-01", "")).search("lib"), "2019-01-01"},
		"found before one that is never implemented": {newSet().
			unlisted("lib/n@2019-01-01.yang", typed("n", "1.1", "2019-01-01", "")).search("lib").
			neverImplement("n@2021-01-01.yang", typed("n", "1.1", "2021-01-01", "")), "2019-01-01"},
		"never implemented": {newSet().neverImplement("n.yang", typed("n", "1.1", "2021-01-01", "")), "2021-01-01"},
		"a broken file with the revision in its name": {newSet().
			unlisted("lib/n@2020-01-01.yang", `module n { broken`).
			unlisted("lib/n@2021-01-01.yang", typed("n", "1.1", "2021-01-01", "")).search("lib"), "2021-01-01"},
	} {
		t.Run(name, func(t *testing.T) {
			tt.set.implement("m.yang", module("m", "1.1", importOf2020+`leaf a { type x:t; }`))
			strict := missing
			if strings.Contains(name, "broken") {
				strict = "lib/n@2020-01-01.yang syntax_error module 1:10"
			}
			schema, diags := tt.set.compile(yang.PolicyTolerant)
			if schema == nil || len(diags) != 1 || located(diags[0]) != mismatch || diags[0].Severity != yang.SeverityWarning {
				t.Fatalf("Tolerant: diagnostics = %+v, want one warning", diags)
			}
			if got := revisionOf(schema); got != tt.want {
				t.Errorf("revision = %q, want %q", got, tt.want)
			}
			used := tt.want
			if used == "" {
				used = "a file without a revision"
			}
			for _, part := range []string{"2020-01-01", used} {
				if !strings.Contains(diags[0].Message, part) {
					t.Errorf("message = %q, want it to name %s", diags[0].Message, part)
				}
			}
			if len(diags[0].Related) != 1 {
				t.Errorf("Related = %+v, want the module that is used", diags[0].Related)
			}
			schema, diags = tt.set.compile(yang.PolicyStrict)
			if schema != nil || len(diags) == 0 || strict == missing && (len(diags) != 1 || located(diags[0]) != missing) {
				t.Errorf("Strict: diagnostics = %+v, want %s", diags, strict)
			}
		})
	}
}

func TestImportUsesTheGivenRevision(t *testing.T) {
	const old, latest = "2020-01-01", "2021-01-01"
	for name, set := range map[string]*fileSet{
		"both listed": newSet().importOnly("n1.yang", typed("n", "1.1", old, "")).importOnly("n2.yang", typed("n", "1.1", latest, "")),
		"both found": newSet().unlisted("lib/n1.yang", typed("n", "1.1", old, "")).
			unlisted("lib/n@2021-01-01.yang", typed("n", "1.1", latest, "")).search("lib"),
		"the newer one is listed": newSet().importOnly("n.yang", typed("n", "1.1", latest, "")).
			unlisted("lib/n.yang", typed("n", "1.1", old, "")).search("lib"),
		"only by content": newSet().importOnly("n.yang", typed("n", "1.1", latest, "")).
			unlisted("lib/other.yang", typed("n", "1.1", old, "")).search("lib"),
	} {
		t.Run(name, func(t *testing.T) {
			set.implement("m.yang", module("m", "1.1", importOf2020+`leaf a { type x:t; }`))
			if got := revisionOf(set.mustCompile(t)); got != old {
				t.Errorf("revision = %q, want the one that the import gives", got)
			}
		})
	}
}

func TestImportWithoutAnyRevision(t *testing.T) {
	newSet().implement("m.yang", module("m", "1.1", importOf2020)).checkErrors(t, missing)
	newSet().implement("m.yang", module("m", "1.1", importOf2020)).
		unlisted("lib/o.yang", module("o", "1.1", ``)).search("lib").checkErrors(t, missing)
}

// A file in YANG 1.0 imports one revision of a module. An import whose revision
// is missing gets the one that another import gives, as if it had none itself.
func TestMissingRevisionBesideOtherImports(t *testing.T) {
	const absent = `import n { prefix y; revision-date 2018-01-01; } `
	n := func(revision string) string { return typed("n", "1", revision, "") }
	both := func() *fileSet {
		return newSet().importOnly("n1.yang", n("2020-01-01")).importOnly("n2.yang", n("2021-01-01"))
	}
	for name, tt := range map[string]struct {
		version, imports string
		x, y             string
		at               string
	}{
		"given revision first": {"1", importOf2020 + absent, "2020-01-01", "2020-01-01", "2:57"},
		"given revision last":  {"1", absent + importOf2020, "2020-01-01", "2020-01-01", "2:8"},
		"none given":           {"1", `import n { prefix x; } ` + absent, "2021-01-01", "2021-01-01", "2:31"},
		"YANG 1.1":             {"1.1", importOf2020 + absent, "2020-01-01", "2021-01-01", "2:57"},
	} {
		t.Run(name, func(t *testing.T) {
			set := both().implement("m.yang", module("m", tt.version, tt.imports+`leaf a { type x:t; } leaf b { type y:t; }`))
			schema := set.checkBoth(t, []string{"m.yang missing_import import " + tt.at}, []string{"m.yang import_revision_mismatch import " + tt.at}, true)
			m := schema.Module("m")
			if x, y := m.ResolvePrefix("x").Revision(), m.ResolvePrefix("y").Revision(); x != tt.x || y != tt.y {
				t.Errorf("revisions = %s and %s, want %s and %s", x, y, tt.x, tt.y)
			}
		})
	}
	// Such an import may lead to a module in YANG 1.1, like one without a revision.
	newSet().implement("m.yang", module("m", "1", importOf2020+`leaf a { type x:t; }`)).importOnly("n.yang", typed("n", "1.1", "2021-01-01", "")).
		checkBoth(t, []string{missing}, []string{mismatch}, true)
}

// The revision that is used is promoted, and what it imports is found.
func TestPromotionOfAnotherRevision(t *testing.T) {
	n := func(revision, leaf string) string {
		return module("n", "1.1", `import o { prefix o; } revision `+revision+`; container top { leaf `+leaf+` { type o:t; } }`)
	}
	for name, reference := range map[string]string{
		"augment":   `augment /x:top { leaf a { type string; } }`,
		"path":      `leaf a { type leafref { path "/x:top/x:new"; } }`,
		"deviation": `deviation /x:top/x:new { deviate add { units u; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			newSet().
				implement("m.yang", module("m", "1.1", importOf2020+reference)).
				implement("k.yang", module("k", "1.1", ``)).
				unlisted("lib/n@2019-01-01.yang", n("2019-01-01", "old")).
				unlisted("lib/n@2021-01-01.yang", n("2021-01-01", "new")).
				unlisted("lib/o.yang", typed("o", "1.1", "2020-01-01", "")).
				search("lib").
				inEveryOrder(func(set *fileSet) {
					schema := set.checkBoth(t, []string{missing}, []string{mismatch}, true)
					if got := implemented(schema); got != "k m n" {
						t.Errorf("implemented modules = %q, want k m n", got)
					}
					mustFind(t, schema, "/n:top/new")
				})
		})
	}
	// A module that is listed as import-only stays so.
	set := newSet().
		implement("m.yang", module("m", "1.1", importOf2020+`leaf a { type leafref { path "/x:top/x:new"; } }`)).
		importOnly("n.yang", module("n", "1.1", `revision 2021-01-01; container top { leaf new { type string; } }`)).search("lib")
	schema, diags := set.compile(yang.PolicyTolerant)
	if schema == nil || implemented(schema) != "m" {
		t.Errorf("diagnostics = %+v, want a schema in which only m is implemented", diags)
	}
}

// If the caller makes the warning an error, names in the other revision are not
// reported as well.
func TestRaisedImportRevisionMismatch(t *testing.T) {
	const code = yang.CodeImportRevisionMismatch
	_, diags := newSet().
		implement("m.yang", module("m", "1.1", importOf2020+`leaf a { type x:gone; }`)).
		importOnly("n.yang", typed("n", "1.1", "2021-01-01", "")).
		compileWith(yang.CompilePolicy{Mode: yang.PolicyTolerant, Overrides: map[yang.DiagnosticCode]yang.RuleAction{code: yang.RuleForceError}})
	var got []string
	for _, d := range diags {
		got = append(got, located(d))
	}
	if !slices.Equal(got, []string{mismatch}) {
		t.Errorf("findings = %q, want only the import", got)
	}
}
