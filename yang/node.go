package yang

// NodeKind identifies the concrete type of a Node.
type NodeKind uint8

const (
	KindContainer NodeKind = iota + 1
	KindLeaf
)

// Node is a schema node. It is implemented only by the node types of this
// package, such as *Container and *Leaf. Nodes are immutable and comparable
// by identity.
type Node interface {
	sealedNode()
	Kind() NodeKind
	Name() string
	Namespace() string
	Module() *Module
	Parent() Node          // nil at top level
	QualifiedName() string // RFC 7951 "<module>:<name>"
	Location() Location
}

type childKey struct {
	namespace string
	name      string
}

type children map[childKey]Node

// find returns the children with the given name that belong to one of modules,
// in the order of modules. Modules may share a namespace, so a key match alone
// does not identify the module.
func (c children) find(modules []*Module, name string) []Node {
	var matches []Node
	for _, module := range modules {
		if child, ok := c[childKey{module.namespace, name}]; ok && child.Module() == module {
			matches = append(matches, child)
		}
	}
	return matches
}

// node holds what all node kinds have in common.
type node struct {
	name     string
	module   *Module
	parent   Node
	location Location
}

func (n *node) sealedNode()           {}
func (n *node) Name() string          { return n.name }
func (n *node) Namespace() string     { return n.module.namespace }
func (n *node) Module() *Module       { return n.module }
func (n *node) Parent() Node          { return n.parent }
func (n *node) QualifiedName() string { return n.module.name + ":" + n.name }
func (n *node) Location() Location    { return n.location }

// Container is an interior node that groups other nodes.
type Container struct {
	node
	children children
}

func (*Container) Kind() NodeKind { return KindContainer }

// Leaf is a node with a single value.
type Leaf struct {
	node
	typ *Type
}

func (*Leaf) Kind() NodeKind { return KindLeaf }

func (l *Leaf) Type() *Type { return l.typ }
