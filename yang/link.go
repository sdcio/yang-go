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
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// draft is a module under compilation, made of its own file and those of its
// submodules.
type draft struct {
	*Module
	units  []*unit // the module itself comes first
	source draftSource

	// Those at the top level of all units; the first of each name.
	typedefs   map[string]*typedef
	groupings  map[string]*grouping
	identities map[string]*identity
	features   map[string]*feature
	extensions map[string]*extension

	// lacksUnit and lacksNodes record why a name may not be found although the
	// module is correct: a submodule is not available, or there are augments whose
	// targets are not known because of errors or, in an import-only module, that
	// are ignored.
	lacksUnit  bool
	lacksNodes bool
}

// draftSource tells where a module is from. An import prefers the first.
type draftSource uint8

const (
	sourceListed           draftSource = iota // an entry of the set
	sourceSearched                            // in a search path; it can be promoted
	sourceNeverImplemented                    // a file that is never implemented
)

// unit is a file as part of a module. A prefix has a meaning only within one
// unit.
type unit struct {
	file     *sourceFile
	draft    *draft
	prefixes map[string]*draft // nil for a module that is not available
	includes []link[*unit]
	imports  []link[*draft]

	scopes    map[*syntax.Statement]*scope // by the statement that opens it
	typedefs  []*typedef                   // in any scope
	groupings []*grouping                  // in any scope

	includedNames map[string]bool // nil until needed
}

// link is an import or include statement with what it refers to.
type link[T any] struct {
	statement *syntax.Statement
	target    T
}

// load reads the files that the set lists.
func (c *compiler) load() {
	paths := make([]string, len(c.set.Modules))
	for i, input := range c.set.Modules {
		paths[i] = input.Path
	}
	files := parseFiles(c.set.FS, paths)
	for i, input := range c.set.Modules {
		f := files[i]
		usable := c.accept(f)
		if f.root == nil || f.isSubmodule() {
			c.submodules.listed = append(c.submodules.listed, f)
		}
		if f.isSubmodule() {
			continue
		}
		if !usable {
			c.broken[f.name] = true
			continue
		}
		c.addDraft(f, input.Conformance)
	}
}

func (c *compiler) addDraft(f *sourceFile, conformance Conformance) *draft {
	d := &draft{typedefs: map[string]*typedef{}, groupings: map[string]*grouping{}, Module: &Module{
		name:        f.name,
		namespace:   argument(f.root, "namespace"),
		prefix:      argument(f.root, "prefix"),
		version:     f.version.String(),
		revision:    f.revision,
		description: argument(f.root, "description"),
		conformance: conformance,
	}}
	d.units = []*unit{{file: f, draft: d}}
	c.drafts = append(c.drafts, d)
	c.byName[d.name] = append(c.byName[d.name], d)
	return d
}

// link connects each module with its submodules and with the modules it
// imports, and checks that the set is coherent. A link that fails is reported
// here; names that depend on it are not reported again.
func (c *compiler) link() {
	c.checkRevisions()
	c.checkNamespaces(0)
	for _, d := range c.drafts {
		c.linkIncludes(d)
		c.checkIncludeCycles(d)
	}
	c.addSearched()
	c.checkOrphans()
	for _, d := range c.drafts {
		for _, u := range d.units {
			c.linkImports(u)
		}
	}
	c.checkImportCycles()
}

// rejectLink reports the argument of st.
func (c *compiler) rejectLink(code DiagnosticCode, st *syntax.Statement, message string, related ...*syntax.Statement) {
	d := diagnosticAt(code, Location(st.ArgPos), st.Keyword, message)
	for _, other := range related {
		d.Related = append(d.Related, Location(other.Pos))
	}
	c.report(d)
}

func (d *draft) statement() *syntax.Statement { return d.units[0].file.root }

