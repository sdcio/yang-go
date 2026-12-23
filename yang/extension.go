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
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/grammar"
	"github.com/sdcio/yang-go/internal/syntax"
)

// ExtensionDef is an extension that a module defines. Its fields must not be
// changed. If a schema has several revisions of a module, each has its own
// definitions.
type ExtensionDef struct {
	Name        string
	Module      *Module
	Argument    string // the name of the argument; empty if the extension takes none
	YinElement  bool
	Description string
	Reference   string
	Status      Status
	Location    Location
}

// ExtensionInstance is one use of an extension. Its fields must not be changed,
// because the nodes of a grouping share it.
type ExtensionInstance struct {
	Name          string        // as written, with its prefix
	Def           *ExtensionDef // nil if CodeUnknownExtension is reported
	Argument      string
	HasArgument   bool
	Substatements []RawStatement
	Location      Location
}

// ProvenanceExtension is an extension in a statement that added a node.
type ProvenanceExtension struct {
	Source   ExtensionSource
	Instance *ExtensionInstance
}

// ExtensionSource is the kind of statement that a ProvenanceExtension stands in.
type ExtensionSource uint8

const (
	ExtensionFromGrouping ExtensionSource = iota + 1
	ExtensionFromUses
	ExtensionFromAugment
)

// attachments holds what most nodes lack. Nodes share it, so it is replaced and
// never changed.
type attachments struct {
	extensions []*ExtensionInstance
	added      []ProvenanceExtension // from the statements that added the node directly, innermost first
	source     *RawStatement         // nil unless the source is retained
}

// attachments returns the zero value if n has none.
func (n *node) attachments() attachments {
	if n.attached == nil {
		return attachments{}
	}
	return *n.attached
}

func (n *node) Extensions() iter.Seq[*ExtensionInstance] {
	return slices.Values(n.attachments().extensions)
}

func (n *node) Statement() *RawStatement { return n.attachments().source }

func (n *node) setExtensions(extensions []*ExtensionInstance) {
	changed := n.attachments()
	changed.extensions = extensions
	n.attached = &changed
}

// extension is an extension statement under compilation.
type extension struct {
	statement *syntax.Statement
	unit      *unit
	ambiguous bool // its name is defined twice in the module
	compiled  *ExtensionDef
}

// extensionName identifies an extension whatever its prefix is, and in every
// revision of its module.
type extensionName struct{ module, name string }

// extensionRecords holds what is known about extensions only during compilation.
type extensionRecords struct {
	within   map[placed][]*ExtensionInstance      // the extensions directly in a statement
	names    map[*ExtensionInstance]extensionName // also of those without a definition
	attached map[placed]*attachments              // what all nodes of a statement start with
	rejected map[badExtension]bool                // findings that are reported
}

// badExtension is a finding about an extension statement. Modules that share the
// file can have different ones.
type badExtension struct {
	statement *syntax.Statement
	code      DiagnosticCode
}

func newExtensionRecords() extensionRecords {
	return extensionRecords{
		map[placed][]*ExtensionInstance{}, map[*ExtensionInstance]extensionName{}, map[placed]*attachments{}, map[badExtension]bool{},
	}
}

// resolveExtensions compiles the extension definitions of all modules and checks
// every use of an extension, wherever it stands.
func (c *compiler) resolveExtensions() {
	for _, d := range c.drafts {
		c.collectExtensions(d)
	}
	for _, d := range c.drafts {
		for _, u := range d.units {
			c.checkExtensions(u.file.root, u, false)
			d.Module.extensions = append(d.Module.extensions, c.extensionsIn(u.file.root, u)...)
		}
	}
}

// collectExtensions records the extensions that d defines. All files of a module
// share one set of names.
func (c *compiler) collectExtensions(d *draft) {
	d.extensions = map[string]*extension{}
	for _, u := range d.units {
		for _, st := range u.file.root.Subs {
			if st.Keyword != "extension" {
				continue
			}
			def := &ExtensionDef{
				Name:        st.Arg,
				Module:      d.Module,
				Argument:    argument(st, "argument"),
				Status:      statuses[argument(st, "status")],
				Description: argument(st, "description"),
				Reference:   argument(st, "reference"),
				Location:    Location(st.Pos),
			}
			if name := st.Sub("argument"); name != nil {
				def.YinElement = argument(name, "yin-element") == "true"
			}
			d.Module.extensionDefs = append(d.Module.extensionDefs, def)
			if first := d.extensions[st.Arg]; first != nil {
				c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("extension %q is already defined", st.Arg), first.statement)
				first.ambiguous = true
				continue
			}
			d.extensions[st.Arg] = &extension{statement: st, unit: u, compiled: def}
		}
	}
}

