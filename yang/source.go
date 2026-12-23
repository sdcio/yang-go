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

package yang

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/sdcio/yang-go/internal/grammar"
	"github.com/sdcio/yang-go/internal/syntax"
)

// sourceFile is a parsed module or submodule file. What is wrong with the file
// itself is reported only when the file turns out to be needed.
type sourceFile struct {
	path     string
	name     string            // from the file name if the text does not tell
	root     *syntax.Statement // nil if the text or its header is not usable
	version  syntax.Version
	revision string // newest revision, or empty

	problems []Diagnostic
	reported bool
	gaps     *syntax.Gaps // what was left out because of errors, if root is usable
}

func (f *sourceFile) isSubmodule() bool { return f.root != nil && f.root.Keyword == "submodule" }

// belongsTo returns the module that a submodule names as its own.
func (f *sourceFile) belongsTo() string { return argument(f.root, "belongs-to") }

// parseFiles reads and parses files, in parallel if there are several. The
// result has the order of paths. The file system is used by one goroutine at a
// time, because an fs.FS need not support more.
func parseFiles(fsys fs.FS, paths []string) []*sourceFile {
	files := make([]*sourceFile, len(paths))
	limit := make(chan struct{}, runtime.GOMAXPROCS(0))
	var parsing sync.WaitGroup
	for i, path := range paths {
		limit <- struct{}{}
		src, err := readFile(fsys, path)
		parsing.Add(1)
		go func() {
			defer func() { <-limit; parsing.Done() }()
			files[i] = parseFile(path, src, err)
		}()
	}
	parsing.Wait()
	return files
}

// parseFile checks the text of one file by the grammar of its version. err is
// the reason why it could not be read, or nil.
func parseFile(path string, src []byte, err error) *sourceFile {
	f := &sourceFile{path: path, name: moduleNameOf(path)}
	if err != nil {
		loc := Location{File: path, ByteStart: -1, ByteEnd: -1}
		f.problems = []Diagnostic{diagnosticAt(CodeUnreadableFile, loc, "", err.Error())}
		return f
	}
	root, version, findings := syntax.Parse(path, src)
	f.addFindings(findings)
	if root == nil {
		if keyword, name := syntax.Header(src); keyword == "module" || keyword == "submodule" {
			f.setName(name)
		}
		return f
	}
	if root.Keyword != "module" && root.Keyword != "submodule" {
		f.problems = append(f.problems, diagnosticAt(CodeSyntaxError, Location(root.Pos), root.Keyword,
			fmt.Sprintf("expected a module statement, found %q", root.Keyword)))
		return f
	}
	f.setName(root.Arg)
	findings, usable := grammar.Check(root, version)
	f.addFindings(findings)
	if !usable {
		return f
	}
	f.root, f.version, f.gaps = root, version, root.Gaps()
	for _, sub := range root.Subs {
		if sub.Keyword == "revision" {
			f.revision = max(f.revision, sub.Arg)
		}
	}
	return f
}

// setName keeps the name from the file name if name cannot be that of a module.
func (f *sourceFile) setName(name string) {
	if syntax.IsIdentifier(name) {
		f.name = name
	}
}

func (f *sourceFile) addFindings(findings []syntax.Finding) {
	for _, finding := range findings {
		f.problems = append(f.problems, findingDiagnostic(finding))
	}
}

// accept reports the problems of f once. It returns false if f is not usable at
// all. Otherwise f is compiled even if a problem is an error, to find the other
// problems of the set.
func (c *compiler) accept(f *sourceFile) bool {
	if !f.reported {
		f.reported = true
		for _, d := range f.problems {
			c.report(d)
		}
	}
	return f.root != nil
}

var errNoFileSystem = errors.New("schema set has no file system")

func readFile(fsys fs.FS, path string) ([]byte, error) {
	if fsys == nil {
		return nil, errNoFileSystem
	}
	return fs.ReadFile(fsys, path)
}

// moduleNameOf returns the name in a file name of the form name@revision.yang
// or name.yang.
func moduleNameOf(file string) string {
	name, _, _ := strings.Cut(strings.TrimSuffix(path.Base(file), ".yang"), "@")
	return name
}