// preferredTo orders the revisions of one module: the newest comes first, and
// of the same revision one that is implemented.
func (d *draft) preferredTo(other *draft) bool {
	if d.revision != other.revision {
		return d.revision > other.revision
	}
	return d.conformance == ConformanceImplemented && other.conformance != ConformanceImplemented
}

// checkRevisions leaves only the newest implemented revision of each module
// implemented. The others can still be imported.
func (c *compiler) checkRevisions() {
	newest := map[string]*draft{}
	for _, d := range c.drafts {
		if best := newest[d.name]; d.conformance == ConformanceImplemented && (best == nil || d.preferredTo(best)) {
			newest[d.name] = d
		}
	}
	for _, d := range c.drafts {
		kept := newest[d.name]
		if d.conformance != ConformanceImplemented || d == kept {
			continue
		}
		d.conformance = ConformanceImportOnly
		diag := diagnosticAt(CodeDuplicateImplementedRevision, Location(d.statement().Pos), "module",
			fmt.Sprintf("module %q is implemented more than once; revision %q is kept", d.name, kept.revision))
		diag.Related = []Location{Location(kept.statement().Pos)}
		c.report(diag)
	}
}

// checkNamespaces reports the modules from index start on whose namespace a
// module before them has.
func (c *compiler) checkNamespaces(start int) {
	first := map[string]*draft{}
	for i, d := range c.drafts {
		other := first[d.namespace]
		if other == nil {
			first[d.namespace] = d
		} else if other.name != d.name && i >= start {
			c.rejectLink(CodeDuplicateModuleNamespace, d.statement().Sub("namespace"),
				fmt.Sprintf("modules %q and %q have the same namespace", other.name, d.name),
				other.statement().Sub("namespace"))
		}
	}
}

// linkIncludes adds the submodules of d. In YANG 1.0 they include those that
// only another submodule includes; YANG 1.1 requires the module to include all.
func (c *compiler) linkIncludes(d *draft) {
	decisive := c.decisiveIncludes(d)
	linked := map[string]*unit{}
	failed := map[string]bool{} // reported once per module
	mismatched := map[string]bool{}
	add := func(st *syntax.Statement) {
		revision := c.includedRevision(st, d)
		key := st.Arg + "@" + revision
		if failed[key] || linked[st.Arg].hasRevision(revision) {
			return
		}
		f := c.includedFile(st, d, linked[st.Arg])
		if f == nil {
			failed[key] = true
			return
		}
		linked[st.Arg] = &unit{file: f, draft: d}
		d.units = append(d.units, linked[st.Arg])
	}
	for i := 0; i < len(d.units); i++ {
		u := d.units[i]
		d.lacksUnit = d.lacksUnit || u.file.gaps.MayLack("include")
		for _, st := range u.file.root.Subs {
			if st.Keyword != "include" {
				continue
			}
			revision, first := c.includedRevision(st, d), decisive[st.Arg]
			if first != nil {
				add(first)
			}
			if first == nil || revision != "" {
				add(st)
			}
			d.lacksUnit = d.lacksUnit || revision == "" && c.includesUnknownRevision(st, d)
			if submodule := linked[st.Arg]; submodule.hasRevision(revision) {
				u.includes = append(u.includes, link[*unit]{st, submodule})
				if written := argument(st, "revision-date"); written != revision && !mismatched[st.Arg+"@"+written] {
					mismatched[st.Arg+"@"+written] = true
					c.reportRevisionMismatch(st, written, submodule)
				}
			}
		}
	}
}

// reportRevisionMismatch reports that the include statement st gets submodule
// instead of the revision it asks for.
func (c *compiler) reportRevisionMismatch(st *syntax.Statement, revision string, submodule *unit) {
	c.rejectLink(CodeIncludeRevisionMismatch, st, fmt.Sprintf("the schema set does not have revision %s of submodule %q; %s is used",
		revision, st.Arg, submodule.file.describeRevision()), submodule.file.root)
	if c.severity(CodeIncludeRevisionMismatch) == SeverityError {
		submodule.draft.lacksUnit = true // what is not found can be in the right revision
	}
}