// checkExtensions checks the extension statements below st, a statement of u.
// inside tells that st is part of an extension or is one.
//
// What an extension contains must be YANG statements and extensions (RFC 6020 §7.17,
// RFC 7950 §7.19), so those in it are checked too. There are two exceptions. Below
// statements that can declare prefixes, such as a module, a prefix can have another
// meaning than in the file. And nothing is known about the content of statements
// that are not part of YANG, which the grammar of YANG 1.0 allows here.
func (c *compiler) checkExtensions(st *syntax.Statement, u *unit, inside bool) {
	if inside && mayDeclarePrefixes(st) {
		return
	}
	for _, sub := range st.Subs {
		switch {
		case sub.IsExtension():
			c.checkExtension(sub, u)
			c.checkExtensions(sub, u, true)
		case !inside || grammar.IsStatement(sub.Keyword):
			c.checkExtensions(sub, u, inside)
		}
	}
}

func mayDeclarePrefixes(st *syntax.Statement) bool {
	return slices.ContainsFunc([]string{"prefix", "import", "belongs-to"}, func(keyword string) bool {
		return st.Sub(keyword) != nil || st.MayLack(keyword)
	})
}

// checkExtension reports what is wrong with st, which uses an extension in u. A
// file that is part of several revisions of a module is reported once.
func (c *compiler) checkExtension(st *syntax.Statement, u *unit) {
	found, problem := c.findExtension(st, u)
	if problem == nil && found != nil {
		problem = found.checkArgument(st)
	}
	if problem == nil {
		return
	}
	if key := (badExtension{st, problem.Code}); !c.extensions.rejected[key] {
		c.extensions.rejected[key] = true
		c.report(*problem)
	}
}

// findExtension returns the extension that st uses in u. If there is none, or u
// cannot use it, problem is the diagnostic, unless the cause is reported elsewhere.
func (c *compiler) findExtension(st *syntax.Statement, u *unit) (found *extension, problem *Diagnostic) {
	reject := func(code DiagnosticCode, message string) (*extension, *Diagnostic) {
		d := diagnosticAt(code, Location(st.Pos), st.Keyword, message)
		return nil, &d
	}
	d, name, declared := u.resolve(st.Keyword)
	prefix, _, _ := strings.Cut(st.Keyword, ":")
	switch {
	case !declared && !u.file.gaps.MayDefine("prefix", prefix):
		return reject(CodeSyntaxError, fmt.Sprintf("the prefix of %q is not declared in this file", st.Keyword))
	case d == nil:
		return nil, nil
	}
	found = d.extensions[name]
	switch {
	case found == nil && (d.lacksUnit || d.mayDefine("extension", name)):
		return nil, nil
	case found == nil:
		return reject(CodeUnknownExtension, fmt.Sprintf("extension %q is not defined", st.Keyword))
	case found.ambiguous:
		return nil, nil
	case d == u.draft && !u.sees(found.unit):
		owner := found.unit.file
		if u.mayLackView(owner, "extension", name) {
			return nil, nil
		}
		_, problem = reject(CodeUnknownExtension, u.invisible("extension", st.Keyword, owner))
		problem.Related = []Location{Location(found.statement.Pos)}
		return nil, problem
	}
	return found, nil
}

// checkArgument returns a diagnostic if st, which uses e, has an argument and e
// takes none, or the other way round.
func (e *extension) checkArgument(st *syntax.Statement) *Diagnostic {
	takesOne := e.compiled.Argument != ""
	if st.HasArg == takesOne || st.BadArg || e.statement.MayLack("argument") {
		return nil
	}
	pos, message := st.ArgPos, fmt.Sprintf("extension %q takes no argument", st.Keyword)
	if takesOne {
		pos, message = st.Pos, fmt.Sprintf("extension %q requires an argument", st.Keyword)
	}
	d := diagnosticAt(CodeSyntaxError, Location(pos), st.Keyword, message)
	d.Related = []Location{e.compiled.Location}
	return &d
}

