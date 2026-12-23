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
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

// fileSet is a Schema Set under construction. Files that are not listed are
// only present in its file system.
type fileSet struct {
	files       fstest.MapFS
	inputs      []yang.ModuleInput
	searchPaths []string
	excluded    []string
}

func newSet() *fileSet { return &fileSet{files: fstest.MapFS{}} }

func (s *fileSet) unlisted(path, text string) *fileSet {
	s.files[path] = &fstest.MapFile{Data: []byte(text)}
	return s
}

func (s *fileSet) implement(path, text string) *fileSet {
	s.inputs = append(s.inputs, yang.ModuleInput{Path: path})
	return s.unlisted(path, text)
}

func (s *fileSet) importOnly(path, text string) *fileSet {
	s.inputs = append(s.inputs, yang.ModuleInput{Path: path, Conformance: yang.ConformanceImportOnly})
	return s.unlisted(path, text)
}

func (s *fileSet) neverImplement(path, text string) *fileSet {
	s.excluded = append(s.excluded, path)
	return s.unlisted(path, text)
}

func (s *fileSet) search(paths ...string) *fileSet {
	s.searchPaths = append(s.searchPaths, paths...)
	return s
}

func (s *fileSet) schemaSet() yang.SchemaSet {
	return yang.SchemaSet{FS: s.files, Modules: s.inputs, SearchPaths: s.searchPaths, NeverImplemented: s.excluded}
}

func (s *fileSet) compile(mode yang.PolicyMode) (*yang.Schema, []yang.Diagnostic) {
	return yang.Compile(s.schemaSet(), yang.CompileOptions{Policy: yang.CompilePolicy{Mode: mode}})
}

// located is finding with the file in front.
func located(d yang.Diagnostic) string { return d.Location.File + " " + finding(d) }

// check compiles s under both policies and expects exactly the given findings,
// written as "file code statement line:column". They are errors under Strict
// and have the given severity under Tolerant. It returns the Tolerant schema.
func (s *fileSet) check(t *testing.T, tolerant yang.Severity, want ...string) *yang.Schema {
	t.Helper()
	var schema *yang.Schema
	for modeName, mode := range policyModes {
		severity := yang.SeverityError
		if mode == yang.PolicyTolerant {
			severity = tolerant
		}
		result, diags := s.compile(mode)
		var got []string
		for _, d := range diags {
			got = append(got, located(d))
			if d.Severity != severity {
				t.Errorf("%s: severity of %s is %v, want %v", modeName, located(d), d.Severity, severity)
			}
			if d.Message == "" {
				t.Errorf("%s: %s has no message", modeName, located(d))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: findings = %q, want %q", modeName, got, want)
		}
		if valid := len(want) == 0 || severity != yang.SeverityError; (result != nil) != valid {
			t.Fatalf("%s: schema = %v, want valid = %v; diagnostics = %+v", modeName, result, valid, diags)
		}
		if mode == yang.PolicyTolerant {
			schema = result
		}
	}
	return schema
}

func (s *fileSet) checkErrors(t *testing.T, want ...string) {
	t.Helper()
	s.check(t, yang.SeverityError, want...)
}

func (s *fileSet) mustCompile(t *testing.T) *yang.Schema {
	t.Helper()
	return s.check(t, yang.SeverityError)
}

// module returns the text of a module on one line, except that body starts on
// line 2. The prefix is the name.
func module(name, version, body string) string {
	return fmt.Sprintf("module %s { yang-version %s; namespace \"urn:%s\"; prefix %s;\n%s\n}\n", name, version, name, name, body)
}

// submodule is module for a submodule of m. The prefix of m is own.
func submodule(name, version, body string) string {
	return fmt.Sprintf("submodule %s { yang-version %s; belongs-to m { prefix own; }\n%s\n}\n", name, version, body)
}

func TestModuleProperties(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix other; } revision 2020-01-01; revision 2024-01-01;`)).
		importOnly("n.yang", `module n { namespace "urn:n"; prefix n; }`)
	compiled, diags := schema.compile(yang.PolicyStrict)
	if compiled == nil {
		t.Fatalf("Compile() returned no schema: %+v", diags)
	}
	m, n := compiled.Module("m"), compiled.Module("n")
	if got := slices.Collect(compiled.Modules()); !slices.Equal(got, []*yang.Module{m, n}) {
		t.Errorf("Modules() = %v, want m and n", got)
	}
	if m.YangVersion() != "1.1" || n.YangVersion() != "1" {
		t.Errorf("YangVersion() = %q and %q, want 1.1 and 1", m.YangVersion(), n.YangVersion())
	}
	if m.Revision() != "2024-01-01" || n.Revision() != "" {
		t.Errorf("Revision() = %q and %q, want the newest and none", m.Revision(), n.Revision())
	}
	if m.Conformance() != yang.ConformanceImplemented || n.Conformance() != yang.ConformanceImportOnly {
		t.Errorf("Conformance() = %v and %v", m.Conformance(), n.Conformance())
	}
	if compiled.ModuleByNamespace("urn:m") != m || compiled.ModuleByNamespace("urn:n") != n || compiled.ModuleByNamespace("urn:x") != nil {
		t.Error("ModuleByNamespace() does not find each module by its own namespace")
	}
}

// The descriptions of submodules, revisions and imports are not that of the module.
func TestModuleDescription(t *testing.T) {
	const include = `include s { description "of the include"; } `
	for _, conformance := range []yang.Conformance{yang.ConformanceImplemented, yang.ConformanceImportOnly} {
		for body, want := range map[string]string{
			include + `description "First line.
  Second line."; revision 2020-01-01 { description "of the revision"; }`: "First line.\nSecond line.",
			include + `revision 2020-01-01 { description "of the revision"; }`: "",
			include + `description "";`:                                        "",
		} {
			set := newSet().unlisted("s.yang", submodule("s", "1.1", `description "of the submodule";`)).
				unlisted("m.yang", module("m", "1.1", body))
			set.inputs = []yang.ModuleInput{{Path: "m.yang", Conformance: conformance}}
			if got := set.mustCompile(t).Module("m").Description(); got != want {
				t.Errorf("%s: Description() = %q, want %q", body, got, want)
			}
		}
	}
}

