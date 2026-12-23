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

// submoduleFiles finds submodules by name: first among the listed files, then
// by file name in the file system, and last by the content of the other files.
type submoduleFiles struct {
	listed   []*sourceFile
	parsed   map[string]*sourceFile // unlisted files by path
	included map[submoduleName]bool // submodules that an include refers to, even if in vain

	// Paths of the unlisted files, nil until needed.
	byFileName map[string][]string
	byContent  map[string][]string // submodules only
}

type submoduleName struct{ module, name string }

// submoduleSearch is what a search for a submodule comes to. The other files
// have the right name and tell why nothing is found.
type submoduleSearch struct {
	found      *sourceFile
	matches    []*sourceFile // found and the ones it was preferred to
	unsuitable *sourceFile   // not a submodule of the module, or another revision
	unreadable *sourceFile
}

// searchSubmodule looks for a submodule of d, of any revision if none is given.
// Several files can match: the newest revision wins, then a file in the
// directory of the module, then the first path.
func (c *compiler) searchSubmodule(name, revision string, d *draft) submoduleSearch {
	var s submoduleSearch
	dir := path.Dir(d.units[0].file.path)
	choose := func(candidates []*sourceFile) {
		for _, f := range candidates {
			switch {
			case f.name != name:
			case f.root == nil:
				s.unreadable = f
			case !f.isSubmodule() || f.belongsTo() != d.name || revision != "" && f.revision != revision:
				s.unsuitable = f
			default:
				s.matches = append(s.matches, f)
				if s.found == nil || f.preferredTo(s.found, dir) {
					s.found = f
				}
			}
		}
	}

	choose(c.submodules.listed)
	if s.found == nil {
		choose(c.parseAll(c.pathsByFileName(name)))
	}
	if s.found == nil && s.unreadable == nil {
		choose(c.parseAll(c.pathsByContent(name)))
	}
	return s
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

// parseAll parses the files that are not parsed yet.
func (c *compiler) parseAll(paths []string) []*sourceFile {
	parsed := c.submodules.parsed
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

func (c *compiler) pathsByFileName(name string) []string {
	s := &c.submodules
	if s.byFileName == nil {
		s.byFileName = map[string][]string{}
		for _, p := range c.unlistedPaths() {
			s.byFileName[moduleNameOf(p)] = append(s.byFileName[moduleNameOf(p)], p)
		}
	}
	return s.byFileName[name]
}

func (c *compiler) pathsByContent(name string) []string {
	s := &c.submodules
	if s.byContent == nil {
		s.byContent = map[string][]string{}
		for _, p := range c.unlistedPaths() {
			if src, err := readFile(c.set.FS, p); err == nil {
				if keyword, declared := syntax.Header(src); keyword == "submodule" {
					s.byContent[declared] = append(s.byContent[declared], p)
				}
			}
		}
	}
	return s.byContent[name]
}

// unlistedPaths returns the .yang files that are not entries of the set, in
// lexical order. Directories that cannot be read count as empty.
func (c *compiler) unlistedPaths() []string {
	listed := map[string]bool{}
	for _, input := range c.set.Modules {
		listed[input.Path] = true
	}
	paths, _ := yangFiles(c.set.FS, func(error) error { return fs.SkipDir })
	return slices.DeleteFunc(paths, func(p string) bool { return listed[p] })
}

// yangFiles returns the paths of all .yang files in lexical order. onError
// decides how to continue after a directory that cannot be read.
func yangFiles(fsys fs.FS, onError func(error) error) ([]string, error) {
	if fsys == nil {
		return nil, errNoFileSystem
	}
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, entry fs.DirEntry, err error) error {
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
