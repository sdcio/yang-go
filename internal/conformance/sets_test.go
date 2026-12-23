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

//go:build conformance

package conformance

import (
	"cmp"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/internal/syntax"
	"github.com/sdcio/yang-go/yang"
)

// A modelSet is a Schema Set of external models. Of several revisions of a
// module only the newest is implemented; the others are import-only.
type modelSet struct {
	name string // of the golden file
	dir  string // in .models
	env  string // names a variable with another directory to take the models from

	// only has the parts of dir with the modules to implement, or nothing for all.
	only []string
	// imports has the parts of .models with modules that are import-only. Only
	// those that the set needs are listed, and none that dir has itself.
	imports []string
	// implement has modules found in imports that are implemented nevertheless.
	implement []string
	// exclude has the files and directories that are left out, by path in dir,
	// with the reason.
	exclude map[string]string

	// strict is set if the models must have no error under Strict. For the others
	// the errors are only recorded.
	strict bool
}

const modelsDir = "../../.models/"

var (
	srlinux = modelSet{
		name: "srlinux", dir: "srlinux", env: "SRLINUX_MODELS",
	}
	// The second release has if-feature expressions with a space at their end.
	srlinux2510 = modelSet{
		name: "srlinux-25.10", dir: "srlinux-25.10",
		exclude: map[string]string{
			"openconfig/openconfig-srl-deviations.yang": "deletes a default oc-acl:LOG_NONE where the leaf has LOG_NONE",
		},
	}
	sros = modelSet{
		name: "sros", dir: "sros",
		exclude: map[string]string{
			"nokia-combined": "holds the other modules again, with their submodules written into them",
		},
	}
	junos = modelSet{name: "junos", dir: "junos", imports: []string{"standard/ietf/RFC"}}
	eos   = modelSet{
		name: "eos", dir: "eos",
		imports: []string{"standard/ietf/RFC", "standard/iana"},
		// arista-rpc-netconf augments its RPCs.
		implement: []string{"ietf-netconf"},
		exclude: map[string]string{
			"experimental/eos/models/arista-rcf-rcf-open-config.yang": "has lists whose key names a leaf beside the list",
		},
	}
	ietf = modelSet{
		name: "ietf", dir: "standard", strict: true,
		only:    []string{"ietf/RFC", "iana"},
		imports: []string{"standard/ieee/published"},
		// Drafts are not finished standards; they are in another directory, which
		// is not fetched.
		exclude: map[string]string{
			"ietf/RFC/ietf-template.yang":            "a form for authors to fill in, not a model",
			"ietf/RFC/ietf-template@2010-05-18.yang": "a form for authors to fill in, not a model",
			"ietf/RFC/ietf-template@2016-03-20.yang": "a form for authors to fill in, not a model",
			"ietf/RFC/ietf-template@2023-07-26.yang": "a form for authors to fill in, not a model",
		},
	}
	rfc9911 = modelSet{
		name: "rfc9911", dir: "standard", strict: true,
		only: []string{"ietf/RFC/ietf-inet-types@2025-12-22.yang", "ietf/RFC/ietf-yang-types@2025-12-22.yang"},
	}
	openconfig = modelSet{
		name: "openconfig", dir: "openconfig", strict: true,
		only:    []string{"release/models"},
		imports: []string{"openconfig/third_party/ietf"},
		// openconfig-ptp has leafrefs to its nodes.
		implement: []string{"ietf-interfaces"},
	}

	modelSets = []modelSet{ietf, rfc9911, openconfig, srlinux, srlinux2510, sros, junos, eos}
)

// A source is a module or submodule file.
type source struct {
	path, name, revision string
	submodule            bool
	needs                []string // the modules it imports
	base                 int      // the directory of the set that it is from
}