// submoduleFiles has what the listed files and the include statements tell about
// submodules.
type submoduleFiles struct {
	listed   []*sourceFile
	included map[submoduleName]bool // submodules that an include refers to, even if in vain
}

type submoduleName struct{ module, name string }

// fileSearch is what a search for a module or submodule comes to. The other
// files have the right name and tell why nothing is found.
type fileSearch struct {
	found      *sourceFile
	matches    []*sourceFile // found and the ones it was preferred to
	unsuitable *sourceFile   // not what is looked for, or another revision
	unreadable *sourceFile
}

// choose adds the files with the given name to s. Those that suit match if they
// have the given revision, or any if it is empty. preferred orders them.
func (s *fileSearch) choose(files []*sourceFile, name, revision string, suits func(*sourceFile) bool, preferred func(a, b *sourceFile) bool) {
	for _, f := range files {
		switch {
		case f.name != name:
		case f.root == nil:
			s.unreadable = f
		case !suits(f) || revision != "" && f.revision != revision:
			s.unsuitable = f
		default:
			s.matches = append(s.matches, f)
			if s.found == nil || preferred(f, s.found) {
				s.found = f
			}
		}
	}
}

// searchSubmodule looks for a submodule of d, of any revision if none is given.
// Listed files come first, then unlisted ones by file name, and last those by
// content. Of several the newest revision wins, then a file beside the module,
// then the first path.
//
// If imports can add modules, there can be several revisions of d, each with its
// own submodules. Then a file beside the module comes before newer ones, and for a
// module that is not listed also before listed files elsewhere.
func (c *compiler) searchSubmodule(name, revision string, d *draft) fileSearch {
	var s fileSearch
	dir := path.Dir(d.units[0].file.path)
	elsewhere := func(f *sourceFile) bool { return path.Dir(f.path) != dir }
	besideFirst := c.set.hasUnlistedModules()
	choose := func(files []*sourceFile) {
		s.choose(files, name, revision, func(f *sourceFile) bool {
			return f.isSubmodule() && f.belongsTo() == d.name
		}, func(a, b *sourceFile) bool {
			if besideFirst && elsewhere(a) != elsewhere(b) {
				return elsewhere(b)
			}
			return a.preferredTo(b, dir)
		})
	}
	chooseBeside := func() {
		choose(slices.DeleteFunc(slices.Clone(c.submodules.listed), elsewhere))
		for _, index := range []*fileIndex{c.submoduleIndex(), c.neverImplementedIndex()} {
			paths := slices.DeleteFunc(slices.Clone(index.byFileName[name]), func(p string) bool { return path.Dir(p) != dir })
			choose(c.parseAll(paths))
		}
	}
	if besideFirst && d.source != sourceListed {
		if chooseBeside(); s.found != nil {
			return s
		}
	}
	choose(c.submodules.listed)
	if besideFirst && s.found == nil {
		chooseBeside()
	}
	if s.found == nil {
		c.searchUnlisted(&s, []*fileIndex{c.submoduleIndex(), c.neverImplementedIndex()}, header{"submodule", name}, choose)
	}
	return s
}

// searchModule is searchSubmodule for a module in the search paths or the files
// that are never implemented. The newest revision wins, then the first path.
func (c *compiler) searchModule(name, revision string) fileSearch {
	var s fileSearch
	c.searchUnlisted(&s, []*fileIndex{c.moduleIndex(), c.neverImplementedIndex()}, header{"module", name}, func(files []*sourceFile) {
		s.choose(files, name, revision, func(f *sourceFile) bool { return !f.isSubmodule() },
			func(a, b *sourceFile) bool { return a.preferredTo(b, "") })
	})
	return s
}

// searchUnlisted offers to choose, which adds to s, the files that can be the one
// that wanted describes, from one index after the other until there is a match.
// The content of files with other names is looked at only if nothing else is left.
//
// If imports cannot add modules, a file with the right name that cannot be parsed
// ends the search, even if one with another name would match.
func (c *compiler) searchUnlisted(s *fileSearch, indexes []*fileIndex, wanted header, choose func([]*sourceFile)) {
	for _, index := range indexes {
		if s.found == nil {
			choose(c.parseAll(index.byFileName[wanted.name]))
		}
	}
	for _, index := range indexes {
		if s.found == nil && (s.unreadable == nil || c.set.hasUnlistedModules()) {
			choose(c.parseAll(c.pathsByContent(index, wanted)))
		}
	}
}

