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
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// finish completes the nodes of all modules once every node is in place, and
// makes those of implemented modules the top level of the schema.
func (c *compiler) finish() {
	var top []Node
	topNames := names{}
	for _, d := range c.drafts {
		if d.conformance == ConformanceImportOnly {
			c.checkNames(d.top.schema.nodes, names{})
			c.finishBranch(&d.top, configuration)
			c.compileExpressions(d.top.schema.nodes)
			c.checkNodes(d.top.schema.nodes)
			d.top = branch{} // checked, but not part of the schema
			continue
		}
		c.checkNames(d.top.schema.nodes, topNames)
		c.finishBranch(&d.top, configuration)
		c.compileExpressions(d.top.schema.nodes)
		top = append(top, d.top.schema.nodes...)
	}
	c.schema.schema = newChildren(top)
	c.schema.data = dataView(c.schema.schema)
	c.schema.modules, c.schema.byName, c.schema.byNamespace = c.indexModules()
}

// indexModules returns the modules in schema set order, and the one that a
// lookup finds for each name and namespace: the implemented module, or else the
// newest revision. Of different modules with one namespace, the first counts.
func (c *compiler) indexModules() (modules []*Module, byName, byNamespace map[string]*Module) {
	byName, byNamespace = map[string]*Module{}, map[string]*Module{}
	enter := func(index map[string]*Module, key string, m *Module) {
		found := index[key]
		switch {
		case found == nil:
			index[key] = m
		case found.conformance != m.conformance:
			if m.conformance == ConformanceImplemented {
				index[key] = m
			}
		case found.name == m.name && m.revision > found.revision:
			index[key] = m
		}
	}
	for _, d := range c.drafts {
		modules = append(modules, d.Module)
		enter(byName, d.name, d.Module)
		enter(byNamespace, d.namespace, d.Module)
	}
	return modules, byName, byNamespace
}

// dataView returns the data nodes in schema. It replaces each choice and case,
// whose own Data View is complete, by the nodes inside, and leaves out RPCs,
// actions and notifications.
func dataView(schema children) children {
	flat := true
	var nodes []Node
	for _, n := range schema.nodes {
		if n.sealedNode().inDataView() {
			nodes = append(nodes, n)
			continue
		}
		flat = false
		if n.sealedNode().inParentScope() {
			nodes = append(nodes, branchOf(n).data.nodes...)
		}
	}
	if flat {
		return schema
	}
	return newChildren(nodes)
}

// inheritedConfig is what nodes inherit for their config property.
type inheritedConfig struct {
	config  bool
	state   *expansion // with the statement that makes config false, if one does
	ignored bool       // config statements have no meaning here
}

var (
	configuration = inheritedConfig{config: true}
	// inOperation holds for RPCs, actions, notifications and all nodes in them,
	// which are never part of a datastore. A config statement there is ignored
	// (RFC 6020 §7.13.2, §7.13.3, §7.14; RFC 7950 §7.14.2, §7.14.3, §7.16).
	inOperation = inheritedConfig{ignored: true}
)

// finishBranch completes the nodes below b.
func (c *compiler) finishBranch(b *branch, inherited inheritedConfig) {
	b.schema = newChildren(b.schema.nodes)
	for _, child := range b.schema.nodes {
		n := child.sealedNode()
		below := inherited
		if n.startsOperation() {
			below = inOperation
		} else if property := c.property(child, "config"); property.statement != nil && !inherited.ignored {
			below.config = property.statement.Arg == "true"
			if below.config && !inherited.config {
				c.expansion = property.expansion
				c.reportWithin(c.about(child, diagnosticAt(CodeSyntaxError, Location(property.statement.ArgPos), "config",
					"a node below state data cannot be configuration")), commonExpansion(property.expansion, inherited.state))
			}
			if !below.config && inherited.config {
				below.state = property.expansion
			}
		}
		n.config = below.config
		n.ifFeatures = c.nodeConditions(child)
		if inside := branchOf(child); inside != nil {
			if !n.inParentScope() {
				c.checkNames(inside.schema.nodes, names{})
			}
			c.finishBranch(inside, below)
		}
		switch n := child.(type) {
		case *List:
			c.resolveKeys(n)
			c.resolveUniques(n)
		case *Choice:
			c.resolveDefaultCase(n)
		}
	}
	b.data = dataView(b.schema)
}

// property returns the statement with the given keyword that holds for n: one in
// a refine or deviation, or else the substatement of n. The statement is nil if there is none.
func (c *compiler) property(n Node, keyword string) origin {
	if refined, ok := c.refined[nodeName{n, keyword}]; ok {
		return refined
	}
	property := c.origins[n]
	if property.statement != nil { // nil for an implicit case
		property.statement = property.statement.Sub(keyword)
	}
	return property
}

// names records which node has each name in one identifier namespace.
type names map[childKey]Node

// checkNames reports each of nodes whose name is taken in scope, and adds the
// others. The nodes inside a choice are in the same scope as the choice itself;
// only the names of its cases are separate.
func (c *compiler) checkNames(nodes []Node, scope names) {
	for _, n := range nodes {
		if !c.claimName(n, scope) {
			continue
		}
		if choice, ok := n.(*Choice); ok {
			cases := names{}
			for cs := range choice.Cases() {
				if c.claimName(cs, cases) {
					c.checkNames(cs.schema.nodes, scope)
				}
			}
		}
	}
}