// describeRevision returns the revision of f for a message.
func (f *sourceFile) describeRevision() string {
	if f.revision == "" {
		return "a file without a revision"
	}
	return "revision " + f.revision
}

// includesUnknownRevision reports whether st, an include statement of d without
// a revision, could mean another file than the one that is used, because of an
// error that is reported: its revision-date is broken, or a file's revision is.
func (c *compiler) includesUnknownRevision(st *syntax.Statement, d *draft) bool {
	s := c.searchSubmodule(st.Arg, "", d)
	if s.found == nil {
		return false
	}
	return s.unreadable != nil && s.unreadable.reported ||
		len(s.matches) > 1 && (st.MayLack("revision-date") || slices.ContainsFunc(s.matches, func(f *sourceFile) bool {
			return f.reported && f.gaps.MayLack("revision")
		}))
}

// hasRevision reports whether u is available and an include with the given
// revision, which can be empty, can refer to it.
func (u *unit) hasRevision(revision string) bool {
	return u != nil && (revision == "" || u.file.revision == revision)
}

// maxRevisionRounds limits how often decisiveIncludes and promote replace their
// choices before they only add to them. Real modules need far fewer rounds.
const maxRevisionRounds = 16

// decisiveIncludes returns the include statements that decide the revisions of
// the submodules of d, by submodule. A submodule that is always included without
// a revision has none.
//
// The revision of one submodule can change which other includes there are, so the
// search starts over until nothing changes. If the choices keep undoing each
// other, those of the last round stay.
func (c *compiler) decisiveIncludes(d *draft) map[string]*syntax.Statement {
	decisive := map[string]*syntax.Statement{}
	for round := 0; ; round++ {
		next := c.explicitIncludes(d, decisive)
		if round >= maxRevisionRounds {
			maps.Copy(next, decisive)
		}
		if maps.EqualFunc(next, decisive, func(a, b *syntax.Statement) bool {
			return c.includedRevision(a, d) == c.includedRevision(b, d)
		}) {
			return next
		}
		decisive = next
	}
}

// explicitIncludes returns an include statement with a revision for each
// submodule of d that has one, when decisive selects the submodule files. Of
// several revisions, one that the module itself includes comes first, then the
// newest. Nothing is reported.
func (c *compiler) explicitIncludes(d *draft, decisive map[string]*syntax.Statement) map[string]*syntax.Statement {
	inModule, inSubmodules := map[string]*syntax.Statement{}, map[string]*syntax.Statement{}
	reached := map[string]bool{}
	files := []*sourceFile{d.units[0].file}
	for i := 0; i < len(files); i++ {
		explicit := inSubmodules
		if i == 0 {
			explicit = inModule
		}
		for _, st := range files[i].root.Subs {
			if st.Keyword != "include" {
				continue
			}
			revision := c.includedRevision(st, d)
			if other := explicit[st.Arg]; revision != "" && (other == nil || revision > c.includedRevision(other, d)) {
				explicit[st.Arg] = st
			}
			if reached[st.Arg] {
				continue
			}
			reached[st.Arg] = true
			selected := ""
			if first := decisive[st.Arg]; first != nil {
				selected = c.includedRevision(first, d)
			}
			f := c.searchSubmodule(st.Arg, selected, d).found
			if f != nil && f.version == files[0].version && d.mayInclude(f) {
				files = append(files, f)
			}
		}
	}
	maps.Copy(inSubmodules, inModule)
	return inSubmodules
}

// mayInclude reports whether f can be part of d if one of its submodules
// includes it. In YANG 1.1 the module must include f as well.
func (d *draft) mayInclude(f *sourceFile) bool {
	return f.version == syntax.Version1 || includes(d.statement(), f.name)
}