func TestPrefixesResolvePerModule(t *testing.T) {
	schema := newSet().
		implement("a.yang", module("a", "1", `import b { prefix x; } import c { prefix y; }`)).
		implement("b.yang", module("b", "1.1", `import c { prefix x; }`)).
		importOnly("c.yang", module("c", "1", ``)).
		mustCompile(t)
	for _, tt := range []struct{ in, prefix, want string }{
		{"a", "x", "b"}, {"a", "y", "c"}, {"a", "a", "a"},
		{"b", "x", "c"}, {"b", "b", "b"},
		{"a", "b", ""}, {"a", "", ""}, {"b", "y", ""}, {"c", "x", ""},
	} {
		got := schema.Module(tt.in).ResolvePrefix(tt.prefix)
		if tt.want == "" && got != nil || tt.want != "" && got != schema.Module(tt.want) {
			t.Errorf("%s: ResolvePrefix(%q) = %v, want module %q", tt.in, tt.prefix, got, tt.want)
		}
	}
}

func TestTypeNamesFollowImports(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; }
leaf a { type x:known; }
leaf b { type x:unknown; }
leaf c { type n:known; }
leaf d { type m:known; }
leaf e { type known; }
leaf f { type x:nested; }
leaf-list g { type x:string; }`)).
		importOnly("n.yang", module("n", "1", `typedef known { type string; } container c { typedef nested { type string; } }`)).
		checkErrors(t,
			"m.yang unknown_type type 4:15",
			"m.yang syntax_error type 5:15", // n is the name of the module, not a declared prefix
			"m.yang unknown_type type 6:15",
			"m.yang unknown_type type 7:15",
			"m.yang unknown_type type 8:15",
			"m.yang unknown_type type 9:20",
		)
}

func TestPrefixesInListReferences(t *testing.T) {
	const list = `list l { key "%s"; unique "%s"; leaf a { type string; } container c { leaf b { type string; } } %s }`
	for _, tt := range []struct {
		name, key, unique, extra string
		want                     []string
	}{
		{"own prefix", "m:a", "m:c/m:b", "", nil},
		{"imported prefix", "x:a", "c/x:b", "", []string{"m.yang unknown_child_name key 3:14", "m.yang unknown_child_name unique 3:28"}},
		{"undeclared prefix", "n:a", "c/n:b", "", []string{"m.yang syntax_error key 3:14", "m.yang syntax_error unique 3:28"}},
		{"undeclared prefix beside uses", "n:a", "a", "uses g;", []string{"m.yang unknown_grouping uses 3:102", "m.yang syntax_error key 3:14"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newSet().
				implement("m.yang", module("m", "1.1", "import n { prefix x; }\n"+fmt.Sprintf(list, tt.key, tt.unique, tt.extra))).
				importOnly("n.yang", module("n", "1.1", ``)).
				checkErrors(t, tt.want...)
		})
	}
}

// revised returns module n with one typedef, which is named after the revision.
func revised(revision, version string) string {
	return module("n", version, fmt.Sprintf("revision %s; revision 2000-01-01; typedef t%.4s { type string; } container c%.4s;", revision, revision, revision))
}

func TestImportSelectsRevision(t *testing.T) {
	for _, tt := range []struct {
		name, imports string
		want          map[string]string // revision of n by prefix
		uses          string
	}{
		{"newest without a revision", `import n { prefix x; }`, map[string]string{"x": "2022-01-01"}, `leaf a { type x:t2022; }`},
		{"exact revision", `import n { prefix x; revision-date 2021-01-01; }`, map[string]string{"x": "2021-01-01"}, `leaf a { type x:t2021; }`},
		{"several revisions", `import n { prefix x; revision-date 2020-01-01; } import n { prefix y; }`,
			map[string]string{"x": "2020-01-01", "y": "2022-01-01"}, `leaf a { type x:t2020; } leaf b { type y:t2022; }`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			schema := newSet().
				importOnly("n1.yang", revised("2021-01-01", "1.1")).
				importOnly("n2.yang", revised("2022-01-01", "1.1")).
				implement("n3.yang", revised("2020-01-01", "1.1")).
				implement("m.yang", module("m", "1.1", tt.imports+tt.uses)).
				mustCompile(t)
			for prefix, revision := range tt.want {
				if got := schema.Module("m").ResolvePrefix(prefix); got == nil || got.Name() != "n" || got.Revision() != revision {
					t.Errorf("ResolvePrefix(%q) = %+v, want n at %s", prefix, got, revision)
				}
			}
			// The tree has the implemented revision, whatever is imported.
			if got := qualifiedNames(slices.Collect(schema.DataChildren())); got != "n:c2020 m:a" && got != "n:c2020 m:a m:b" {
				t.Errorf("DataChildren() = %q", got)
			}
			if got := schema.Module("n").Revision(); got != "2020-01-01" {
				t.Errorf("Module(n) has revision %q, want the implemented one", got)
			}
			if got := schema.ModuleByNamespace("urn:n"); got != schema.Module("n") {
				t.Errorf("ModuleByNamespace(urn:n) = %+v, want the implemented revision", got)
			}
		})
	}

	t.Run("types come from the selected revision", func(t *testing.T) {
		newSet().
			importOnly("n1.yang", revised("2021-01-01", "1.1")).
			importOnly("n2.yang", revised("2022-01-01", "1.1")).
			implement("m.yang", module("m", "1.1", `import n { prefix x; } import n { prefix y; revision-date 2021-01-01; }