func (c *compiler) claimName(n Node, scope names) bool {
	first, taken := scope[keyOf(n)]
	if !taken {
		scope[keyOf(n)] = n
		return true
	}
	written := n
	if cs, ok := n.(*Case); ok && cs.implicit {
		written = cs.schema.nodes[0]
	}
	d := diagnosticAt(CodeDuplicateChildName, n.Location(), c.origins[written].statement.Keyword,
		fmt.Sprintf("node %q is already defined here", n.Name()))
	c.expansion = n.sealedNode().expansion
	other := first.sealedNode().expansion
	cause := commonExpansion(c.expansion, other)
	d = c.about(n, d)
	d.Related = append([]Location{first.Location()}, other.usesChain()[:other.level()-cause.level()]...)
	c.reportWithin(d, cause)
	return false
}

func (c *compiler) resolveKeys(list *List) {
	key := c.property(list, "key")
	st := key.statement
	if st == nil {
		return
	}
	c.expansion = key.expansion
	for _, name := range strings.Fields(st.Arg) {
		found, known := c.findDescendant(key, list.module, list, &list.schema, name)
		if !known {
			continue
		}
		leaf, ok := found.(*Leaf)
		switch {
		case !ok:
			c.rejectName(st, name, list, found, fmt.Sprintf("key %q is not a child leaf of list %q", name, list.name))
		case leaf.key:
			c.report(c.about(list, diagnosticAt(CodeSyntaxError, Location(st.ArgPos), st.Keyword, fmt.Sprintf("key %q is repeated", name))))
		default:
			leaf.key = true
			list.keys = append(list.keys, leaf)
		}
	}
}

func (c *compiler) resolveUniques(list *List) {
	for _, property := range c.statementsOf(list, "unique") {
		st := property.statement
		c.expansion = property.expansion
		unique := &Unique{raw: st.Arg}
		for _, path := range strings.Fields(st.Arg) {
			found, known := c.findDescendant(property, list.module, list, &list.schema, path)
			if leaf, ok := found.(*Leaf); ok {
				unique.leaves = append(unique.leaves, leaf)
			} else if known {
				c.rejectName(st, path, list, found, fmt.Sprintf("%q does not lead to a leaf of list %q", path, list.name))
			}
		}
		list.uniques = append(list.uniques, unique)
	}
}

func (c *compiler) resolveDefaultCase(choice *Choice) {
	property := c.property(choice, "default")
	st := property.statement
	if st == nil {
		return
	}
	c.expansion = property.expansion
	if cs, ok := choice.SchemaChild(choice.Namespace(), st.Arg).(*Case); ok {
		choice.defaultCase = cs
	} else if !c.mayLack(placeOf(choice, nil), st.Arg) {
		c.rejectName(st, st.Arg, choice, nil, fmt.Sprintf("choice %q has no case %q", choice.name, st.Arg))
	}
}

// rejectName reports path, a name in st, a property of n, that does not refer to a
// suitable node. found is the node of the wrong kind that has the name, or nil
// if there is none. Nothing is reported if the module lacks a submodule or nodes
// that could make the name valid.
func (c *compiler) rejectName(st *syntax.Statement, path string, n, found Node, message string) {
	if d := c.draftOf(n.Module()); d.lacksNodes && !c.unused || d.lacksUnit {
		return
	}
	d := c.about(n, diagnosticAt(CodeUnknownChildName, Location(st.ArgPos), st.Keyword, message))
	if found != nil {
		d.Code = CodeSyntaxError
	} else {
		d.Related = c.removalsOnPath(n, path)
	}
	c.report(d)
}

func (c *compiler) rejectArgument(st *syntax.Statement, message string) {
	c.report(diagnosticAt(CodeSyntaxError, Location(st.ArgPos), st.Keyword, message))
}

// findDescendant follows path, a descendant schema node identifier in the
// argument of at, from the nodes in children, which are below parent and part of
// module; parent is nil at the top level. The node is nil if the path does not
// lead to one. known is false if the reason can be another error. A prefix that is not declared is reported here.
//
// The prefix of the file's own module stands for module, because that is where
// the nodes of a grouping belong once it is expanded. Only in a property that a
// deviation states does it stand for the deviating module.
func (c *compiler) findDescendant(at origin, module *Module, parent Node, below *children, path string) (n Node, known bool) {
	for _, step := range strings.Split(path, "/") {
		owner, name := module, step
		if strings.Contains(step, ":") {
			d, local, ok := c.resolve(at.unit, at.statement, step)
			if !ok {
				return nil, false
			}
			name = local
			if d != at.unit.draft || c.deviating[at.statement] {
				owner = c.implemented(d).Module
			}
		}
		if n != nil {
			inside := branchOf(n)
			if inside == nil {
				return nil, !c.incomplete[placeOf(n, nil)]
			}
			parent, below = n, &inside.schema
			below.addIndex()
		}
		if n = below.get(owner.namespace, name); n == nil {
			return nil, !c.mayLack(placeOf(parent, owner), name)
		}
	}
	return n, true
}

// mayLack reports whether the reason that p has no child with the given name can
// be an error.
func (c *compiler) mayLack(p place, name string) bool {
	return c.incomplete[p] || c.absent[childName{p, name}]
}

func (c *compiler) draftOf(m *Module) *draft {
	for _, d := range c.byName[m.name] {
		if d.Module == m {
			return d
		}
	}
	return nil // not reached: every module has a draft
}