// includedFile returns the submodule that the include statement st adds to d, or
// nil after reporting why there is none. other is the revision of the submodule
// that is already part of the module, or nil.
func (c *compiler) includedFile(st *syntax.Statement, d *draft, other *unit) *sourceFile {
	f := c.findSubmodule(st, d)
	version := d.units[0].file.version
	switch {
	case f == nil || !c.accept(f):
	case f.version != version:
		c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("a YANG %s module cannot include the YANG %s submodule %q",
			version, f.version, st.Arg), f.root)
	case other != nil:
		c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("the module already includes revision %q of submodule %q",
			other.file.revision, st.Arg), other.file.root)
	case !d.mayInclude(f):
		if d.mayDefine("include", f.name) {
			break // the include is broken
		}
		c.reportOrphan(f, fmt.Sprintf("module %q does not include its submodule %q", d.name, st.Arg), st)
		if c.severity(CodeOrphanSubmodule) != SeverityError {
			return nil // the module is compiled without it
		}
	default:
		return f
	}
	d.lacksUnit = true
	return nil
}

func includes(root *syntax.Statement, submodule string) bool {
	return slices.ContainsFunc(root.Subs, func(st *syntax.Statement) bool {
		return st.Keyword == "include" && st.Arg == submodule
	})
}

func (c *compiler) reportOrphan(f *sourceFile, message string, related ...*syntax.Statement) {
	d := diagnosticAt(CodeOrphanSubmodule, Location(f.root.Pos), "submodule", message)
	for _, st := range related {
		d.Related = append(d.Related, Location(st.Pos))
	}
	c.report(d)
}

// checkOrphans reports the listed submodules that their module does not
// include. A revision that is not used because of another one is no orphan.
func (c *compiler) checkOrphans() {
	for _, f := range c.submodules.listed {
		if f.root == nil || c.submodules.included[submoduleName{f.belongsTo(), f.name}] || c.lacksIncluderOf(f) {
			continue
		}
		message := fmt.Sprintf("module %q does not include its submodule %q", f.belongsTo(), f.name)
		if c.byName[f.belongsTo()] == nil {
			message = fmt.Sprintf("submodule %q belongs to module %q, which is not in the schema set", f.name, f.belongsTo())
		}
		c.reportOrphan(f, message)
	}
}

// lacksIncluderOf reports whether a file that is not available could include f.
// In YANG 1.0 that can be another submodule.
func (c *compiler) lacksIncluderOf(f *sourceFile) bool {
	return c.broken[f.belongsTo()] || slices.ContainsFunc(c.byName[f.belongsTo()], func(d *draft) bool {
		return f.version == syntax.Version1 && d.lacksUnit || d.mayDefine("include", f.name)
	})
}

// mayDefine reports whether an error in a file of d can be the reason why a
// statement with the given keyword and argument is not found.
func (d *draft) mayDefine(keyword, name string) bool {
	return slices.ContainsFunc(d.units, func(u *unit) bool { return u.file.gaps.MayDefine(keyword, name) })
}

// checkIncludeCycles reports each include statement of a YANG 1.0 module that
// leads back to a submodule on the way to it. YANG 1.1 allows such circles.
func (c *compiler) checkIncludeCycles(d *draft) {
	if d.units[0].file.version != syntax.Version1 {
		return
	}
	findCycles(d.units[:1], func(u *unit) []link[*unit] { return u.includes },
		func(closing *syntax.Statement, others []*syntax.Statement) {
			c.rejectLink(CodeSubmoduleCircularInclude, closing,
				fmt.Sprintf("submodule %q includes itself, directly or through others", closing.Arg), others...)
		})
}

// checkImportCycles does the same for imports. Those of a submodule count as
// imports of its module.
func (c *compiler) checkImportCycles() {
	imports := func(d *draft) []link[*draft] {
		var all []link[*draft]
		for _, u := range d.units {
			all = append(all, u.imports...)
		}
		return all
	}
	findCycles(c.drafts, imports, func(closing *syntax.Statement, others []*syntax.Statement) {
		c.rejectLink(CodeSyntaxError, closing,
			fmt.Sprintf("module %q imports itself, directly or through others", closing.Arg), others...)
	})
}

