package yang

import (
	"iter"
	"slices"
)

// NodeKind identifies the concrete type of a Node.
type NodeKind uint8

const (
	KindContainer NodeKind = iota + 1
	KindList
	KindLeaf
	KindLeafList
	KindChoice
	KindCase
	KindAnyData
	KindAnyXML
)

// Status is the life cycle state that a definition declares for itself.
type Status uint8

const (
	StatusCurrent Status = iota
	StatusDeprecated
	StatusObsolete
)

// Node is a schema node. It is implemented only by the node types of this
// package, such as *Container and *Leaf. Nodes are immutable and comparable
// by identity.
type Node interface {
	sealedNode() *node
	Kind() NodeKind
	Name() string
	Namespace() string
	Module() *Module
	Parent() Node          // schema parent; nil at top level
	DataParent() Node      // nearest ancestor in the Data View; nil if there is none
	QualifiedName() string // RFC 7951 "<module>:<name>"
	DataPath() string      // path for FindDataPath; empty for a choice or case
	SchemaPath() string    // path for FindSchemaPath
	Description() string   // empty if there is none
	Reference() string     // empty if there is none
	Status() Status        // as declared by the node itself, not its ancestors
	Config() bool          // false for state data
	Location() Location
	Provenance() Provenance
}

// BranchNode is a Node that can have children. The Schema View has every
// child, including choices and cases. The Data View has data nodes only: it
// replaces each choice, at any depth, by the data nodes inside its cases.
//
// Children are in declaration order, followed by those that augments add; their
// order does not depend on that of the schema set. Lookup by namespace and name is exact and
// returns nil if there is no such child; lookup by name alone returns the
// matches from all namespaces.
type BranchNode interface {
	Node
	sealedBranch() *branch
	DataChildren() iter.Seq[Node]
	DataChild(namespace, local string) Node
	DataChildrenByName(local string) []Node
	SchemaChildren() iter.Seq[Node]
	SchemaChild(namespace, local string) Node
	SchemaChildrenByName(local string) []Node
}

// node holds what all node kinds have in common.
type node struct {
	kind      NodeKind
	status    Status
	config    bool
	augmented bool // added directly by a top-level augment
	name      string
	module    *Module
	parent    Node
	location  Location

	expansion *expansion // nil for a node written outside groupings

	description string
	reference   string
}

func (n *node) sealedNode() *node     { return n }
func (n *node) Kind() NodeKind        { return n.kind }
func (n *node) Name() string          { return n.name }
func (n *node) Namespace() string     { return n.module.namespace }
func (n *node) Module() *Module       { return n.module }
func (n *node) Parent() Node          { return n.parent }
func (n *node) QualifiedName() string { return n.module.name + ":" + n.name }
func (n *node) Description() string   { return n.description }
func (n *node) Reference() string     { return n.reference }
func (n *node) Status() Status        { return n.status }
func (n *node) Config() bool          { return n.config }
func (n *node) Location() Location    { return n.location }

func (n *node) DataParent() Node {
	parent := n.parent
	for parent != nil && !parent.sealedNode().inDataView() {
		parent = parent.Parent()
	}
	return parent
}

func (n *node) DataPath() string {
	if !n.inDataView() {
		return ""
	}
	return n.pathBelow(n.DataParent(), Node.DataPath)
}

func (n *node) SchemaPath() string { return n.pathBelow(n.parent, Node.SchemaPath) }

// pathBelow names the module only where it differs from that of parent.
func (n *node) pathBelow(parent Node, path func(Node) string) string {
	switch {
	case parent == nil:
		return "/" + n.QualifiedName()
	case parent.Module() == n.module:
		return path(parent) + "/" + n.name
	default:
		return path(parent) + "/" + n.QualifiedName()
	}
}

// inDataView is false for nodes that never occur in instance data.
func (n *node) inDataView() bool { return n.kind != KindChoice && n.kind != KindCase }

// branch holds the children of a node, or the top level of a schema, in both
// views.
type branch struct {
	schema children
	data   children
}

func (b *branch) sealedBranch() *branch { return b }

func (b *branch) DataChildren() iter.Seq[Node]             { return slices.Values(b.data.nodes) }
func (b *branch) DataChild(namespace, local string) Node   { return b.data.get(namespace, local) }
func (b *branch) DataChildrenByName(local string) []Node   { return b.data.byName(local) }
func (b *branch) SchemaChildren() iter.Seq[Node]           { return slices.Values(b.schema.nodes) }
func (b *branch) SchemaChild(namespace, local string) Node { return b.schema.get(namespace, local) }
func (b *branch) SchemaChildrenByName(local string) []Node { return b.schema.byName(local) }

type childKey struct {
	namespace string
	name      string
}

func keyOf(n Node) childKey { return childKey{n.Namespace(), n.Name()} }

// children is an ordered set of sibling nodes. Large sets carry an index.
type children struct {
	nodes []Node
	index map[childKey]Node // nil if a scan is fast enough
}

const maxScannedChildren = 16

// newChildren returns the set of nodes. The first of several nodes with the
// same key is the one that lookups find.
func newChildren(nodes []Node) children {
	c := children{nodes: nodes}
	c.addIndex()
	return c
}

// addIndex makes sure that a large set has an index.
func (c *children) addIndex() {
	if c.index == nil && len(c.nodes) > maxScannedChildren {
		c.index = make(map[childKey]Node, len(c.nodes))
		c.enter(c.nodes)
	}
}

// add appends nodes to the set during compilation.
func (c *children) add(nodes []Node) {
	c.nodes = append(c.nodes, nodes...)
	if c.index != nil {
		c.enter(nodes)
	}
}

func (c *children) enter(nodes []Node) {
	for _, n := range nodes {
		if _, ok := c.index[keyOf(n)]; !ok {
			c.index[keyOf(n)] = n
		}
	}
}

func (c *children) get(namespace, name string) Node {
	key := childKey{namespace, name}
	if c.index != nil {
		return c.index[key]
	}
	for _, n := range c.nodes {
		if keyOf(n) == key {
			return n
		}
	}
	return nil
}

// ofModule returns nil if the node belongs to another module, which is possible
// because modules may share a namespace.
func (c *children) ofModule(module *Module, name string) Node {
	if n := c.get(module.namespace, name); n != nil && n.Module().name == module.name {
		return n
	}
	return nil
}

func (c *children) byName(name string) []Node {
	var matches []Node
	for _, n := range c.nodes {
		if n.Name() == name {
			matches = append(matches, n)
		}
	}
	return matches
}