leaf a { type x:t2021; } leaf b { type y:t2022; }`)).
			checkErrors(t, "m.yang unknown_type type 3:15", "m.yang unknown_type type 3:40")
	})
}

func TestNewestRevisionAmongImportOnlyModules(t *testing.T) {
	schema := newSet().
		importOnly("n1.yang", module("n", "1", ``)).
		importOnly("n2.yang", revised("2021-01-01", "1")).
		importOnly("n3.yang", revised("2020-01-01", "1")).
		mustCompile(t)
	if got := schema.Module("n").Revision(); got != "2021-01-01" {
		t.Errorf("Module(n) has revision %q, want the newest", got)
	}
}

func TestSameRevisionAmongImportOnlyModules(t *testing.T) {
	schema := newSet().
		importOnly("n1.yang", revised("2020-01-01", "1")).
		importOnly("n2.yang", revised("2020-01-01", "1")).
		implement("m.yang", module("m", "1", `import n { prefix x; }`)).
		mustCompile(t)
	first := slices.Collect(schema.Modules())[0]
	if schema.Module("n") != first || schema.ModuleByNamespace("urn:n") != first || schema.Module("m").ResolvePrefix("x") != first {
		t.Error("lookups and imports do not all find the module that is listed first")
	}
}

// The nodes of an Import-Only Module are checked although the tree omits them.
func TestImportOnlyModuleIsChecked(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix x; } container a;`)).
		importOnly("n.yang", module("n", "1.1", `list l { key k; leaf a { type string; } }`)).
		checkErrors(t, "n.yang unknown_child_name key 2:14")
}