// findCycles follows links depth first. It calls report for each link that
// closes a circle, with the statements of the other links in the circle, at most
// maxCycleSteps.
func findCycles[T comparable](starts []T, linksOf func(T) []link[T], report func(closing *syntax.Statement, others []*syntax.Statement)) {
	var statements []*syntax.Statement // that lead to the current place
	visited := map[T]bool{}
	onPath := map[T]int{} // the number of statements that lead there from the start
	var visit func(T)
	visit = func(from T) {
		visited[from] = true
		onPath[from] = len(statements)
		for _, l := range linksOf(from) {
			if start, found := onPath[l.target]; found {
				report(l.statement, statements[start:min(len(statements), start+maxCycleSteps)])
			} else if !visited[l.target] {
				statements = append(statements, l.statement)
				visit(l.target)
				statements = statements[:len(statements)-1]
			}
		}
		delete(onPath, from)
	}
	for _, start := range starts {
		if !visited[start] {
			visit(start)
		}
	}
}

// linkImports gives each prefix of u its module.
func (c *compiler) linkImports(u *unit) {
	root := u.file.root
	declared := map[string]*syntax.Statement{}
	declare := func(parent *syntax.Statement, d *draft) {
		st := parent.Sub("prefix")
		if first := declared[st.Arg]; first != nil {
			c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("prefix %q is already in use", st.Arg), first)
			u.prefixes[st.Arg] = nil // names with it can mean either module
			return
		}
		declared[st.Arg] = st
		u.prefixes[st.Arg] = d
	}

	u.prefixes = map[string]*draft{}
	if u.file.isSubmodule() {
		declare(root.Sub("belongs-to"), u.draft)
	} else {
		declare(root, u.draft)
	}
	for _, st := range root.Subs {
		if st.Keyword == "import" {
			declare(st, c.linkImport(st, u))
		}
	}
	if !u.file.isSubmodule() {
		u.draft.publishPrefixes()
	}
}

// publishPrefixes makes the prefixes of the module's own file available after
// compilation.
func (d *draft) publishPrefixes() {
	d.prefixes = map[string]*Module{}
	for prefix, target := range d.units[0].prefixes {
		if target != nil {
			d.prefixes[prefix] = target.Module
		}
	}
}

// linkImport returns the module that the import statement st in u refers to:
// the given revision, or else the newest one. It returns nil if there is none.
// PolicyTolerant uses another revision if there is not the one given.
//
// A YANG 1.0 file imports only one revision of a module. If any of its imports
// of the module gives a revision, it holds for those that give none.
func (c *compiler) linkImport(st *syntax.Statement, u *unit) *draft {
	revision, explicit := c.importedRevision(st, u)
	var target *draft
	for _, d := range c.available(st.Arg, revision) {
		if target == nil || d.preferredTo(target) {
			target = d
		}
	}
	if target == nil {
		if explicit || revision == "" {
			c.rejectMissingModule(st, revision)
		}
		return nil
	}

	if explicit && u.file.version == syntax.Version1 && target.units[0].file.version == syntax.Version11 {
		c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("a YANG 1 %s cannot import the YANG 1.1 module %q by revision",
			u.file.root.Keyword, st.Arg), target.statement())
	}
	if target.name == u.draft.name {
		c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("module %q cannot import itself", target.name))
		return target
	}
	if revision == "" && c.importsUnknownRevision(st, u) {
		return nil
	}
	if explicit && u.file.version == syntax.Version1 {
		for _, other := range u.imports {
			if other.target != target && other.target.name == target.name && other.statement.Sub("revision-date") != nil {
				c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("a YANG 1 %s cannot import several revisions of module %q",
					u.file.root.Keyword, st.Arg), other.statement)
				break
			}
		}
	}
	if written := argument(st, "revision-date"); written != "" && written != target.revision {
		c.rejectLink(CodeImportRevisionMismatch, st, fmt.Sprintf("the schema set does not have revision %s of module %q; %s is used",
			written, st.Arg, target.units[0].file.describeRevision()), target.statement())
		if c.severity(CodeImportRevisionMismatch) == SeverityError {
			return nil // what is not found can be in the right revision
		}
	}
	u.imports = append(u.imports, link[*draft]{st, target})
	return target
}

