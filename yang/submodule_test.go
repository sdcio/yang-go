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
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

func TestSubmoduleNodesJoinTheModule(t *testing.T) {
	for _, version := range bothVersions {
		schema := newSet().
			implement("m.yang", module("m", version, `include s; include r; container a { leaf x { type string; } }`)).
			unlisted("s.yang", submodule("s", version, `container b { leaf y { type string; } }`)).
			unlisted("r.yang", submodule("r", version, `choice c { leaf z { type string; } }`)).
			mustCompile(t)
		m := schema.Module("m")
		if got := names(m.SchemaChildren()); got != "a b c" || names(schema.SchemaChildren()) != got {
			t.Errorf("SchemaChildren() = %q, want the nodes of the module and then of each submodule", got)
		}
		y := mustFind(t, schema, "/m:b/y")
		if y.Module() != m || y.Namespace() != "urn:m" || y.QualifiedName() != "m:y" {
			t.Errorf("y is %s in %q, want m:y in urn:m", y.QualifiedName(), y.Namespace())
		}
		if loc := y.Location(); loc.File != "s.yang" || loc.Module != "m" || loc.Line != 2 {
			t.Errorf("Location() = %+v, want line 2 of s.yang in module m", loc)
		}
		if modules := slices.Collect(schema.Modules()); len(modules) != 1 {
			t.Errorf("Modules() has %d entries, want only m", len(modules))
		}
	}
}

func TestDuplicateNameAcrossSubmodules(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `include s; container a;`)).
		unlisted("s.yang", submodule("s", "1.1", `leaf a { type string; }`)).
		checkErrors(t, "s.yang duplicate_child_name leaf 2:1")
}

func TestImportOnlySubmoduleAddsNoNodes(t *testing.T) {
	schema := newSet().
		importOnly("m.yang", module("m", "1.1", `include s; container a;`)).
		unlisted("s.yang", submodule("s", "1.1", `container b; typedef t { type string; }`)).
		implement("n.yang", module("n", "1.1", `import m { prefix x; } leaf c { type x:t; }`)).
		mustCompile(t)
	if got := qualifiedNames(slices.Collect(schema.SchemaChildren())); got != "n:c" {
		t.Errorf("SchemaChildren() = %q, want only n:c", got)
	}
	if got := names(schema.Module("m").SchemaChildren()); got != "" {
		t.Errorf("m has nodes %q", got)
	}
}