func TestImportPrefersImplementedModule(t *testing.T) {
	schema := newSet().
		importOnly("n1.yang", revised("2020-01-01", "1.1")).
		implement("n2.yang", revised("2020-01-01", "1.1")).
		implement("m.yang", module("m", "1.1", `import n { prefix x; } import n { prefix y; revision-date 2020-01-01; }`)).
		mustCompile(t)
	for _, prefix := range []string{"x", "y"} {
		if got := schema.Module("m").ResolvePrefix(prefix); got != schema.Module("n") || got.Conformance() != yang.ConformanceImplemented {
			t.Errorf("ResolvePrefix(%q) = %+v, want the implemented module", prefix, got)
		}
	}
}

func TestMissingImport(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"absent module", `import absent { prefix x; }`, []string{"m.yang missing_import import 2:8"}},
		{"file that is not listed", `import stray { prefix x; }`, []string{"m.yang missing_import import 2:8"}},
		{"submodule", `import part { prefix x; }`, []string{"part.yang orphan_submodule submodule 1:1", "m.yang missing_import import 2:8"}},
		{"names with the prefix", `import absent { prefix x; } leaf a { type x:t; } list l { key x:a; unique x:b; leaf a { type string; } }`,
			[]string{"m.yang missing_import import 2:8"}},
		{"every import", `import absent { prefix x; } import gone { prefix y; }`,
			[]string{"m.yang missing_import import 2:8", "m.yang missing_import import 2:36"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			set := newSet().
				implement("m.yang", module("m", "1.1", tt.body)).
				importOnly("n.yang", revised("2020-01-01", "1.1")).
				unlisted("stray.yang", module("stray", "1.1", ``))
			if tt.name == "submodule" {
				set.implement("part.yang", submodule("part", "1.1", ``))
				schema, diags := set.compile(yang.PolicyTolerant)
				if schema != nil || len(diags) != 2 || located(diags[0]) != tt.want[0] || located(diags[1]) != tt.want[1] {
					t.Errorf("diagnostics = %+v, want %q", diags, tt.want)
				}
				return
			}
			set.checkErrors(t, tt.want...)
		})
	}
}