// importedRevision returns the revision that the import statement st in u gets,
// and whether st gives it itself. It is empty if any will do. That is also so if
// PolicyTolerant does without the one that st gives. In a YANG 1.0 file st then
// gets the one that another import gives, as if it had none itself.
func (c *compiler) importedRevision(st *syntax.Statement, u *unit) (revision string, explicit bool) {
	revision, explicit = u.importedRevision(st)
	if !c.replacesRevision(st.Arg, revision) {
		return revision, explicit
	}
	if u.file.version == syntax.Version1 {
		for _, other := range u.file.root.Subs {
			if other.Keyword != "import" || other.Arg != st.Arg {
				continue
			}
			if given := argument(other, "revision-date"); given != "" && !c.replacesRevision(st.Arg, given) {
				return given, false
			}
		}
	}
	return "", false
}

// replacesRevision reports whether PolicyTolerant uses another revision of a
// module than the given one, because there is only another. It does not if an error
// in a file leaves open which revision that is.
func (c *compiler) replacesRevision(name, revision string) bool {
	if revision == "" || c.policy.Mode != PolicyTolerant || c.broken[name] || len(c.available(name, revision)) > 0 {
		return false
	}
	if c.searchModule(name, revision).found != nil {
		return false
	}
	var files []*sourceFile
	for _, d := range c.byName[name] {
		files = append(files, d.units[0].file)
	}
	files = append(files, c.searchModule(name, "").matches...)
	return len(files) > 0 && !slices.ContainsFunc(files, func(f *sourceFile) bool { return f.gaps.MayDefine("revision", revision) })
}

// importsUnknownRevision reports whether st, an import statement in u without a
// revision, could mean another revision than the newest, because of an error that
// is reported: a file, its revision or a revision-date of the import is broken.
func (c *compiler) importsUnknownRevision(st *syntax.Statement, u *unit) bool {
	available := c.available(st.Arg, "")
	if c.broken[st.Arg] {
		return true
	}
	if len(available) < 2 {
		return false
	}
	return slices.ContainsFunc(available, func(d *draft) bool { return d.units[0].file.gaps.MayLack("revision") }) ||
		slices.ContainsFunc(u.file.root.Subs, func(other *syntax.Statement) bool {
			return other.Keyword == "import" && other.Arg == st.Arg && other.MayLack("revision-date") &&
				(other == st || u.file.version == syntax.Version1)
		})
}

// importedRevision returns the revision that the import statement st in u asks
// for, or an empty string. It is explicit if st gives it itself. In a YANG 1.0
// file it can also be the first that another import of the module gives.
func (u *unit) importedRevision(st *syntax.Statement) (revision string, explicit bool) {
	if revision = argument(st, "revision-date"); revision != "" || u.file.version != syntax.Version1 {
		return revision, revision != ""
	}
	for _, other := range u.file.root.Subs {
		if other.Keyword == "import" && other.Arg == st.Arg && other.Sub("revision-date") != nil {
			return argument(other, "revision-date"), false
		}
	}
	return "", false
}

// available returns the modules with the given name and revision, or with any
// revision if it is empty. All are from the first source that has any.
func (c *compiler) available(name, revision string) []*draft {
	var found []*draft
	for _, d := range c.byName[name] {
		if revision != "" && d.revision != revision {
			continue
		}
		if len(found) > 0 && d.source < found[0].source {
			found = nil
		}
		if len(found) == 0 || d.source == found[0].source {
			found = append(found, d)
		}
	}
	return found
}