// Every file has its own prefixes, for its module as well as for its imports.
func TestPrefixesResolvePerSubmodule(t *testing.T) {
	set := func(moduleBody, submoduleBody string) *fileSet {
		return newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } include s; typedef tm { type string; } `+moduleBody)).
			unlisted("s.yang", submodule("s", "1.1", `import o { prefix x; } typedef ts { type string; } `+submoduleBody)).
			importOnly("n.yang", module("n", "1.1", `typedef tn { type string; }`)).
			importOnly("o.yang", module("o", "1.1", `typedef to { type string; }`))
	}
	schema := set(`leaf a { type x:tn; } leaf b { type m:ts; } leaf c { type ts; }`,
		`leaf d { type x:to; } leaf e { type own:tm; } leaf f { type tm; } leaf g { type own:ts; }
list l { key "own:k k2"; unique "own:c/own:u"; leaf k { type string; } leaf k2 { type string; } container c { leaf u { type string; } } }`).
		mustCompile(t)
	list := mustFindSchema[*yang.List](t, schema, "/m:l")
	if got := names(list.Keys()); got != "k k2" {
		t.Errorf("Keys() = %q, want k k2", got)
	}
	if got := schema.Module("m").ResolvePrefix("x"); got != schema.Module("n") {
		t.Errorf("ResolvePrefix(x) = %+v, want n, which the module itself imports", got)
	}
	if got := schema.Module("m").ResolvePrefix("own"); got != nil {
		t.Errorf("ResolvePrefix(own) = %+v, want nil, because only the submodule declares it", got)
	}

	set("\nleaf a { type x:to; } leaf b { type own:ts; }", "\nleaf d { type x:tn; } list l { key m:k; leaf k { type string; } }").
		checkErrors(t,
			"m.yang unknown_type type 3:15",
			"m.yang syntax_error type 3:37",
			"s.yang unknown_type type 3:15",
			"s.yang syntax_error key 3:36")
}

func TestTypedefOfUnreachableScope(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `include s; leaf a { type inner; }`)).
		unlisted("s.yang", submodule("s", "1.1", `container c { typedef inner { type string; } leaf b { type inner; } }`)).
		checkErrors(t, "m.yang unknown_type type 2:26")
}

func TestSubmoduleIsFoundByName(t *testing.T) {
	const stamp = "revision %; container c%;"
	text := func(name, version, revision string) string {
		return submodule(name, version, strings.ReplaceAll(stamp, "%", revision))
	}
	for _, tt := range []struct {
		name    string
		include string
		files   map[string]string
		want    string // file of the submodule
	}{
		{"file name with a revision", `include s;`, map[string]string{"s@2020-01-01.yang": text("s", "1.1", "2020-01-01")}, "s@2020-01-01.yang"},
		{"other directory", `include s;`, map[string]string{"a/b/s.yang": text("s", "1.1", "2020-01-01")}, "a/b/s.yang"},
		{"unrelated file name", `include s;`, map[string]string{"x.yang": "// about s\n" + text("s", "1.1", "2020-01-01"), "y.yang": "not YANG {"}, "x.yang"},
		{"misleading file name", `include s;`, map[string]string{"s.yang": text("r", "1.1", "2020-01-01"), "r.yang": text("s", "1.1", "2020-01-01")}, "r.yang"},
		{"newest revision", `include s;`, map[string]string{
			"s@2020-01-01.yang": text("s", "1.1", "2020-01-01"), "s@2022-01-01.yang": text("s", "1.1", "2022-01-01"), "s@2021-01-01.yang": text("s", "1.1", "2021-01-01"),
		}, "s@2022-01-01.yang"},
		{"given revision", `include s { revision-date 2020-01-01; }`, map[string]string{
			"s@2020-01-01.yang": text("s", "1.1", "2020-01-01"), "s@2022-01-01.yang": text("s", "1.1", "2022-01-01"),
		}, "s@2020-01-01.yang"},
		{"copy in the same directory", `include s;`, map[string]string{
			"a/s.yang": text("s", "1.1", "2020-01-01"), "models/s.yang": text("s", "1.1", "2020-01-01"),
		}, "models/s.yang"},
		{"same name in another module", `include s;`, map[string]string{
			"a/s.yang": strings.Replace(text("s", "1.1", "2022-01-01"), "belongs-to m", "belongs-to n", 1), "b/s.yang": text("s", "1.1", "2020-01-01"),
		}, "b/s.yang"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			set := newSet().implement("models/m.yang", module("m", "1.1", tt.include))
			for path, text := range tt.files {
				set.unlisted(path, text)
			}
			nodes := slices.Collect(set.mustCompile(t).SchemaChildren())
			if len(nodes) != 1 || nodes[0].Location().File != tt.want {
				t.Errorf("nodes = %v, want one from %s", nodes, tt.want)
			}
		})
	}
}

// A submodule may be listed as well. The listed file then takes precedence.
func TestListedSubmodule(t *testing.T) {
	schema := newSet().
		importOnly("old/s.yang", submodule("s", "1.1", `revision 2020-01-01; container listed;`)).
		implement("m.yang", module("m", "1.1", `include s;`)).
		unlisted("s.yang", submodule("s", "1.1", `revision 2022-01-01; container unlisted;`)).
		mustCompile(t)
	if got := names(schema.SchemaChildren()); got != "listed" {
		t.Errorf("SchemaChildren() = %q, want the listed submodule", got)
	}
}

// Another revision of a submodule that the module includes is not an orphan.
func TestListedSubmoduleRevisions(t *testing.T) {
	for include, want := range map[string]string{
		`include s;`: "new",
		`include s { revision-date 2020-01-01; }`: "old",
		`include s { revision-date 2022-01-01; }`: "unlisted",
	} {
		schema := newSet().
			implement("m.yang", module("m", "1.1", include)).
			implement("s1.yang", submodule("s", "1.1", `revision 2020-01-01; container old;`)).
			implement("s2.yang", submodule("s", "1.1", `revision 2021-01-01; container new;`)).
			unlisted("s.yang", submodule("s", "1.1", `revision 2022-01-01; container unlisted;`)).
			mustCompile(t)
		if got := names(schema.SchemaChildren()); got != want {
			t.Errorf("%s: SchemaChildren() = %q, want %q", include, got, want)
		}
	}
}

func TestMissingSubmodule(t *testing.T) {
	part := submodule("s", "1.1", `revision 2020-01-01;`)
	for _, tt := range []struct {
		name string
		set  *fileSet
		want []string
	}{
		{"absent", newSet().implement("m.yang", module("m", "1.1", `include s;`)),
			[]string{"m.yang missing_import include 2:9"}},
		{"submodule of another module", newSet().implement("n.yang", module("n", "1.1", `include s;`)).unlisted("s.yang", part),
			[]string{"n.yang missing_import include 2:9"}},
		{"module", newSet().implement("m.yang", module("m", "1.1", `include s;`)).unlisted("s.yang", module("s", "1.1", ``)),
			[]string{"m.yang missing_import include 2:9"}},
		{"its own module", newSet().implement("m.yang", module("m", "1.1", `include s;`)).unlisted("s.yang", submodule("s", "1.1", `include m;`)),
			[]string{"s.yang missing_import include 2:9"}},
		{"names that it may define", newSet().implement("m.yang", module("m", "1.1", `include s; leaf a { type t; } choice c { default d; case e; }`)).
			implement("n.yang", module("n", "1.1", `import m { prefix m; } leaf a { type m:t; }`)),
			[]string{"m.yang missing_import include 2:9"}},
		{"included from several files", newSet().implement("m.yang", module("m", "1.1", `include r; include s;`)).
			unlisted("r.yang", submodule("r", "1.1", `include s;`)),
			[]string{"m.yang missing_import include 2:20"}},
		{"with errors", newSet().implement("m.yang", module("m", "1.1", `include s; leaf a { type t; }`)).unlisted("s.yang", submodule("s", "1.1", `typedef t;`)),
			[]string{"s.yang syntax_error typedef 2:1"}},
		{"unreadable text", newSet().implement("m.yang", module("m", "1.1", `include s; leaf a { type t; }`)).unlisted("s.yang", `submodule s {`),
			[]string{"s.yang syntax_error submodule 1:14"}},
		{"listed with errors", newSet().implement("s.yang", submodule("s", "1.1", `leaf b;`)).implement("m.yang", module("m", "1.1", `include s;`)),
			[]string{"s.yang syntax_error leaf 2:1"}},
		{"listed with unreadable text", newSet().implement("s.yang", `submodule s {`).implement("m.yang", module("m", "1.1", `include s;`)),
			[]string{"s.yang syntax_error submodule 1:14"}},
		{"text that names no submodule", newSet().implement("m.yang", module("m", "1.1", `include s;`)).unlisted("s.yang", `not YANG {`),
			[]string{"s.yang syntax_error not 1:11"}},
		{"unreadable text in a file with another name", newSet().implement("m.yang", module("m", "1.1", `include s;`)).unlisted("x.yang", `submodule s {`),
			[]string{"x.yang syntax_error submodule 1:14"}},
	} {
		t.Run(tt.name, func(t *testing.T) { tt.set.checkErrors(t, tt.want...) })
	}
}

// revisions returns a set with module m, whose includes are given, and with two
// revisions of its submodule s. The later parts are listed first if reversed.
func revisions(version string, includes []string, parts map[string]string, reversed bool) *fileSet {
	set := newSet().implement("m.yang", module("m", version, strings.Join(includes, " ")))
	files := [][2]string{
		{"s1.yang", submodule("s", version, `revision 2020-01-01; container old;`)},
		{"s2.yang", submodule("s", version, `revision 2021-01-01; container new;`)},
	}
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		files = append(files, [2]string{name + ".yang", submodule(name, version, parts[name])})
	}
	if reversed {
		slices.Reverse(files)
	}
	for _, file := range files {
		set.implement(file[0], file[1])
	}
	return set
}

// An explicit revision decides for all includes of the submodule, wherever it
// is. Neither the order of the includes nor that of the files matters.
func TestIncludeRevisions(t *testing.T) {
	const dated = `include s { revision-date 2020-01-01; }`
	for _, tt := range []struct {
		name     string
		versions []string
		includes []string
		parts    map[string]string
		want     string // node of the revision that is used
	}{
		{"no explicit revision", bothVersions, []string{`include r;`, `include s;`}, map[string]string{"r": `include s;`}, "new"},
		{"explicit in the module", bothVersions, []string{`include r;`, dated}, map[string]string{"r": `include s;`}, "old"},
		{"explicit in a submodule", bothVersions, []string{`include r;`, `include s;`}, map[string]string{"r": dated}, "old"},
		{"both in the module", bothVersions, []string{`include s;`, dated}, nil, "old"},
		{"explicit twice", bothVersions, []string{`include r;`, dated}, map[string]string{"r": dated}, "old"},
		{"only in submodules", []string{"1"}, []string{`include q;`, `include r;`}, map[string]string{"q": `include s;`, "r": dated}, "old"},
		{"explicit further down", []string{"1"}, []string{`include s;`, `include q;`},
			map[string]string{"q": `include r;`, "r": dated}, "old"},
	} {
		for _, version := range tt.versions {
			for _, reversedIncludes := range []bool{false, true} {
				for _, reversedFiles := range []bool{false, true} {
					includes := slices.Clone(tt.includes)
					if reversedIncludes {
						slices.Reverse(includes)
					}
					schema := revisions(version, includes, tt.parts, reversedFiles).mustCompile(t)
					if got := names(schema.SchemaChildren()); got != tt.want {
						t.Errorf("%s: YANG %s, %q, files reversed = %v: SchemaChildren() = %q, want %q",
							tt.name, version, includes, reversedFiles, got, tt.want)
					}
				}
			}
		}
	}
}

func TestConflictingIncludeRevisions(t *testing.T) {
	const (
		older = `include s { revision-date 2020-01-01; }`
		newer = `include s { revision-date 2021-01-01; }`
	)
	for _, tt := range []struct {
		name     string
		versions []string
		includes []string
		parts    map[string]string
		want     string
	}{
		{"in two submodules", []string{"1"}, []string{`include q;`, `include r;`}, map[string]string{"q": newer, "r": older},
			"r.yang syntax_error include 2:9"},
		{"module against submodule", bothVersions, []string{`include r;`, older}, map[string]string{"r": newer},
			"r.yang syntax_error include 2:9"},
		{"beside one without a revision", []string{"1"}, []string{`include q;`, `include r;`, `include s;`}, map[string]string{"q": newer, "r": older},
			"r.yang syntax_error include 2:9"},
	} {
		for _, version := range tt.versions {
			for _, reversed := range []bool{false, true} {
				includes := slices.Clone(tt.includes)
				if reversed {
					slices.Reverse(includes)
				}
				t.Run(tt.name+" "+version+" "+strings.Join(includes, " "), func(t *testing.T) {
					revisions(version, includes, tt.parts, reversed).checkErrors(t, tt.want)
				})
			}
		}
	}
}

// If the set does not have the revision that an include asks for, the include
// counts as one without a revision.
func TestIncludeRevisionMismatch(t *testing.T) {
	const (
		dated  = `include s { revision-date 2020-01-01; }`
		absent = `include s { revision-date 1999-01-01; }`
		future = `include s { revision-date 2030-01-01; }`
	)
	for _, tt := range []struct {
		name     string
		versions []string
		includes []string
		parts    map[string]string
		used     string // node of the revision that is used
		want     []string
	}{
		{"older than any", bothVersions, []string{absent}, nil, "new", []string{"m.yang 2:9"}},
		{"newer than any", bothVersions, []string{future}, nil, "new", []string{"m.yang 2:9"}},
		{"in a submodule", bothVersions, []string{`include r;`, `include s;`}, map[string]string{"r": absent}, "new", []string{"r.yang 2:9"}},
		{"beside one that exists", bothVersions, []string{`include r;`, dated}, map[string]string{"r": absent}, "old", []string{"r.yang 2:9"}},
		{"beside one that exists in a submodule", []string{"1"}, []string{`include r;`, `include q;`},
			map[string]string{"r": future, "q": dated}, "old", []string{"r.yang 2:9"}},
		{"the same twice", bothVersions, []string{absent, `include r;`}, map[string]string{"r": absent}, "new", nil},
		{"two that do not exist", []string{"1"}, []string{`include q;`, `include r;`}, map[string]string{"q": absent, "r": future},
			"new", []string{"q.yang 2:9", "r.yang 2:9"}},
	} {
		for _, version := range tt.versions {
			for _, reversed := range []bool{false, true} {
				includes := slices.Clone(tt.includes)
				if reversed {
					slices.Reverse(includes)
				}
				t.Run(tt.name+" "+version+" "+strings.Join(includes, " "), func(t *testing.T) {
					set := revisions(version, includes, tt.parts, reversed)
					for mode, severity := range map[yang.PolicyMode]yang.Severity{yang.PolicyStrict: yang.SeverityError, yang.PolicyTolerant: yang.SeverityWarning} {
						schema, diags := set.compile(mode)
						var got []string
						for _, d := range diags {
							if d.Code != yang.CodeIncludeRevisionMismatch || d.Severity != severity {
								t.Errorf("mode %v: diagnostic = %+v", mode, d)
							}
							got = append(got, fmt.Sprintf("%s %d:%d", d.Location.File, d.Location.Line, d.Location.Column))
						}
						slices.Sort(got)
						if tt.want == nil && len(got) != 1 || tt.want != nil && !slices.Equal(got, tt.want) {
							t.Errorf("mode %v: findings = %q, want %q", mode, got, tt.want)
						}
						if (schema != nil) != (mode == yang.PolicyTolerant) {
							t.Fatalf("mode %v: schema = %v", mode, schema != nil)
						}
						if schema != nil && names(schema.SchemaChildren()) != tt.used {
							t.Errorf("SchemaChildren() = %q, want %q", names(schema.SchemaChildren()), tt.used)
						}
					}
				})
			}
		}
	}
}

func TestIncludeRevisionMismatchWithoutRevision(t *testing.T) {
	schema, diags := newSet().implement("m.yang", module("m", "1.1", `include s { revision-date 2020-01-01; }`)).
		unlisted("s.yang", submodule("s", "1.1", `container c;`)).compile(yang.PolicyTolerant)
	if schema == nil || len(diags) != 1 || diags[0].Code != yang.CodeIncludeRevisionMismatch || names(schema.SchemaChildren()) != "c" {
		t.Errorf("schema = %v, diagnostics = %+v, want the submodule and one warning", schema != nil, diags)
	}
}

// What the other revision lacks is reported only if the module is compiled with
// it. Its own errors are reported in any case.
func TestNamesAfterIncludeRevisionMismatch(t *testing.T) {
	const mismatch = yang.CodeIncludeRevisionMismatch
	set := newSet().implement("m.yang", module("m", "1.1", `include s { revision-date 2020-01-01; } leaf a { type t; }`)).
		unlisted("s.yang", submodule("s", "1.1", `revision 2021-01-01; leaf b;`))
	for mode, want := range map[yang.PolicyMode][]yang.DiagnosticCode{
		yang.PolicyStrict:   {mismatch, yang.CodeSyntaxError},
		yang.PolicyTolerant: {mismatch, yang.CodeSyntaxError, yang.CodeUnknownType},
	} {
		_, diags := set.compile(mode)
		var got []yang.DiagnosticCode
		for _, d := range diags {
			got = append(got, d.Code)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("mode %v: codes = %v, want %v", mode, got, want)
		}
	}
}

// The revision of a submodule decides which further includes count.
func TestIncludeRevisionsDependOnEachOther(t *testing.T) {
	const dated = `include %s { revision-date 2020-01-01; }`
	for _, tt := range []struct {
		name     string
		includes []string
		files    map[string]string
		want     string // sorted node names
	}{
		{"include in a revision that is not used", []string{`include s;`, `include q;`, `include r;`}, map[string]string{
			"q.yang":  submodule("q", "1", fmt.Sprintf(dated, "s")),
			"r1.yang": submodule("r", "1", `revision 2020-01-01; container r2020;`),
			"r2.yang": submodule("r", "1", `revision 2021-01-01; container r2021;`),
			"s1.yang": submodule("s", "1", `revision 2020-01-01; container s2020;`),
			"s2.yang": submodule("s", "1", fmt.Sprintf(dated, "r")+` revision 2021-01-01; container s2021;`),
		}, "r2021 s2020"},
		{"include in a revision that another one selects", []string{`include s;`, `include q;`, `include r;`}, map[string]string{
			"q.yang":  submodule("q", "1", fmt.Sprintf(dated, "s")),
			"r1.yang": submodule("r", "1", `revision 2020-01-01; container r2020;`),
			"r2.yang": submodule("r", "1", `revision 2021-01-01; container r2021;`),
			"s1.yang": submodule("s", "1", fmt.Sprintf(dated, "r")+` revision 2020-01-01; container s2020;`),
			"s2.yang": submodule("s", "1", `revision 2021-01-01; container s2021;`),
		}, "r2020 s2020"},
		{"revision that leads to its own replacement", []string{`include s;`, `include q;`}, map[string]string{
			"q.yang":  submodule("q", "1", `container q;`),
			"r.yang":  submodule("r", "1", fmt.Sprintf(dated, "s")+` container r;`),
			"s1.yang": submodule("s", "1", `revision 2020-01-01; container s2020;`),
			"s2.yang": submodule("s", "1", `include r; revision 2021-01-01; container s2021;`),
		}, "q s2020"},
	} {
		for _, reversed := range []bool{false, true} {
			if reversed {
				slices.Reverse(tt.includes)
			}
			set := newSet().implement("m.yang", module("m", "1", strings.Join(tt.includes, " ")))
			for path, text := range tt.files {
				set.unlisted(path, text)
			}
			got := strings.Fields(names(set.mustCompile(t).SchemaChildren()))
			slices.Sort(got)
			if strings.Join(got, " ") != tt.want {
				t.Errorf("%s: %q: SchemaChildren() = %q, want %q", tt.name, tt.includes, got, tt.want)
			}
		}
	}
}

// Copies of one revision are told apart by their paths, not by where they are
// listed or which file includes them.
func TestCopiesOfOneSubmoduleRevision(t *testing.T) {
	files := [][2]string{
		{"b/s.yang", submodule("s", "1", `revision 2020-01-01; container near;`)},
		{"a/s.yang", submodule("s", "1", `revision 2020-01-01; container far;`)},
		{"c/s.yang", submodule("s", "1", `revision 2020-01-01; container last;`)},
	}
	for dir, want := range map[string]string{"b": "near", "x": "far"} {
		for _, include := range []string{`include s; include r;`, `include r; include s;`} {
			for range files {
				files = append(files[1:], files[0])
				set := newSet().
					implement(dir+"/m.yang", module("m", "1", include)).
					unlisted("c/r.yang", submodule("r", "1", `include s;`))
				for _, file := range files {
					set.implement(file[0], file[1])
				}
				if got := names(set.mustCompile(t).SchemaChildren()); got != want {
					t.Errorf("module in %s, %s: SchemaChildren() = %q, want %q", dir, include, got, want)
				}
			}
		}
	}
}

func TestIncludeAcrossVersions(t *testing.T) {
	for _, tt := range []struct{ outer, inner string }{{"1", "1.1"}, {"1.1", "1"}} {
		newSet().
			implement("m.yang", module("m", tt.outer, `include s; leaf a { type t; }`)).
			implement("s.yang", submodule("s", tt.inner, `typedef t { type string; }`)).
			checkErrors(t, "m.yang syntax_error include 2:9")
	}
	newSet().
		implement("m.yang", module("m", "1", `include r;`)).
		unlisted("r.yang", submodule("r", "1", `include s;`)).
		unlisted("s.yang", submodule("s", "1.1", ``)).
		checkErrors(t, "r.yang syntax_error include 2:9")
}

func TestSubmoduleOfSubmodule(t *testing.T) {
	set := func(version string) *fileSet {
		return newSet().
			implement("m.yang", module("m", version, `include r;`)).
			unlisted("r.yang", submodule("r", version, `include s; container a;`)).
			unlisted("s.yang", submodule("s", version, `container b;`))
	}
	if got := names(set("1").mustCompile(t).SchemaChildren()); got != "a b" {
		t.Errorf("SchemaChildren() = %q, want a b", got)
	}
	// In YANG 1.1 a module includes all its submodules itself.
	schema := set("1.1").check(t, yang.SeverityWarning, "s.yang orphan_submodule submodule 1:1")
	if got := names(schema.SchemaChildren()); got != "a" {
		t.Errorf("SchemaChildren() = %q, want a without the skipped submodule", got)
	}
}

func TestOrphanSubmodule(t *testing.T) {
	for name, m := range map[string]string{
		"absent module":       module("n", "1.1", `container a;`),
		"module without it":   module("m", "1.1", `container a;`),
		"module with others":  module("m", "1.1", `include r; container a;`),
		"module with imports": module("m", "1.1", `import o { prefix o; } container a;`),
	} {
		t.Run(name, func(t *testing.T) {
			schema := newSet().
				implement("s.yang", submodule("s", "1.1", `container b;`)).
				implement("m.yang", m).
				unlisted("r.yang", submodule("r", "1.1", ``)).
				unlisted("unused.yang", submodule("unused", "1.1", ``)).
				importOnly("o.yang", module("o", "1.1", ``)).
				check(t, yang.SeverityWarning, "s.yang orphan_submodule submodule 1:1")
			if got := names(schema.SchemaChildren()); got != "a" {
				t.Errorf("SchemaChildren() = %q, want a", got)
			}
		})
	}
	t.Run("location", func(t *testing.T) {
		_, diags := newSet().implement("s.yang", submodule("s", "1.1", ``)).compile(yang.PolicyStrict)
		if len(diags) != 1 || diags[0].Location.Module != "m" {
			t.Errorf("diagnostics = %+v, want one in module m", diags)
		}
	})
	t.Run("module with errors", func(t *testing.T) {
		newSet().
			implement("s.yang", submodule("s", "1.1", ``)).
			implement("m.yang", module("m", "1.1", `include s; leaf a;`)).
			checkErrors(t, "m.yang syntax_error leaf 2:12")
	})
	t.Run("unreadable submodule", func(t *testing.T) {
		// In YANG 1.0, r could be the file that includes s.
		for version, want := range map[string][]string{
			"1":   {"r.yang syntax_error submodule 1:14"},
			"1.1": {"r.yang syntax_error submodule 1:14", "s.yang orphan_submodule submodule 1:1"},
		} {
			set := newSet().
				implement("s.yang", submodule("s", version, ``)).
				implement("m.yang", module("m", version, `include r;`)).
				unlisted("r.yang", `submodule r {`)
			_, diags := set.compile(yang.PolicyStrict)
			var got []string
			for _, d := range diags {
				got = append(got, located(d))
			}
			if !slices.Equal(got, want) {
				t.Errorf("YANG %s: findings = %q, want %q", version, got, want)
			}
		}
	})
}

func TestSubmoduleCircularInclude(t *testing.T) {
	set := newSet().
		implement("m.yang", module("m", "1", `include r; include s; include q;`)).
		unlisted("r.yang", submodule("r", "1", `include s; container a { leaf x { type ts; } }`)).
		unlisted("s.yang", submodule("s", "1", `include q; typedef ts { type string; } container b;`)).
		unlisted("q.yang", submodule("q", "1", `include r; include q; container c;`))
	schema := set.check(t, yang.SeverityWarning,
		"q.yang submodule_circular_include include 2:9",
		"q.yang submodule_circular_include include 2:20")
	if got := names(schema.SchemaChildren()); got != "a b c" {
		t.Errorf("SchemaChildren() = %q, want each submodule once", got)
	}
	_, diags := set.compile(yang.PolicyTolerant)
	var related []string
	for _, loc := range diags[0].Related {
		related = append(related, loc.File)
	}
	if got := strings.Join(related, " "); got != "r.yang s.yang" || len(diags[1].Related) != 0 {
		t.Errorf("related files = %q, want the other includes of the circle", got)
	}
}

// YANG 1.1 forbids circular imports only.
func TestCircularIncludeInYang11(t *testing.T) {
	const (
		r = `include s; container a { leaf x { type ts; } leaf y { type own:tq; } }`
		s = `include q; typedef ts { type tq; } container b { leaf x { type tr; } }`
		q = `include r; typedef tq { type string; } container c { leaf x { type tm; } }`
	)
	for _, tt := range []struct {
		name, includes, r, s, q string
		want                    string
	}{
		{"circle of three", `include r; include s; include q;`, r, s, q, "d a b c"},
		{"another start", `include q; include r; include s;`, r, s, q, "d c a b"},
		{"itself", `include r; include s; include q;`, `include r; ` + r, s, q, "d a b c"},
		{"circle of two and shared", `include s; include q; include r;`, `include q; ` + r, `include r; ` + s, `include s; ` + q, "d b c a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schema := newSet().
				implement("m.yang", module("m", "1.1", tt.includes+` typedef tm { type string; } container d { leaf x { type ts; } }`)).
				unlisted("r.yang", submodule("r", "1.1", tt.r+` typedef tr { type string; }`)).
				unlisted("s.yang", submodule("s", "1.1", tt.s)).
				unlisted("q.yang", submodule("q", "1.1", tt.q)).
				mustCompile(t)
			if got := names(schema.SchemaChildren()); got != tt.want {
				t.Errorf("SchemaChildren() = %q, want %q", got, tt.want)
			}
			if got := names(schema.Module("m").DataChildren()); got != tt.want {
				t.Errorf("DataChildren() of m = %q, want %q", got, tt.want)
			}
			mustFind(t, schema, "/m:a/y")
		})
	}

	circle := func(moduleBody, submoduleBody string) *fileSet {
		return newSet().
			implement("m.yang", module("m", "1.1", `include r; include s; `+moduleBody)).
			unlisted("r.yang", submodule("r", "1.1", `include s;`)).
			unlisted("s.yang", submodule("s", "1.1", submoduleBody))
	}
	t.Run("errors are found once", func(t *testing.T) {
		circle(`leaf a { type string; }`, `include r; leaf a { type string; } leaf b { type unknown; }`).
			checkErrors(t, "s.yang unknown_type type 2:50", "s.yang duplicate_child_name leaf 2:12")
	})
	t.Run("circular imports", func(t *testing.T) {
		circle(``, `import n { prefix x; } include r;`).
			importOnly("n.yang", module("n", "1.1", `import m { prefix x; }`)).
			checkErrors(t, "n.yang syntax_error import 2:8")
	})
	t.Run("submodule that the module does not include", func(t *testing.T) {
		schema := newSet().
			implement("m.yang", module("m", "1.1", `include r; container a;`)).
			unlisted("r.yang", submodule("r", "1.1", `include s;`)).
			unlisted("s.yang", submodule("s", "1.1", `include r; container b;`)).
			check(t, yang.SeverityWarning, "s.yang orphan_submodule submodule 1:1")
		if got := names(schema.SchemaChildren()); got != "a" {
			t.Errorf("SchemaChildren() = %q, want a", got)
		}
	})
}

// The submodules of a module are the same whichever of its includes comes
// first, and including one twice is not a circle.
func TestSharedInclude(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1", `include q; include r; include s;`)).
		unlisted("q.yang", submodule("q", "1", `include s; leaf a { type t; }`)).
		unlisted("r.yang", submodule("r", "1", `include s; leaf b { type t; }`)).
		unlisted("s.yang", submodule("s", "1", `typedef t { type string; }`)).
		mustCompile(t)
}

func TestSubmoduleOfSeveralRevisions(t *testing.T) {
	schema := newSet().
		implement("m1.yang", module("m", "1.1", `include s; revision 2021-01-01; leaf a { type t; }`)).
		importOnly("m2.yang", module("m", "1.1", `include s; revision 2020-01-01; leaf a { type t; }`)).
		unlisted("s.yang", submodule("s", "1.1", `typedef t { type string; } container b;`)).
		mustCompile(t)
	if b := mustFind(t, schema, "/m:b"); b.Module() != schema.Module("m") || b.Module().Revision() != "2021-01-01" {
		t.Errorf("b belongs to revision %q, want the implemented one", b.Module().Revision())
	}
}

func TestDiscoverSchemaSet(t *testing.T) {
	files := fstest.MapFS{
		"z.yang":              {Data: []byte("/* a comment */\n" + module("z", "1", `container z;`))},
		"models/m@2020.yang":  {Data: []byte(module("m", "1.1", `include s; container a;`))},
		"models/part.yang":    {Data: []byte("// not a module\n\"submodule\"")},
		"models/sub/any.yang": {Data: []byte("// module x\n" + submodule("s", "1.1", `container b;`))},
		"models/m.yang.orig":  {Data: []byte("module")},
		"README.md":           {Data: []byte("module m")},
	}
	for _, conformance := range []yang.Conformance{yang.ConformanceImplemented, yang.ConformanceImportOnly} {
		set, err := yang.DiscoverSchemaSet(files, conformance)
		if err != nil {
			t.Fatal(err)
		}
		want := []yang.ModuleInput{
			{Path: "models/m@2020.yang", Conformance: conformance},
			{Path: "models/part.yang", Conformance: conformance}, // Compile reports what is wrong with it
			{Path: "z.yang", Conformance: conformance},
		}
		if !slices.Equal(set.Modules, want) {
			t.Errorf("Modules = %+v, want %+v", set.Modules, want)
		}
	}

	delete(files, "models/part.yang")
	set, err := yang.DiscoverSchemaSet(files, yang.ConformanceImplemented)
	if err != nil {
		t.Fatal(err)
	}
	schema, diags := yang.Compile(set, yang.CompileOptions{})
	if schema == nil || len(diags) != 0 {
		t.Fatalf("Compile() = %v, %+v; want a schema and no diagnostics", schema, diags)
	}
	if got := qualifiedNames(slices.Collect(schema.DataChildren())); got != "m:a m:b z:z" {
		t.Errorf("DataChildren() = %q", got)
	}
}

// brokenFS cannot read one of its paths.
type brokenFS struct {
	fstest.MapFS
	path string
}

var errBroken = errors.New("broken")

func (b brokenFS) Open(name string) (fs.File, error) {
	if name == b.path {
		return nil, &fs.PathError{Op: "open", Path: name, Err: errBroken}
	}
	return b.MapFS.Open(name)
}

func (b brokenFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == b.path {
		return nil, errBroken
	}
	return b.MapFS.ReadDir(name)
}

func (b brokenFS) ReadFile(name string) ([]byte, error) {
	if name == b.path {
		return nil, errBroken
	}
	return b.MapFS.ReadFile(name)
}

func TestDiscoverSchemaSetErrors(t *testing.T) {
	files := fstest.MapFS{"a/m.yang": {Data: []byte(module("m", "1", ``))}}
	for _, path := range []string{"a", "a/m.yang", "."} {
		set, err := yang.DiscoverSchemaSet(brokenFS{files, path}, yang.ConformanceImplemented)
		if !errors.Is(err, errBroken) || len(set.Modules) != 0 {
			t.Errorf("%s: DiscoverSchemaSet() = %+v, %v; want the error of the file system", path, set, err)
		}
	}
	if _, err := yang.DiscoverSchemaSet(nil, yang.ConformanceImplemented); err == nil {
		t.Error("DiscoverSchemaSet(nil) returns no error")
	}
}

// A directory that Compile cannot read hides only what is in it.
func TestUnreadableDirectory(t *testing.T) {
	files := fstest.MapFS{
		"a/x.yang": {Data: []byte("")},
		"m.yang":   {Data: []byte(module("m", "1", `include s;`))},
		"s.yang":   {Data: []byte(submodule("s", "1", `container c;`))},
	}
	schema, diags := yang.Compile(yang.SchemaSet{
		FS:      brokenFS{files, "a"},
		Modules: []yang.ModuleInput{{Path: "m.yang"}},
	}, yang.CompileOptions{})
	if schema == nil || names(schema.SchemaChildren()) != "c" {
		t.Errorf("Compile() = %v, %+v; want a schema with c", schema, diags)
	}
}

func TestRevisionsShareSubmodule(t *testing.T) {
	revision := func(date, kind string) string {
		return module("m", "1.1", `include s; revision `+date+`; typedef t { type `+kind+`; } grouping g { leaf of-`+kind+` { type t; } }`)
	}
	for _, oldFirst := range []bool{true, false} {
		set := newSet().unlisted("s.yang", submodule("s", "1.1", `leaf a { type t; } uses g;`))
		if oldFirst {
			set.importOnly("old.yang", revision("2019-01-01", "int8"))
		}
		set.implement("new.yang", revision("2020-01-01", "string"))
		if !oldFirst {
			set.importOnly("old.yang", revision("2019-01-01", "int8"))
		}
		schema := set.mustCompile(t)
		if got := names(schema.SchemaChildren()); got != "a of-string" {
			t.Errorf("old revision first: %v: nodes = %q, want those of the implemented revision", oldFirst, got)
		}
		if got := schemaLeafType(t, schema, "/m:a").BuiltinKind(); got != yang.BuiltinString {
			t.Errorf("old revision first: %v: type of a = %v, want that of the implemented revision", oldFirst, got)
		}
	}
}