// A module with errors of its own is not also reported as missing.
func TestImportOfBrokenModule(t *testing.T) {
	for _, tt := range []struct{ name, text, want string }{
		{"grammar", `module n { namespace "urn:n"; prefix n; typedef t; }`, "n@2020-01-01.yang syntax_error typedef 1:41"},
		{"syntax", `module n { namespace "urn:n" prefix n; }`, "n@2020-01-01.yang syntax_error namespace 1:30"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newSet().
				implement("m.yang", module("m", "1.1", `import n { prefix x; } leaf a { type x:t; }`)).
				implement("n@2020-01-01.yang", tt.text).
				checkErrors(t, tt.want)
		})
	}
	t.Run("file with another name", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; }`)).
			implement("x.yang", `module n { namespace "urn:n" prefix n; }`).
			checkErrors(t, "x.yang syntax_error namespace 1:30")
	})
	t.Run("unreadable", func(t *testing.T) {
		set := newSet().implement("m.yang", module("m", "1.1", `import n { prefix x; }`))
		set.inputs = append(set.inputs, yang.ModuleInput{Path: "n.yang"})
		set.checkErrors(t, "n.yang unreadable_file  0:0")
	})
}

func TestImportRules(t *testing.T) {
	for _, tt := range []struct {
		name string
		set  *fileSet
		want []string
	}{
		{"prefix of the module itself", newSet().
			implement("m.yang", module("m", "1", `import n { prefix m; }`)).
			importOnly("n.yang", module("n", "1", ``)),
			[]string{"m.yang syntax_error prefix 2:19"}},
		{"prefix of another import", newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix x; } import o { prefix x; }`)).
			importOnly("n.yang", module("n", "1", ``)).
			importOnly("o.yang", module("o", "1", ``)),
			[]string{"m.yang syntax_error prefix 2:42"}},
		{"itself", newSet().
			implement("m.yang", module("m", "1.1", `import m { prefix x; }`)),
			[]string{"m.yang syntax_error import 2:8"}},
		{"another revision of itself", newSet().
			implement("m.yang", module("m", "1.1", `import m { prefix x; revision-date 2020-01-01; } revision 2021-01-01;`)).
			importOnly("old.yang", module("m", "1.1", `revision 2020-01-01;`)),
			[]string{"m.yang syntax_error import 2:8"}},
		{"own module of a submodule", newSet().
			implement("m.yang", module("m", "1.1", `include s;`)).
			unlisted("s.yang", submodule("s", "1.1", `import m { prefix x; }`)),
			[]string{"s.yang syntax_error import 2:8"}},
		{"circle through a submodule", newSet().
			implement("m.yang", module("m", "1.1", `include s;`)).
			unlisted("s.yang", submodule("s", "1.1", `import n { prefix x; }`)).
			importOnly("n.yang", module("n", "1.1", `import m { prefix x; }`)),
			[]string{"n.yang syntax_error import 2:8"}},
		{"circle", newSet().
			implement("m.yang", module("m", "1", ``)).
			implement("a.yang", module("a", "1", `import b { prefix b; }`)).
			implement("b.yang", module("b", "1", `import c { prefix c; }`)).
			implement("c.yang", module("c", "1", `import a { prefix a; }`)),
			[]string{"c.yang syntax_error import 2:8"}},
		{"several revisions in YANG 1.0", newSet().
			implement("m.yang", module("m", "1", `import n { prefix x; revision-date 2020-01-01; } import n { prefix y; revision-date 2021-01-01; }`)).
			importOnly("n1.yang", revised("2020-01-01", "1")).
			importOnly("n2.yang", revised("2021-01-01", "1")),
			[]string{"m.yang syntax_error import 2:57"}},
		{"several revisions beside an import without one in YANG 1.0", newSet().
			implement("m.yang", module("m", "1", `import n { prefix z; } import n { prefix x; revision-date 2020-01-01; } import n { prefix y; revision-date 2021-01-01; }`)).
			importOnly("n1.yang", revised("2020-01-01", "1")).
			importOnly("n2.yang", revised("2021-01-01", "1")),
			[]string{"m.yang syntax_error import 2:80"}},
		{"one revision twice in YANG 1.0", newSet().
			implement("m.yang", module("m", "1", `import n { prefix x; revision-date 2021-01-01; } import n { prefix y; }`)).
			importOnly("n.yang", revised("2021-01-01", "1")),
			nil},
	} {
		t.Run(tt.name, func(t *testing.T) { tt.set.checkErrors(t, tt.want...) })
	}
}

func TestSeveralImportedRevisionsShowTheOtherRevision(t *testing.T) {
	_, diags := newSet().
		implement("m.yang", module("m", "1", "import n { prefix z; }\nimport n { prefix x; revision-date 2020-01-01; }\nimport n { prefix y; revision-date 2021-01-01; }")).
		importOnly("n1.yang", revised("2020-01-01", "1")).
		importOnly("n2.yang", revised("2021-01-01", "1")).
		compile(yang.PolicyStrict)
	if len(diags) != 1 || located(diags[0]) != "m.yang syntax_error import 4:8" || len(diags[0].Related) != 1 || diags[0].Related[0].Line != 3 {
		t.Errorf("diagnostics = %+v, want one on line 4 related to the import on line 3", diags)
	}
}

