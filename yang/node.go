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
	KindRPC
	KindAction
	KindInput
	KindOutput
	KindNotification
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
	DataParent() Node      // nearest ancestor that is a data node; nil if there is none
	QualifiedName() string // RFC 7951 "<module>:<name>"
	DataPath() string      // path for FindDataPath; empty for a node that it does not find
	SchemaPath() string    // path for FindSchemaPath
	Description() string   // empty if there is none
	Reference() string     // empty if there is none
	Status() Status        // as declared by the node itself, not its ancestors
	Config() bool          // false for state data, and for RPCs, actions, notifications and all nodes in them
	Location() Location
	IfFeatures() iter.Seq[*IfFeatureExpr] // the node's own conditions, then those of the uses and augment statements that added it
	Provenance() Provenance

	// DeviatedNotSupported reports whether a deviation says that the server does not
	// support the node or one around it. Only PolicyTolerant keeps such nodes.
	DeviatedNotSupported() bool
	// When returns the conditions for the node to exist: its own, then those of the
	// uses and augment statements that added it itself, the innermost first. The
	// conditions of the nodes around it count too, but are not repeated here.
	When() iter.Seq[*WhenExpr]
	Must() iter.Seq[*MustExpr] // its own, then those that a refine adds
	// Extensions returns the extensions written in the node, as deviations leave
	// them, and those that a refine adds. Those of the grouping, uses and augment
	// statements that added the node are in its Provenance.
	Extensions() iter.Seq[*ExtensionInstance]
	// Statement returns the statement that defines the node, as written, without the
	// effect of refines and deviations. It is nil unless CompileOptions.RetainAST, and
	// for a node that is not written, such as an implicit case.
	Statement() *RawStatement
}

// BranchNode is a Node that can have children. The Schema View has every
// child, including choices, cases, RPCs, actions and notifications. The Data View
// has data nodes only: it replaces each choice, at any depth, by the data nodes
// inside its cases. An Input, Output or Notification has a Data View of its own
// nodes, which are not part of that of the schema.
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

	expansion *expansion       // nil for a node written outside groupings
	deviation *deviationRecord // nil for a node without deviations
	attached  *attachments     // nil for a node without any

	ifFeatures []*IfFeatureExpr

	description string
	reference   string
	when        []*WhenExpr
	must        []*MustExpr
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

func (n *node) When() iter.Seq[*WhenExpr]            { return slices.Values(n.when) }
func (n *node) Must() iter.Seq[*MustExpr]            { return slices.Values(n.must) }
func (n *node) IfFeatures() iter.Seq[*IfFeatureExpr] { return slices.Values(n.ifFeatures) }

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
	for at := n.parent; at != nil; at = at.Parent() {
		if at.sealedNode().startsOperation() {
			return ""
		}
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

// inDataView is false for nodes that the Data View leaves out by their kind.
func (n *node) inDataView() bool {
	switch n.kind {
	case KindChoice, KindCase, KindRPC, KindAction, KindInput, KindOutput, KindNotification:
		return false
	}
	return true
}

// inParentScope reports whether the names of the nodes inside n must differ from
// those around it. Then n does not occur in instance data, but those nodes do.
func (n *node) inParentScope() bool { return n.kind == KindChoice || n.kind == KindCase }

// startsOperation reports whether n and the nodes in it are apart from the data
// that a server holds.
func (n *node) startsOperation() bool {
	return n.kind == KindRPC || n.kind == KindAction || n.kind == KindNotification
}

// branch holds the children of a node, or the top level of a schema, in both
// views.
type branch struct {
	schema children
	data   children
}

func (b *branch) sealedBranch() *branch { return b }

// branchOf returns what holds the children of n, for an RPC or action its input
// and output. It is nil if n cannot have children.
func branchOf(n Node) *branch {
	switch n := n.(type) {
	case BranchNode:
		return n.sealedBranch()
	case *RPC:
		return &n.parts
	case *Action:
		return &n.parts
	}
	return nil
}

// ofType returns those of nodes that have the type N.
func ofType[N Node](nodes []Node) iter.Seq[N] {
	return func(yield func(N) bool) {
		for _, n := range nodes {
			if typed, ok := n.(N); ok && !yield(typed) {
				return
			}
		}
	}
}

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
