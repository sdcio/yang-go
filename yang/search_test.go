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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// moduleFiles returns name@revision=file for each module, in the order of the
// schema.
func moduleFiles(schema *yang.Schema) string {
	var all []string
	for m := range schema.Modules() {
		all = append(all, m.Name()+"@"+m.Revision())
	}
	return strings.Join(all, " ")
}

// typed returns a module with a typedef t whose description tells which file it
// is from. links has import and include statements.
func typed(name, version, revision, links string) string {
	return module(name, version, links+`revision `+revision+`; typedef t { type string; description "`+name+" "+revision+`"; }`)
}

func typeOrigin(t *testing.T, schema *yang.Schema, path string) string {
	t.Helper()
	return mustFind(t, schema, path).(*yang.Leaf).Type().Typedef().Description()
}

func TestImportFromSearchPath(t *testing.T) {
	for _, version := range bothVersions {
		schema := newSet().
			implement("m.yang", module("m", version, `import n { prefix x; } leaf a { type x:t; }`)).
			unlisted("lib/deep/n.yang", typed("n", version, "2020-01-01", `import o { prefix o; } include s; `)).
			unlisted("lib/s.yang", strings.Replace(submodule("s", version, `import p { prefix p; } container d;`), "belongs-to m", "belongs-to n", 1)).
			unlisted("lib/o@2021-01-01.yang", typed("o", version, "2021-01-01", ``)).
			unlisted("lib/odd-name.yang", typed("p", version, "2022-01-01", ``)).
			search("lib").
			mustCompile(t)
		if got, want := moduleFiles(schema), "m@ n@2020-01-01 o@2021-01-01 p@2022-01-01"; got != want {
			t.Errorf("Modules() = %q, want %q", got, want)
		}
		if got := schema.Module("n").Conformance(); got != yang.ConformanceImportOnly {
			t.Errorf("Conformance() = %v, want import-only", got)
		}
		if got := names(schema.SchemaChildren()); got != "a" {
			t.Errorf("SchemaChildren() = %q, want only a", got)
		}
		if got := typeOrigin(t, schema, "/m:a"); got != "n 2020-01-01" {
			t.Errorf("the type of a is from %q", got)
		}
	}
}

func TestSearchedRevisions(t *testing.T) {
	const byRevision = `{ prefix n; revision-date 2020-01-01; }`
	set := newSet().
		implement("a.yang", module("a", "1.1", `import n `+byRevision+` leaf a { type n:t; }`)).
		implement("b.yang", module("b", "1.1", `import n { prefix n; } leaf b { type n:t; }`)).
		implement("c.yang", module("c", "1", `import n { prefix x; } import n `+byRevision+` leaf c { type x:t; }`)).
		unlisted("lib/1/n.yang", typed("n", "1", "2020-01-01", ``)).
		unlisted("lib/2/n@2022-01-01.yang", typed("n", "1", "2022-01-01", ``)).
		unlisted("lib/3/n.yang", typed("n", "1", "2021-01-01", ``)).
		search("lib/3", "lib/2", "lib/1")
	set.inEveryOrder(func(set *fileSet) {
		schema := set.mustCompile(t)
		for path, want := range map[string]string{"/a:a": "n 2020-01-01", "/b:b": "n 2022-01-01", "/c:c": "n 2020-01-01"} {
			if got := typeOrigin(t, schema, path); got != want {
				t.Errorf("the type of %s is from %q, want %q", path, got, want)
			}
		}
		if got := moduleFiles(schema); !strings.HasSuffix(got, " n@2020-01-01 n@2022-01-01") {
			t.Errorf("Modules() = %q, want the two revisions of n that are imported, the oldest first", got)
		}
	})
}