// In YANG 1.0 an import without a revision takes the one that another import in
// the same file gives. YANG 1.1 allows several revisions, so it takes the newest.
func TestImportWithoutRevisionBesideOneWith(t *testing.T) {
	const pinned, open = `import n { prefix x; revision-date 2020-01-01; } `, `import n { prefix y; } `
	for _, imports := range []string{pinned + open, open + pinned} {
		for version, want := range map[string]string{"1": "2020-01-01", "1.1": "2022-01-01"} {
			t.Run(imports+version, func(t *testing.T) {
				set := newSet().
					importOnly("n1.yang", revised("2022-01-01", "1")).
					importOnly("n2.yang", revised("2020-01-01", "1")).
					implement("m.yang", module("m", version, imports+fmt.Sprintf("leaf a { type x:t2020; } leaf b { type y:t%.4s; }", want)))
				for modeName, mode := range policyModes {
					schema, diags := set.compile(mode)
					if schema == nil || len(diags) != 0 {
						t.Fatalf("%s: diagnostics = %+v, want none", modeName, diags)
					}
					m := schema.Module("m")
					if x, y := m.ResolvePrefix("x").Revision(), m.ResolvePrefix("y").Revision(); x != "2020-01-01" || y != want {
						t.Errorf("%s: x and y are revisions %s and %s, want 2020-01-01 and %s", modeName, x, y, want)
					}
				}
			})
		}
	}
}

// The imports of a module and of each of its submodules are independent.
func TestImportRevisionsPerFile(t *testing.T) {
	for _, tt := range []struct{ name, module, submodule string }{
		{"different revisions", `import n { prefix x; revision-date 2020-01-01; } include s; leaf a { type x:t2020; }`,
			`import n { prefix x; revision-date 2021-01-01; } leaf b { type x:t2021; }`},
		{"revision only in the module", `import n { prefix x; revision-date 2020-01-01; } include s; leaf a { type x:t2020; }`,
			`import n { prefix x; } leaf b { type x:t2021; }`},
		{"revision only in the submodule", `import n { prefix x; } include s; leaf a { type x:t2021; }`,
			`import n { prefix x; revision-date 2020-01-01; } leaf b { type x:t2020; }`},
	} {
		for _, version := range bothVersions {
			t.Run(tt.name+"/"+version, func(t *testing.T) {
				newSet().
					implement("m.yang", module("m", version, tt.module)).
					unlisted("s.yang", submodule("s", version, tt.submodule)).
					importOnly("n1.yang", revised("2020-01-01", "1")).
					importOnly("n2.yang", revised("2021-01-01", "1")).
					mustCompile(t)
			})
		}
	}
}

func TestImportCircleShowsTheOtherImports(t *testing.T) {
	_, diags := newSet().
		implement("a.yang", module("a", "1", `import b { prefix b; }`)).
		implement("b.yang", module("b", "1", `import a { prefix a; }`)).
		compile(yang.PolicyStrict)
	if len(diags) != 1 || len(diags[0].Related) != 1 || diags[0].Related[0].File != "a.yang" || diags[0].Related[0].Line != 2 {
		t.Errorf("diagnostics = %+v, want one related to the import in a.yang", diags)
	}
}