func (f *sourceFile) preferredTo(other *sourceFile, dir string) bool {
	if f.revision != other.revision {
		return f.revision > other.revision
	}
	if near := path.Dir(f.path) == dir; near != (path.Dir(other.path) == dir) {
		return near
	}
	return f.path < other.path
}

// findSubmodule returns the file that the include statement st in d refers to.
// It returns nil, and reports why, if there is none.
func (c *compiler) findSubmodule(st *syntax.Statement, d *draft) *sourceFile {
	revision := c.includedRevision(st, d)
	c.submodules.included[submoduleName{d.name, st.Arg}] = true
	s := c.searchSubmodule(st.Arg, revision, d)
	switch {
	case s.found != nil:
		return s.found
	case s.unreadable != nil:
		c.accept(s.unreadable)
	case revision != "": // an error hides which revision a file has
		c.accept(c.possibleRevision(st.Arg, revision, d))
	case s.unsuitable == nil:
		c.rejectLink(CodeMissingImport, st, fmt.Sprintf("submodule %q is not in the schema set", st.Arg))
	case !s.unsuitable.isSubmodule():
		c.rejectLink(CodeMissingImport, st, fmt.Sprintf("%q is a module, not a submodule", st.Arg), s.unsuitable.root)
	default:
		c.rejectLink(CodeMissingImport, st, fmt.Sprintf("submodule %q belongs to module %q, not to %q",
			st.Arg, s.unsuitable.belongsTo(), d.name), s.unsuitable.root)
	}
	return nil
}

// includedRevision returns the revision that the include statement st in d asks
// for. It is empty if st gives none, and also if the set does not have the one
// given: any other revision then takes its place. A revision that is not found
// because of an error in a file is returned as it is.
func (c *compiler) includedRevision(st *syntax.Statement, d *draft) string {
	revision := argument(st, "revision-date")
	if revision == "" {
		return ""
	}
	s := c.searchSubmodule(st.Arg, revision, d)
	if s.found != nil || s.unreadable != nil || c.possibleRevision(st.Arg, revision, d) != nil {
		return revision
	}
	return ""
}

// possibleRevision returns a file of the submodule that could have the given
// revision, if it were not for an error in the file, or nil.
func (c *compiler) possibleRevision(name, revision string, d *draft) *sourceFile {
	for _, f := range c.searchSubmodule(name, "", d).matches {
		if f.gaps.MayDefine("revision", revision) {
			return f
		}
	}
	return nil
}

// unlistedFiles has what is known about files that are not entries of the set.
type unlistedFiles struct {
	parsed  map[string]*sourceFile // by path
	headers map[string]header      // by path; empty for a file that cannot be read

	// Where submodules and modules are looked up, nil until needed.
	submodules       *fileIndex
	modules          *fileIndex
	neverImplemented *fileIndex // those that are never implemented, for both; not in the others
}

// header is how the text of a module or submodule starts.
type header struct{ keyword, name string }

// fileIndex finds files by the names of modules and submodules.
type fileIndex struct {
	paths      []string
	byFileName map[string][]string
	byContent  map[header][]string // nil until needed
}

func newFileIndex(paths []string) *fileIndex {
	index := &fileIndex{paths: paths, byFileName: map[string][]string{}}
	for _, p := range paths {
		index.byFileName[moduleNameOf(p)] = append(index.byFileName[moduleNameOf(p)], p)
	}
	return index
}

// parseAll parses the files that are not parsed yet.
func (c *compiler) parseAll(paths []string) []*sourceFile {
	parsed := c.unlisted.parsed
	missing := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return parsed[p] != nil })
	for i, f := range parseFiles(c.set.FS, missing) {
		parsed[missing[i]] = f
	}
	files := make([]*sourceFile, len(paths))
	for i, p := range paths {
		files[i] = parsed[p]
	}
	return files
}