// addSearched adds the modules that are imported, but not listed, from the search
// paths or the files that are never implemented. It includes their submodules, and goes on with what they import. The
// modules added are sorted by name and revision, so that their order does not
// depend on that of the set.
func (c *compiler) addSearched() {
	if !c.set.hasUnlistedModules() {
		return
	}
	listed := len(c.drafts)
	var broken []string
	for i := 0; i < len(c.drafts); i++ {
		d := c.drafts[i]
		if i >= listed {
			c.linkIncludes(d)
			c.checkIncludeCycles(d)
		}
		for _, u := range d.units {
			for _, st := range u.file.root.Subs {
				if st.Keyword == "import" && st.Arg != d.name && !c.addImported(st, u) {
					broken = append(broken, st.Arg)
				}
			}
		}
	}
	for _, name := range broken {
		c.broken[name] = true
	}
	slices.SortFunc(c.drafts[listed:], func(a, b *draft) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.revision, b.revision))
	})
	c.checkNamespaces(listed)
}

// addImported adds the module that the import statement st in u refers to, unless
// one that is listed satisfies it. It returns false if an error in a file, which
// is reported, can be the reason why there is none.
func (c *compiler) addImported(st *syntax.Statement, u *unit) bool {
	revision, _ := c.importedRevision(st, u)
	if found := c.available(st.Arg, revision); c.broken[st.Arg] || len(found) > 0 && found[0].source == sourceListed {
		return true
	}
	s := c.searchModule(st.Arg, revision)
	switch {
	case s.found != nil:
		added := slices.ContainsFunc(c.byName[st.Arg], func(d *draft) bool { return d.units[0].file == s.found })
		if !added && c.accept(s.found) {
			d := c.addDraft(s.found, ConformanceImportOnly)
			d.source = sourceSearched
			if slices.Contains(c.set.NeverImplemented, s.found.path) {
				d.source = sourceNeverImplemented
			}
		}
	case s.unreadable != nil:
		return c.accept(s.unreadable)
	case revision != "": // an error hides which revision a file has
		for _, f := range c.searchModule(st.Arg, "").matches {
			if f.gaps.MayDefine("revision", revision) {
				c.accept(f)
				return false
			}
		}
	}
	return true
}

func (c *compiler) rejectMissingModule(st *syntax.Statement, revision string) {
	if c.broken[st.Arg] {
		return // its own problems are reported
	}
	available := c.byName[st.Arg]
	if slices.ContainsFunc(available, func(d *draft) bool { return d.units[0].file.gaps.MayDefine("revision", revision) }) {
		return
	}
	var found []*syntax.Statement
	for _, d := range available {
		found = append(found, d.statement())
	}
	for _, f := range c.searchModule(st.Arg, "").matches {
		if !slices.Contains(found, f.root) {
			found = append(found, f.root)
		}
	}
	if len(found) == 0 {
		where := "the schema set"
		if len(c.set.SearchPaths) > 0 {
			where += " or its search paths"
		}
		c.rejectLink(CodeMissingImport, st, fmt.Sprintf("module %q is not in %s", st.Arg, where))
		return
	}
	c.rejectLink(CodeMissingImport, st, fmt.Sprintf("the schema set does not have revision %s of module %q", revision, st.Arg), found...)
}

// resolve splits a name and returns the module that its prefix stands for,
// which is the module of u if there is no prefix. The module is nil if it is
// not available. ok is false if u does not declare the prefix.
func (u *unit) resolve(name string) (d *draft, local string, ok bool) {
	prefix, local, prefixed := strings.Cut(name, ":")
	if !prefixed {
		return u.draft, name, true
	}
	d, ok = u.prefixes[prefix]
	return d, local, ok
}