// The modules found come in an order of their own.
func TestSearchedModulesDoNotDependOnOrder(t *testing.T) {
	newSet().
		implement("a.yang", module("a", "1.1", `import z { prefix z; } leaf a { type z:t; }`)).
		implement("b.yang", module("b", "1.1", `import y { prefix y; } leaf b { type y:t; }`)).
		unlisted("lib/z.yang", typed("z", "1.1", "2020-01-01", ``)).
		unlisted("lib/y.yang", typed("y", "1.1", "2020-01-01", `import x { prefix x; } `)).
		unlisted("lib/x.yang", typed("x", "1.1", "2020-01-01", ``)).
		search("lib").
		inEveryOrder(func(set *fileSet) {
			if got := moduleFiles(set.mustCompile(t)); !strings.HasSuffix(got, " x@2020-01-01 y@2020-01-01 z@2020-01-01") {
				t.Errorf("Modules() = %q, want x, y and z at the end", got)
			}
		})
}

// A listed module is used even if a search path has a newer revision, and an
// import by revision that only a search path satisfies does not change that.
func TestListedModuleComesFirst(t *testing.T) {
	newSet().
		implement("a.yang", module("a", "1.1", `import n { prefix n; } leaf a { type n:t; }`)).
		implement("b.yang", module("b", "1.1", `import n { prefix n; revision-date 2022-01-01; } leaf b { type n:t; }`)).
		importOnly("n.yang", typed("n", "1.1", "2020-01-01", ``)).
		unlisted("lib/n.yang", typed("n", "1.1", "2022-01-01", ``)).
		search("lib", ".").
		inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			if a, b := typeOrigin(t, schema, "/a:a"), typeOrigin(t, schema, "/b:b"); a != "n 2020-01-01" || b != "n 2022-01-01" {
				t.Errorf("the types are from %q and %q, want the listed module and the revision asked for", a, b)
			}
		})
}

func TestSearchedImportNotFound(t *testing.T) {
	const imports = `import n { prefix n; } leaf a { type n:t; }`
	for _, tt := range []struct {
		name string
		set  *fileSet
		want []string
	}{
		{"nowhere", newSet().implement("m.yang", module("m", "1.1", imports)), []string{"m.yang missing_import import 2:8"}},
		{"outside the search paths", newSet().implement("m.yang", module("m", "1.1", imports)).unlisted("n.yang", typed("n", "1.1", "2020-01-01", ``)),
			[]string{"m.yang missing_import import 2:8"}},
		{"imported by a module that is found", newSet().implement("m.yang", module("m", "1.1", imports)).
			unlisted("lib/n.yang", typed("n", "1.1", "2020-01-01", `import o { prefix o; }`)),
			[]string{"lib/n.yang missing_import import 2:8"}},
		{"submodule", newSet().implement("m.yang", module("m", "1.1", imports)).unlisted("lib/n.yang", submodule("n", "1.1", ``)),
			[]string{"m.yang missing_import import 2:8"}},
		{"other revision", newSet().implement("m.yang", module("m", "1.1", `import n { prefix n; revision-date 2021-01-01; }`)).
			unlisted("lib/n.yang", typed("n", "1.1", "2020-01-01", ``)),
			[]string{"m.yang missing_import import 2:8"}},
		{"broken", newSet().implement("m.yang", module("m", "1.1", imports)).unlisted("lib/n.yang", `module n {`),
			[]string{"lib/n.yang syntax_error module 1:11"}},
	} {
		t.Run(tt.name, func(t *testing.T) { tt.set.search("lib").checkErrors(t, tt.want...) })
	}
}