func (c *compiler) pathsByContent(index *fileIndex, wanted header) []string {
	if index.byContent == nil {
		index.byContent = map[header][]string{}
		for _, p := range index.paths {
			h := c.headerOf(p)
			index.byContent[h] = append(index.byContent[h], p)
		}
	}
	return index.byContent[wanted]
}

func (c *compiler) headerOf(path string) header {
	if f := c.unlisted.parsed[path]; f != nil && f.root != nil {
		return header{f.root.Keyword, f.root.Arg}
	}
	h, known := c.unlisted.headers[path]
	if !known {
		if src, err := readFile(c.set.FS, path); err == nil {
			h.keyword, h.name = syntax.Header(src)
		}
		c.unlisted.headers[path] = h
	}
	return h
}

func (c *compiler) neverImplementedIndex() *fileIndex {
	u := &c.unlisted
	if u.neverImplemented == nil {
		u.neverImplemented = newFileIndex(sortedPaths(slices.Clone(c.set.NeverImplemented)))
	}
	return u.neverImplemented
}

// moduleIndex has the unlisted files in the search paths.
func (c *compiler) moduleIndex() *fileIndex {
	u := &c.unlisted
	if u.modules == nil {
		u.modules = newFileIndex(c.withoutNamed(c.searchedPaths()))
	}
	return u.modules
}

// submoduleIndex has the unlisted files in which submodules are looked up: all of
// the file system, or if there are search paths, those in them and in the
// directories of the files that the set names.
func (c *compiler) submoduleIndex() *fileIndex {
	u := &c.unlisted
	if u.submodules != nil {
		return u.submodules
	}
	var paths []string
	if len(c.set.SearchPaths) == 0 {
		paths = filesBelow(c.set.FS, ".")
	} else {
		paths = c.searchedPaths()
		seen := map[string]bool{}
		for _, file := range c.namedPaths() {
			if dir := path.Dir(file); !seen[dir] {
				seen[dir] = true
				paths = append(paths, filesIn(c.set.FS, dir)...)
			}
		}
		paths = sortedPaths(paths)
	}
	u.submodules = newFileIndex(c.withoutNamed(paths))
	return u.submodules
}

// searchedPaths returns the .yang files in the search paths, each once.
func (c *compiler) searchedPaths() []string {
	var paths []string
	for _, dir := range c.set.SearchPaths {
		paths = append(paths, filesBelow(c.set.FS, dir)...)
	}
	return sortedPaths(paths)
}

func sortedPaths(paths []string) []string {
	slices.Sort(paths)
	return slices.Compact(paths)
}

// namedPaths returns the paths of the files that the set lists or never
// implements.
func (c *compiler) namedPaths() []string {
	paths := slices.Clone(c.set.NeverImplemented)
	for _, input := range c.set.Modules {
		paths = append(paths, input.Path)
	}
	return paths
}

func (c *compiler) withoutNamed(paths []string) []string {
	named := map[string]bool{}
	for _, p := range c.namedPaths() {
		named[p] = true
	}
	return slices.DeleteFunc(paths, func(p string) bool { return named[p] })
}

// filesBelow returns the .yang files in dir and the directories below it, in
// lexical order. Directories that cannot be read count as empty.
func filesBelow(fsys fs.FS, dir string) []string {
	paths, _ := yangFiles(fsys, dir, func(error) error { return fs.SkipDir })
	return paths
}

// filesIn is filesBelow without the directories below dir.
func filesIn(fsys fs.FS, dir string) []string {
	if fsys == nil {
		return nil
	}
	var paths []string
	entries, _ := fs.ReadDir(fsys, dir)
	for _, entry := range entries {
		if !entry.IsDir() && path.Ext(entry.Name()) == ".yang" {
			paths = append(paths, path.Join(dir, entry.Name()))
		}
	}
	return paths
}

// yangFiles returns the paths of all .yang files at or below root in lexical
// order. onError decides how to continue after a directory that cannot be read.
func yangFiles(fsys fs.FS, root string, onError func(error) error) ([]string, error) {
	if fsys == nil {
		return nil, errNoFileSystem
	}
	var paths []string
	err := fs.WalkDir(fsys, root, func(p string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return onError(err)
		case !entry.IsDir() && path.Ext(p) == ".yang":
			paths = append(paths, p)
		}
		return nil
	})
	return paths, err
}
