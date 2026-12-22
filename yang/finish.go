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
			c.finishBranch(&d.top, true)
			d.top = branch{} // checked, but not part of the schema
			continue
		}
		c.checkNames(d.top.schema.nodes, topNames)
		c.finishBranch(&d.top, true)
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

// dataView replaces the choices and cases in schema, whose own Data View is
// complete, by their data nodes.
func dataView(schema children) children {
	flat := true
	var nodes []Node
	for _, n := range schema.nodes {
		if n.sealedNode().inDataView() {
			nodes = append(nodes, n)
			continue
		}
		flat = false
		nodes = append(nodes, n.(BranchNode).sealedBranch().data.nodes...)
	}
	if flat {
		return schema
	}
	return newChildren(nodes)
}

// finishBranch completes the nodes below b. They inherit config.
func (c *compiler) finishBranch(b *branch, config bool) {
	b.schema = newChildren(b.schema.nodes)
	for _, child := range b.schema.nodes {
		n := child.sealedNode()
		n.config = config
		if st := c.property(child, "config"); st != nil {
			n.config = st.Arg == "true"
			if n.config && !config {
				c.rejectArgument(st, "a node below state data cannot be configuration")
			}
		}
		if below, ok := child.(BranchNode); ok {
			if n.inDataView() {
				c.checkNames(below.sealedBranch().schema.nodes, names{})
			}
			c.finishBranch(below.sealedBranch(), n.config)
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

// property returns the substatement of n with the given keyword, or nil.
func (c *compiler) property(n Node, keyword string) *syntax.Statement {
	if st := c.origins[n].statement; st != nil {
		return st.Sub(keyword)
	}
	return nil // an implicit case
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
	d.Related = []Location{first.Location()}
	c.report(d)
	return false
}

func (c *compiler) resolveKeys(list *List) {
	st := c.property(list, "key")
	if st == nil {
		return
	}
	for _, name := range strings.Fields(st.Arg) {
		found, known := c.findDescendant(st, list, name)
		if !known {
			continue
		}
		leaf, ok := found.(*Leaf)
		switch {
		case !ok:
			c.rejectName(st, list, found, fmt.Sprintf("key %q is not a child leaf of list %q", name, list.name))
		case leaf.key:
			c.rejectArgument(st, fmt.Sprintf("key %q is repeated", name))
		default:
			leaf.key = true
			list.keys = append(list.keys, leaf)
		}
	}
}

func (c *compiler) resolveUniques(list *List) {
	for _, st := range c.origins[list].statement.Subs {
		if st.Keyword != "unique" {
			continue
		}
		unique := &Unique{raw: st.Arg}
		for _, path := range strings.Fields(st.Arg) {
			found, known := c.findDescendant(st, list, path)
			if leaf, ok := found.(*Leaf); ok {
				unique.leaves = append(unique.leaves, leaf)
			} else if known {
				c.rejectName(st, list, found, fmt.Sprintf("%q does not lead to a leaf of list %q", path, list.name))
			}
		}
		list.uniques = append(list.uniques, unique)
	}
}

func (c *compiler) resolveDefaultCase(choice *Choice) {
	st := c.property(choice, "default")
	if st == nil {
		return
	}
	if cs, ok := choice.SchemaChild(choice.Namespace(), st.Arg).(*Case); ok {
		choice.defaultCase = cs
	} else {
		c.rejectName(st, choice, nil, fmt.Sprintf("choice %q has no case %q", choice.name, st.Arg))
	}
}

// rejectName reports a name in st, a property of n, that does not refer to a
// suitable node. found is the node of the wrong kind that has the name, or nil
// if there is none. Nothing is reported if the module lacks a submodule or nodes
// that could make the name valid.
func (c *compiler) rejectName(st *syntax.Statement, n, found Node, message string) {
	if d := c.origins[n].unit.draft; d.lacksNodes || d.lacksUnit {
		return
	}
	if found != nil {
		c.rejectArgument(st, message)
		return
	}
	c.report(diagnosticAt(CodeUnknownChildName, Location(st.ArgPos), st.Keyword, message))
}

func (c *compiler) rejectArgument(st *syntax.Statement, message string) {
	c.report(diagnosticAt(CodeSyntaxError, Location(st.ArgPos), st.Keyword, message))
}

// findDescendant follows path, a descendant schema node identifier in the
// argument of st, from list. The node is nil if the path does not lead to one.
// known is false if a prefix has no known module, which is reported.
func (c *compiler) findDescendant(st *syntax.Statement, list *List, path string) (n Node, known bool) {
	n = list
	for _, step := range strings.Split(path, "/") {
		namespace, name := list.Namespace(), step
		if strings.Contains(step, ":") {
			d, local, ok := c.resolve(c.origins[list].unit, st, step)
			if !ok {
				return nil, false
			}
			namespace, name = d.namespace, local
		}
		if parent, ok := n.(BranchNode); ok {
			n = parent.SchemaChild(namespace, name)
		} else {
			n = nil
		}
	}
	return n, true
}