func TestBrokenFileInSearchPathIsIgnored(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } import o { prefix o; }`)).
		unlisted("lib/n.yang", typed("n", "1.1", "2020-01-01", ``)).
		unlisted("lib/n@2021-01-01.yang", `module n {`).
		unlisted("lib/unused.yang", `not YANG {`).
		unlisted("lib/other-name.yang", module("o", "1.1", ``)).
		search("lib", "absent", "../invalid").
		mustCompile(t)
}

// An imported module can be the owner of a submodule that is listed.
func TestListedSubmoduleOfSearchedModule(t *testing.T) {
	newSet().
		implement("a.yang", module("a", "1.1", `import m { prefix m; }`)).
		implement("s.yang", submodule("s", "1.1", ``)).
		unlisted("lib/m.yang", module("m", "1.1", `include s;`)).
		search("lib").
		mustCompile(t)
}

// Only a listed module is asked to be implemented if it has deviations.
func TestSearchedModuleWithDeviations(t *testing.T) {
	newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } container c;`)).
		unlisted("lib/n.yang", module("n", "1.1", `container d; deviation "/n:d" { deviate not-supported; }`)).
		search("lib").
		mustCompile(t)
}

// readLog records what is read. Names has the directories, content the files.
type readLog struct {
	fs.FS
	names, content *[]string
}

func (l readLog) ReadDir(name string) ([]fs.DirEntry, error) {
	*l.names = append(*l.names, name)
	return fs.ReadDir(l.FS, name)
}

func (l readLog) ReadFile(name string) ([]byte, error) {
	*l.content = append(*l.content, name)
	return fs.ReadFile(l.FS, name)
}

// With search paths the rest of the file system is not looked at, except for the
// directories of the listed files, which can have submodules.
func TestSearchReadsOnlyWhatIsNeeded(t *testing.T) {
	set := newSet().
		implement("own/m.yang", module("m", "1.1", `import n { prefix n; } import o { prefix o; } include s;`)).
		unlisted("own/s.yang", submodule("s", "1.1", ``)).
		unlisted("own/below/x.yang", module("x", "1.1", ``)).
		unlisted("lib/n.yang", module("n", "1.1", ``)).
		unlisted("lib/a/o@2020-01-01.yang", module("o", "1.1", `revision 2020-01-01;`)).
		unlisted("lib/a/unused.yang", module("unused", "1.1", ``)).
		unlisted("elsewhere/n.yang", module("n", "1.1", `revision 2022-01-01;`)).
		search("lib/", "lib/a").
		schemaSet()
	var names, content []string
	set.FS = readLog{set.FS, &names, &content}
	if schema, diags := yang.Compile(set, yang.CompileOptions{}); schema == nil || len(diags) > 0 {
		t.Fatalf("Compile() = %v, %+v", schema, diags)
	}
	slices.Sort(names)
	if got := slices.Compact(names); !slices.Equal(got, []string{"lib", "lib/a", "own"}) {
		t.Errorf("directories read: %q", got)
	}
	slices.Sort(content)
	if want := []string{"lib/a/o@2020-01-01.yang", "lib/n.yang", "own/m.yang", "own/s.yang"}; !slices.Equal(content, want) {
		t.Errorf("files read: %q, want each of %q once", content, want)
	}
}

// submoduleOfN is submodule for one of module n with a leaf in a grouping.
func submoduleOfN(revision, leaf string) string {
	text := submodule("s", "1.1", `revision `+revision+`; grouping g { leaf `+leaf+` { type string; } }`)
	return strings.Replace(text, "belongs-to m", "belongs-to n", 1)
}

