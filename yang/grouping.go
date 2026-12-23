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
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// grouping is a grouping statement under compilation.
type grouping struct {
	definition
	outer    *grouping         // around it, or nil
	sites    []usesSite        // the uses statements anywhere inside it
	links    []link[*grouping] // those that refer to a grouping
	expanded bool              // its content has been compiled
	source   *groupingSource
}

// groupingSource is what the nodes of a grouping keep of it. It does not refer to
// statements, because it lives as long as the schema.
type groupingSource struct {
	name     string
	module   *Module // that defines the grouping
	inSchema bool    // a node of an implemented module comes from it
}

type usesSite struct {
	statement *syntax.Statement
	scope     *scope
}

// addGrouping records the grouping statement st, which stands in s.
func (u *unit) addGrouping(st *syntax.Statement, s *scope, outer *grouping) *grouping {
	g := &grouping{definition: definition{statement: st, scope: s}, outer: outer}
	g.source = &groupingSource{name: st.Arg, module: u.draft.Module}
	u.groupings = append(u.groupings, g)
	u.enterGrouping(g)
	return g
}

// enterGrouping makes g known in its scope. A broken one takes the place of none,
// but leaves open which of the two its name means.
func (u *unit) enterGrouping(g *grouping) {
	enter := func(defs map[string]*grouping) {
		first := defs[g.statement.Arg]
		if first == nil {
			defs[g.statement.Arg] = g
		} else if g.broken {
			first.ambiguous = true
		}
	}
	enter(g.scope.groupings)
	if g.scope.parent == nil {
		enter(u.draft.groupings)
	}
}

// addUses records a uses statement inside g and the groupings around it. g is nil
// outside groupings.
func (g *grouping) addUses(st *syntax.Statement, s *scope) {
	for ; g != nil; g = g.outer {
		g.sites = append(g.sites, usesSite{st, s})
	}
}

// linkGroupings checks the names of all groupings and finds the circles among
// them. The uses statements that close a circle are not expanded.
func (c *compiler) linkGroupings() {
	var all []*grouping
	for _, d := range c.drafts {
		for _, u := range d.units {
			all = append(all, u.groupings...)
		}
	}
	for _, g := range all {
		c.checkGroupingName(g)
	}
	for _, g := range all {
		for _, site := range g.sites {
			if target, _ := c.findGrouping(site.statement, site.scope); target != nil {
				g.links = append(g.links, link[*grouping]{site.statement, target})
			}
		}
	}
	findCycles(all, func(g *grouping) []link[*grouping] { return g.links },
		func(closing *syntax.Statement, others []*syntax.Statement) {
			if c.circular[closing] {
				return // found from a grouping around it
			}
			c.circular[closing] = true
			c.rejectLink(CodeSyntaxError, closing,
				fmt.Sprintf("grouping %q uses itself, directly or through others", closing.Arg), others...)
		})
	c.groupings = usersFirst(all)
}

// usersFirst sorts groupings so that each comes before those that it uses,
// except in circles.
func usersFirst(all []*grouping) []*grouping {
	var sorted []*grouping
	visited := map[*grouping]bool{}
	var visit func(*grouping)
	visit = func(g *grouping) {
		if visited[g] {
			return
		}
		visited[g] = true
		for _, l := range g.links {
			visit(l.target)
		}
		sorted = append(sorted, g)
	}
	for _, g := range slices.Backward(all) {
		visit(g)
	}
	slices.Reverse(sorted)
	return sorted
}

func (c *compiler) checkGroupingName(g *grouping) {
	name := g.statement.Arg
	var top *definition
	if first := g.scope.unit.draft.groupings[name]; first != nil {
		top = &first.definition
	}
	c.checkDefinitionName(&g.definition, top, func(s *scope) *definition {
		if found := s.groupings[name]; found != nil {
			return &found.definition
		}
		return nil
	})
}