// load returns the Schema Set. Its paths start with the directory in .models.
func (m modelSet) load(tb testing.TB) yang.SchemaSet {
	tb.Helper()
	files := overlay{}
	own := cmp.Or(os.Getenv(m.env), modelsDir+m.dir)
	files[m.dir] = os.DirFS(own)

	var sources []source
	add := func(base int, dir, sub string) {
		found, err := yangSources(files[dir], sub)
		if err != nil || len(found) == 0 {
			tb.Fatalf("no models in %s of set %s: %v; fetch them with scripts/fetch-models.sh", sub, dir, err)
		}
		for _, s := range found {
			if base == 0 && m.excluded(s.path) {
				continue
			}
			s.path, s.base = path.Join(dir, s.path), base
			sources = append(sources, s)
		}
	}
	for _, part := range orAll(m.only) {
		add(0, m.dir, part)
	}
	for i, part := range m.imports {
		dir, sub, _ := strings.Cut(part, "/")
		files[dir] = cmp.Or[fs.FS](files[dir], os.DirFS(modelsDir+dir))
		add(i+1, dir, sub)
	}

	// By module, with the newest revision of the first directory that has it at
	// the front. The same revision again, such as a link to it, is left out.
	modules := map[string][]source{}
	for _, s := range sources {
		if s.submodule {
			continue
		}
		have := modules[s.name]
		if len(have) > 0 && have[0].base != s.base || slices.ContainsFunc(have, func(o source) bool { return o.revision == s.revision }) {
			continue
		}
		modules[s.name] = append(have, s)
	}
	needed := map[string]bool{}
	var need func(name string)
	need = func(name string) {
		if needed[name] {
			return
		}
		needed[name] = true
		for _, s := range sources { // submodules are not told apart by module
			if s.name == name && !s.submodule || s.submodule && s.base == 0 {
				for _, n := range s.needs {
					need(n)
				}
			}
		}
	}
	for _, s := range sources {
		if s.base == 0 {
			need(s.name)
		}
	}

	set := yang.SchemaSet{FS: files}
	for name, revisions := range modules {
		if !needed[name] {
			continue
		}
		slices.SortStableFunc(revisions, func(a, b source) int { return cmp.Compare(b.revision, a.revision) })
		for i, s := range revisions {
			conformance := yang.ConformanceImportOnly
			if i == 0 && (s.base == 0 || slices.Contains(m.implement, name)) {
				conformance = yang.ConformanceImplemented
			}
			set.Modules = append(set.Modules, yang.ModuleInput{Path: s.path, Conformance: conformance})
		}
	}
	slices.SortFunc(set.Modules, func(a, b yang.ModuleInput) int { return cmp.Compare(a.Path, b.Path) })
	return set
}

// options returns the options to compile a set with.
func options(mode yang.PolicyMode) yang.CompileOptions {
	return yang.CompileOptions{Policy: yang.CompilePolicy{Mode: mode}}
}

func orAll(parts []string) []string {
	if len(parts) == 0 {
		return []string{"."}
	}
	return parts
}

func (m modelSet) excluded(file string) bool {
	for p := range m.exclude {
		if file == p || strings.HasPrefix(file, p+"/") {
			return true
		}
	}
	return false
}

// yangSources returns the .yang files at or below root in the order of their
// paths. For a module in several files of one revision, such as a link without
// the revision in its name, the longest path comes first.
func yangSources(fsys fs.FS, root string) ([]source, error) {
	var found []source
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".yang" {
			return err
		}
		text, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		st, _, _ := syntax.Parse(p, text)
		if st == nil {
			return nil
		}
		s := source{path: p, name: st.Arg, submodule: st.Keyword == "submodule"}
		for _, sub := range st.Subs {
			switch sub.Keyword {
			case "import":
				s.needs = append(s.needs, sub.Arg)
			case "revision":
				s.revision = max(s.revision, sub.Arg)
			}
		}
		found = append(found, s)
		return nil
	})
	slices.SortStableFunc(found, func(a, b source) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(len(b.path), len(a.path)), cmp.Compare(a.path, b.path))
	})
	return found, err
}

// An overlay is a file system with other ones as its top directories.
type overlay map[string]fs.FS

func (o overlay) Open(name string) (fs.File, error) {
	dir, rest, inside := strings.Cut(name, "/")
	if fsys := o[dir]; fsys != nil {
		if !inside {
			rest = "."
		}
		return fsys.Open(rest)
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// Stat knows the root, which Open does not have.
func (o overlay) Stat(name string) (fs.FileInfo, error) {
	dir, rest, _ := strings.Cut(name, "/")
	if name == "." {
		for dir = range o { // any directory will do
			break
		}
	}
	if o[dir] == nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return fs.Stat(o[dir], cmp.Or(rest, "."))
}

// ReadDir lists the top directories, so that all files can be walked.
func (o overlay) ReadDir(name string) ([]fs.DirEntry, error) {
	if name != "." {
		dir, rest, _ := strings.Cut(name, "/")
		if o[dir] == nil {
			return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
		}
		return fs.ReadDir(o[dir], cmp.Or(rest, "."))
	}
	var entries []fs.DirEntry
	for dir, fsys := range o {
		info, err := fs.Stat(fsys, ".")
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry{dir, info})
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	return entries, nil
}

type entry struct {
	name string
	info fs.FileInfo
}

func (e entry) Name() string               { return e.name }
func (e entry) IsDir() bool                { return true }
func (e entry) Type() fs.FileMode          { return fs.ModeDir }
func (e entry) Info() (fs.FileInfo, error) { return e.info, nil }