func TestImportAcrossVersions(t *testing.T) {
	for _, tt := range []struct {
		importing, imported, revision string
		want                          []string
	}{
		{"1", "1.1", "revision-date 2020-01-01;", []string{"m.yang syntax_error import 2:8"}},
		{"1", "1.1", "", nil},
		{"1.1", "1", "revision-date 2020-01-01;", nil},
		{"1.1", "1", "", nil},
		{"1", "1", "revision-date 2020-01-01;", nil},
		{"1.1", "1.1", "revision-date 2020-01-01;", nil},
	} {
		t.Run(tt.importing+" imports "+tt.imported+" "+tt.revision, func(t *testing.T) {
			newSet().
				implement("m.yang", module("m", tt.importing, `import n { prefix x; `+tt.revision+` } leaf a { type x:t2020; }`)).
				importOnly("n.yang", revised("2020-01-01", tt.imported)).
				checkErrors(t, tt.want...)
		})
	}
	t.Run("from a submodule", func(t *testing.T) {
		newSet().
			implement("m.yang", module("m", "1", `include s;`)).
			unlisted("s.yang", submodule("s", "1", `import n { prefix x; revision-date 2020-01-01; }`)).
			importOnly("n.yang", revised("2020-01-01", "1.1")).
			checkErrors(t, "s.yang syntax_error import 2:8")
	})
}

func TestDuplicateImplementedRevision(t *testing.T) {
	schema := newSet().
		implement("n1.yang", revised("2020-01-01", "1.1")).
		implement("n2.yang", revised("2022-01-01", "1.1")).
		implement("n3.yang", revised("2021-01-01", "1.1")).
		implement("m.yang", module("m", "1.1", `import n { prefix x; revision-date 2020-01-01; } leaf a { type x:t2020; }`)).
		check(t, yang.SeverityWarning,
			"n1.yang duplicate_implemented_revision module 1:1",
			"n3.yang duplicate_implemented_revision module 1:1")
	if got := qualifiedNames(slices.Collect(schema.SchemaChildren())); got != "n:c2022 m:a" {
		t.Errorf("SchemaChildren() = %q, want only the newest revision of n", got)
	}
	if got := schema.Module("n"); got.Revision() != "2022-01-01" || got.Conformance() != yang.ConformanceImplemented {
		t.Errorf("Module(n) = %+v, want the newest revision", got)
	}
	// An import by revision still finds an older one.
	if got := schema.Module("m").ResolvePrefix("x"); got.Revision() != "2020-01-01" || got.Conformance() != yang.ConformanceImportOnly {
		t.Errorf("x is %+v, want the older revision as an Import-Only Module", got)
	}
}

func TestSameRevisionImplementedTwice(t *testing.T) {
	schema := newSet().
		implement("a/n.yang", revised("2020-01-01", "1")).
		implement("b/n.yang", revised("2020-01-01", "1")).
		check(t, yang.SeverityWarning, "b/n.yang duplicate_implemented_revision module 1:1")
	if got := mustFind(t, schema, "/n:c2020").Location().File; got != "a/n.yang" {
		t.Errorf("the node comes from %s, want the file listed first", got)
	}
}

func TestDuplicateModuleNamespace(t *testing.T) {
	const same = `module %s { namespace "urn:same"; prefix p; container %s; }`
	schema := newSet().
		implement("m.yang", fmt.Sprintf(same, "m", "a")).
		implement("n.yang", fmt.Sprintf(same, "n", "b")).
		importOnly("o.yang", fmt.Sprintf(same, "o", "a")).
		check(t, yang.SeverityWarning,
			"n.yang duplicate_module_namespace namespace 1:22",
			"o.yang duplicate_module_namespace namespace 1:22")
	if got := qualifiedNames(slices.Collect(schema.DataChildren())); got != "m:a n:b" {
		t.Errorf("DataChildren() = %q, want the nodes of both implemented modules", got)
	}
	if got := schema.ModuleByNamespace("urn:same"); got != schema.Module("m") {
		t.Errorf("ModuleByNamespace() = %v, want the first implemented module", got)
	}

	const dated = `module %s { namespace "urn:same"; prefix p; revision %s; }`
	schema = newSet().
		importOnly("m.yang", fmt.Sprintf(dated, "m", "2020-01-01")).
		importOnly("n.yang", fmt.Sprintf(dated, "n", "2021-01-01")).
		check(t, yang.SeverityWarning, "n.yang duplicate_module_namespace namespace 1:22")
	if got := schema.ModuleByNamespace("urn:same"); got != schema.Module("m") {
		t.Errorf("ModuleByNamespace() = %v, want the first module, not a newer one with another name", got)
	}
}