// findGrouping returns the grouping that the uses statement st in s names. If
// there is none, or st cannot use it, problem is the diagnostic, unless the cause
// is reported elsewhere.
func (c *compiler) findGrouping(st *syntax.Statement, s *scope) (g *grouping, problem *Diagnostic) {
	reject := func(code DiagnosticCode, message string, related ...Location) (*grouping, *Diagnostic) {
		d := diagnosticAt(code, Location(st.ArgPos), st.Keyword, message)
		d.Related = related
		return nil, &d
	}
	d, name, declared := s.unit.resolve(st.Arg)
	prefix, _, _ := strings.Cut(st.Arg, ":")
	switch {
	case !declared && s.unit.file.gaps.MayDefine("prefix", prefix):
		return nil, nil
	case !declared:
		return reject(CodeSyntaxError, fmt.Sprintf("the prefix of %q is not declared in this file", st.Arg))
	case d == nil:
		return nil, nil
	}
	if d == s.unit.draft {
		for outer := s; outer != nil && g == nil; outer = outer.parent {
			g = outer.groupings[name]
		}
	}
	if g == nil {
		g = d.groupings[name]
	}
	switch {
	case g == nil && (d.lacksUnit || d.mayDefine("grouping", name)):
		return nil, nil
	case g == nil:
		return reject(CodeUnknownGrouping, fmt.Sprintf("grouping %q is not defined", st.Arg))
	case g.ambiguous || g.broken:
		return nil, nil
	case d == s.unit.draft && !s.unit.sees(g.scope.unit):
		if s.unit.mayLackView(g.scope.unit.file, "grouping", name) {
			return nil, nil
		}
		return reject(CodeUnknownGrouping, fmt.Sprintf("grouping %q is defined in %s %.100q, whose definitions a YANG 1 %s can use only if it includes it",
			st.Arg, g.scope.unit.file.root.Keyword, g.scope.unit.file.name, s.unit.file.root.Keyword), Location(g.statement.Pos))
	}
	return g, nil
}

// sees reports whether the definitions at the top level of other, a file of the
// same module, are visible in u. In YANG 1.1 all are. In YANG 1.0 a file sees
// the submodules that it includes itself, and never the module it belongs to.
func (u *unit) sees(other *unit) bool {
	return u == other || u.file.version != syntax.Version1 ||
		other.file.isSubmodule() && u.included()[other.file.name]
}

// groupingOf returns the grouping that the uses statement st in the current scope
// refers to, or nil if it cannot be expanded. That is reported once.
func (c *compiler) groupingOf(st *syntax.Statement) *grouping {
	if c.circular[st] {
		return nil
	}
	g, known := c.uses[placed{st, c.unit}]
	if !known {
		var problem *Diagnostic
		if g, problem = c.findGrouping(st, c.scope); problem != nil {
			c.report(*problem)
		}
		c.uses[placed{st, c.unit}] = g
	}
	return g
}

// expansion is one use of a grouping. It belongs to the nodes that the grouping
// defines, but not to those from the uses statement itself or from a grouping
// used inside.
type expansion struct {
	grouping *groupingSource
	uses     Location   // of the uses statement
	outer    *expansion // that the uses statement is part of, or nil
	depth    int        // number of expansions up to this one
}

// level is the depth of e, or zero for nil.
func (e *expansion) level() int {
	if e == nil {
		return 0
	}
	return e.depth
}

// usesChain returns a new slice with the uses statements that led to e, the
// innermost first.
func (e *expansion) usesChain() []Location {
	var chain []Location
	for ; e != nil; e = e.outer {
		chain = append(chain, e.uses)
	}
	return chain
}

// commonExpansion returns the innermost expansion that a and b are both part of,
// or nil.
func commonExpansion(a, b *expansion) *expansion {
	for a != b {
		if a.level() >= b.level() {
			a = a.outer
		} else {
			b = b.outer
		}
	}
	return a
}

// Provenance tells how a node came into the schema. Its zero value belongs to a
// node written directly in a module or submodule.
type Provenance struct {
	Grouping       string     // the innermost grouping that defines the node
	GroupingModule *Module    // the module of that grouping
	UsesChain      []Location // the uses statements that led to the node, innermost first

	// AugmentingModule is the module with the top-level augment that added the node
	// or a node around it, or nil. It is the module of the node itself.
	AugmentingModule *Module

	// Deviations has the deviations of the node itself, in the order in which they
	// were applied.
	Deviations []AppliedDeviation

	// Extensions has those of the grouping, uses and augment statements that added
	// the node itself, the innermost first. Those of the nodes around it count for
	// them only.
	Extensions []ProvenanceExtension
}

// Provenance returns which grouping the node was expanded from. A node written in
// an augment inside a uses statement comes from what is around that statement.
func (n *node) Provenance() Provenance {
	p := Provenance{Extensions: slices.Clone(n.attachments().added)}
	if n.expansion != nil {
		p.Grouping, p.GroupingModule, p.UsesChain = n.expansion.grouping.name, n.expansion.grouping.module, n.expansion.usesChain()
	}
	if n.deviation != nil {
		p.Deviations = slices.Clone(n.deviation.applied)
	}
	for at := n; ; at = at.parent.sealedNode() {
		if at.augmented {
			p.AugmentingModule = at.module
		}
		if at.augmented || at.parent == nil {
			return p
		}
	}
}

// maxDepth limits how deep nodes and uses statements are nested when a grouping
// is expanded, like the nesting of statements in a file. Only the first uses
// statement beyond it is reported, and the first that concerns the schema.
const maxDepth = 1000