// A submodule beside the module fits it better than a newer one elsewhere, also
// if that one is listed and the module is not.
func TestSubmoduleBesideTheModuleComesFirst(t *testing.T) {
	const old, latest = "2020-01-01", "2022-01-01"
	n := func(revision string) string { return module("n", "1.1", `include s; revision `+revision+`;`) }
	user := func(name, revision string) string {
		return module(name, "1.1", `import n { prefix n; revision-date `+revision+`; } uses n:g;`)
	}
	for name, set := range map[string]*fileSet{
		"found": newSet().
			unlisted("lib/v1/n.yang", n(old)).unlisted("lib/v1/s.yang", submoduleOfN(old, "old")).
			unlisted("lib/v2/n.yang", n(latest)).unlisted("lib/v2/s.yang", submoduleOfN(latest, "new")),
		"the newer revision is listed": newSet().
			unlisted("lib/v1/n.yang", n(old)).unlisted("lib/v1/s.yang", submoduleOfN(old, "old")).
			importOnly("v2/n.yang", n(latest)).importOnly("v2/s.yang", submoduleOfN(latest, "new")),
		"both are listed": newSet().
			importOnly("v1/n.yang", n(old)).importOnly("v1/s.yang", submoduleOfN(old, "old")).
			importOnly("v2/n.yang", n(latest)).importOnly("v2/s.yang", submoduleOfN(latest, "new")),
		"only the modules are listed": newSet().
			importOnly("v1/n.yang", n(old)).unlisted("v1/s.yang", submoduleOfN(old, "old")).
			importOnly("v2/n.yang", n(latest)).unlisted("v2/s.yang", submoduleOfN(latest, "new")),
		"the older one is never implemented": newSet().
			neverImplement("v1/n.yang", n(old)).neverImplement("v1/s.yang", submoduleOfN(old, "old")).
			unlisted("lib/v2/n.yang", n(latest)).unlisted("lib/v2/s.yang", submoduleOfN(latest, "new")),
	} {
		t.Run(name, func(t *testing.T) {
			schema := set.implement("a.yang", user("a", old)).implement("b.yang", user("b", latest)).search("lib").mustCompile(t)
			if got := names(schema.SchemaChildren()); got != "old new" {
				t.Errorf("SchemaChildren() = %q, want each module with its own submodule", got)
			}
		})
	}
}

// A file that cannot be parsed is reported only if nothing else fits.
func TestBrokenFileDoesNotHideAnother(t *testing.T) {
	const broken = `module n { broken`
	for _, tt := range []struct {
		name, imported string
		set            *fileSet
	}{
		{"by content", `import n { prefix n; }`, newSet().unlisted("lib/n.yang", broken).unlisted("lib/vendor.yang", typed("n", "1.1", "2020-01-01", ``))},
		{"by revision", `import n { prefix n; revision-date 2020-01-01; }`,
			newSet().unlisted("lib/n@2019-01-01.yang", broken).unlisted("lib/vendor.yang", typed("n", "1.1", "2020-01-01", ``))},
		{"never implemented", `import n { prefix n; }`, newSet().unlisted("lib/n.yang", broken).neverImplement("vendor.yang", typed("n", "1.1", "2020-01-01", ``))},
		{"submodule", `import n { prefix n; }`, newSet().unlisted("lib/n.yang", typed("n", "1.1", "2020-01-01", `include s; `)).
			unlisted("lib/s.yang", `submodule s { broken`).unlisted("lib/vendor.yang", submoduleOfN("2020-01-01", "a"))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.set.implement("m.yang", module("m", "1.1", tt.imported+` leaf a { type n:t; }`)).search("lib").mustCompile(t)
		})
	}
}

// Links to directories are not followed below a search path, where they can lead
// in circles, but a search path can be one.
func TestLinksInSearchPaths(t *testing.T) {
	dir := t.TempDir()
	for path, text := range map[string]string{
		"m.yang":      module("m", "1.1", `import n { prefix n; }`),
		"real/n.yang": module("n", "1.1", ``),
	} {
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"link": "real", "real/circle": "../real"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "outer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../real", filepath.Join(dir, "outer", "inner")); err != nil {
		t.Fatal(err)
	}
	for search, found := range map[string]bool{"link": true, "real": true, "outer": false} {
		set := yang.SchemaSet{FS: os.DirFS(dir), Modules: []yang.ModuleInput{{Path: "m.yang"}}, SearchPaths: []string{search}}
		if schema, diags := yang.Compile(set, yang.CompileOptions{}); (schema != nil) != found {
			t.Errorf("search path %s: schema = %v, want %v; %+v", search, schema != nil, found, diags)
		}
	}
}