// extensionsIn returns the extensions directly in st, a statement of u. They are
// shared, so the result must not be changed. Nothing is reported.
func (c *compiler) extensionsIn(st *syntax.Statement, u *unit) []*ExtensionInstance {
	if !slices.ContainsFunc(st.Subs, (*syntax.Statement).IsExtension) {
		return nil
	}
	key := placed{st, u}
	instances, known := c.extensions.within[key]
	if known {
		return instances
	}
	for _, sub := range st.Subs {
		if sub.IsExtension() {
			instances = append(instances, c.buildExtension(sub, u))
		}
	}
	c.extensions.within[key] = instances
	return instances
}

func (c *compiler) buildExtension(st *syntax.Statement, u *unit) *ExtensionInstance {
	instance := &ExtensionInstance{Name: st.Keyword, Argument: st.Arg, HasArgument: st.HasArg, Location: Location(st.Pos)}
	if found, _ := c.findExtension(st, u); found != nil {
		instance.Def = found.compiled
	}
	if raw := c.sources[st]; raw != nil {
		instance.Substatements = raw.Substatements
	} else {
		instance.Substatements = rawSubstatements(st)
	}
	if d, name, _ := u.resolve(st.Keyword); d != nil {
		c.extensions.names[instance] = extensionName{d.name, name}
	}
	return instance
}

// attach returns what a node has that st, a statement of the current unit, defines.
// It is nil if there is nothing.
func (c *compiler) attach(st *syntax.Statement) *attachments {
	extensions, source := c.extensionsIn(st, c.unit), c.sources[st]
	if extensions == nil && source == nil {
		return nil
	}
	key := placed{st, c.unit}
	if c.extensions.attached[key] == nil {
		c.extensions.attached[key] = &attachments{extensions: extensions, source: source}
	}
	return c.extensions.attached[key]
}

// refineExtensions adds the extensions in the refine statement st to those of n.
func (c *compiler) refineExtensions(st *syntax.Statement, n Node) {
	if added := c.extensionsIn(st, c.unit); added != nil {
		common := n.sealedNode()
		common.setExtensions(slices.Concat(common.attachments().extensions, added))
	}
}

// deviateExtensions applies the extensions in the deviate statement st to n. Only
// the definition of an extension could say which changes are valid, so all are.
func (d *deviations) deviateExtensions(st *syntax.Statement, n Node) {
	stated := d.extensionsIn(st, d.unit)
	if stated == nil {
		return
	}
	common := n.sealedNode()
	// without returns the extensions of n except those that match one in st.
	without := func(match func(own, other *ExtensionInstance) bool) []*ExtensionInstance {
		return slices.DeleteFunc(slices.Clone(common.attachments().extensions), func(own *ExtensionInstance) bool {
			return slices.ContainsFunc(stated, func(other *ExtensionInstance) bool { return match(own, other) })
		})
	}
	same := func(a, b *ExtensionInstance) bool { return d.extensions.names[a] == d.extensions.names[b] }
	switch st.Arg {
	case "add":
		common.setExtensions(slices.Concat(common.attachments().extensions, stated))
	case "replace":
		common.setExtensions(append(without(same), stated...))
	case "delete":
		common.setExtensions(without(func(a, b *ExtensionInstance) bool {
			return same(a, b) && a.HasArgument == b.HasArgument && a.Argument == b.Argument
		}))
	}
}

// provide returns the extensions in st, a statement of u of the given kind, for the
// nodes that it adds.
func (c *compiler) provide(source ExtensionSource, st *syntax.Statement, u *unit) []ProvenanceExtension {
	var provided []ProvenanceExtension
	for _, instance := range c.extensionsIn(st, u) {
		provided = append(provided, ProvenanceExtension{source, instance})
	}
	return provided
}

// addProvided records provided for nodes, behind what statements further inside
// have added.
func (c *compiler) addProvided(nodes []Node, provided []ProvenanceExtension) {
	if len(provided) == 0 {
		return
	}
	changed := map[*attachments]*attachments{} // so that nodes still share what they shared
	for _, n := range nodes {
		common := n.sealedNode()
		if changed[common.attached] == nil {
			with := common.attachments()
			if with.added == nil {
				with.added = provided
			} else {
				with.added = slices.Concat(with.added, provided)
			}
			changed[common.attached] = &with
		}
		common.attached = changed[common.attached]
	}
}