// expandUses returns the nodes that the uses statement st adds below parent.
// They are new nodes, so that what changes them does not affect another use.
func (c *compiler) expandUses(st *syntax.Statement, parent Node) []Node {
	g := c.groupingOf(st)
	if g != nil && c.depth >= maxDepth {
		if !c.tooDeep || c.inSchema() && !c.usedDeep {
			c.rejectStatement(st, fmt.Sprintf("groupings are nested deeper than %d levels", maxDepth))
			c.tooDeep, c.usedDeep = true, c.inSchema()
		}
		g = nil
	}
	if g == nil {
		c.incomplete[placeOf(parent, c.module)] = true
		return nil
	}
	c.depth++
	defer func() { c.depth-- }()
	nodes := c.buildGrouping(g, parent, &expansion{
		grouping: g.source,
		uses:     Location(st.Pos),
		outer:    c.expansion,
		depth:    c.expansion.level() + 1,
	})
	c.addConditions(st, nodes)
	c.addProvided(nodes, slices.Concat(c.provide(ExtensionFromGrouping, g.statement, g.scope.unit), c.provide(ExtensionFromUses, st, c.unit)))
	if len(nodes) == 0 {
		c.checkConditions(st)
	}
	c.buildIfFeatures(st, c.unit) // the grouping can be empty
	for _, sub := range st.Dropped("refine") {
		c.refineBroken(sub, nodes, parent)
	}
	var augments []*syntax.Statement
	for _, sub := range st.Subs {
		switch sub.Keyword {
		case "refine":
			c.refine(sub, nodes, parent)
		case "augment":
			augments = append(augments, sub)
		}
	}
	lacksAugment := c.unit.mayLack(st, "augment")
	c.augmentUses(augments, nodes, parent, lacksAugment)
	if lacksAugment {
		c.markIncomplete(nodes)
	}
	return nodes
}

// markIncomplete records that any of nodes and those below can lack children.
func (c *compiler) markIncomplete(nodes []Node) {
	for _, n := range nodes {
		if b := branchOf(n); b != nil {
			c.incomplete[placeOf(n, nil)] = true
			c.markIncomplete(b.schema.nodes)
		}
	}
}

// buildGrouping builds the nodes of g below parent. Names in g have the meaning
// that they have where g is defined.
func (c *compiler) buildGrouping(g *grouping, parent Node, e *expansion) []Node {
	unit, scope, outer := c.unit, c.scope, c.expansion
	defer func() { c.unit, c.scope, c.expansion = unit, scope, outer }()
	c.unit, c.scope, c.expansion = g.scope.unit, g.scope, e
	g.expanded = true
	if c.inSchema() {
		g.source.inSchema = true
	}
	return c.buildNodes(g.statement, parent)
}

// recordGroupingFault records that the error with the given index in c.diags was
// found in the current expansion, for the cause that reportWithin got. It counts
// only if a node of the schema comes from the grouping of the outermost expansion
// concerned. The same error can be found for several groupings, because modules can
// share a file; then it counts if it does for one of them. An error that is found
// outside of groupings always counts and is not recorded.
func (c *compiler) recordGroupingFault(index int, cause *expansion) {
	var source *groupingSource
	switch {
	case c.unused: // what is wrong with a used grouping has been reported
	case cause != nil:
		source = cause.grouping
	case c.expansion != nil:
		outermost := c.expansion
		for outermost.outer != nil {
			outermost = outermost.outer
		}
		source = outermost.grouping
	default:
		return
	}
	if faults := c.groupingFaults[index]; !slices.Contains(faults, source) {
		c.groupingFaults[index] = append(faults, source)
	}
}

// tolerateUnused turns the errors in groupings from which nothing in the schema
// comes into warnings. This has to wait for the end, because an error is reported
// for the first use only, which can be in an import-only module.
func (c *compiler) tolerateUnused() {
	if c.policy.Mode != PolicyTolerant {
		return
	}
	for index, sources := range c.groupingFaults {
		if slices.ContainsFunc(sources, func(s *groupingSource) bool { return s != nil && s.inSchema }) {
			continue
		}
		d := &c.diags[index]
		d.Message = fmt.Sprintf("%s (%s in a grouping that nothing in the schema uses)", d.Message, d.Code)
		d.Code = CodeFaultInUnusedGrouping
		d.Severity = c.severity(d.Code)
	}
}

// checkUnusedGroupings compiles the groupings that no node comes from, to report
// what is wrong with them. A grouping that only another unused one uses is
// checked as part of that.
func (c *compiler) checkUnusedGroupings() {
	c.unused = true
	for _, g := range c.groupings {
		if g.expanded {
			continue
		}
		c.forgetNodes()
		c.module = g.scope.unit.draft.Module
		var top branch
		top.schema.nodes = c.buildGrouping(g, nil, nil)
		c.checkNames(top.schema.nodes, names{})
		c.finishBranch(&top, configuration)
		c.compileExpressions(top.schema.nodes)
		c.resolveUnusedLeafrefs(&top)
		c.checkNodes(top.schema.nodes)
	}
	c.expansion = nil
}
