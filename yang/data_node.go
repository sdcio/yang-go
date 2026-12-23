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

// Container is an interior node that groups other nodes.
type Container struct {
	node
	branch
	presence    string
	hasPresence bool
}

// Presence returns the meaning of the container's existence. ok is false if
// the container only gives structure to its children.
func (c *Container) Presence() (meaning string, ok bool) { return c.presence, c.hasPresence }

// Actions returns the actions directly in the container.
func (c *Container) Actions() iter.Seq[*Action] { return ofType[*Action](c.schema.nodes) }

// Notifications returns the notifications directly in the container.
func (c *Container) Notifications() iter.Seq[*Notification] {
	return ofType[*Notification](c.schema.nodes)
}

// List is an interior node with any number of entries.
type List struct {
	node
	branch
	entries
	keyless bool
	keys    []*Leaf
	uniques []*Unique
}

// Keys returns the key leaves in the order of the key statement.
func (l *List) Keys() iter.Seq[*Leaf] { return slices.Values(l.keys) }

// Keyless reports whether the list has no key statement.
func (l *List) Keyless() bool { return l.keyless }

func (l *List) Uniques() iter.Seq[*Unique] { return slices.Values(l.uniques) }

// Actions returns the actions directly in the list.
func (l *List) Actions() iter.Seq[*Action] { return ofType[*Action](l.schema.nodes) }

// Notifications returns the notifications directly in the list.
func (l *List) Notifications() iter.Seq[*Notification] {
	return ofType[*Notification](l.schema.nodes)
}

// Unique is one unique statement on a list: no two entries have the same
// combination of values in its leaves.
type Unique struct {
	raw    string
	leaves []*Leaf
}

// Raw returns the argument of the statement as written.
func (u *Unique) Raw() string { return u.raw }

// Leaves returns the leaves in the order of the statement.
func (u *Unique) Leaves() iter.Seq[*Leaf] { return slices.Values(u.leaves) }

// entries holds how many entries a list or leaf-list has and who orders them.
type entries struct {
	min, max      uint64
	bounded       bool
	orderedByUser bool
}

func (e *entries) MinElements() uint64 { return e.min }

// MaxElements returns zero and false if the number of entries is not bounded.
func (e *entries) MaxElements() (n uint64, bounded bool) { return e.max, e.bounded }

func (e *entries) OrderedByUser() bool { return e.orderedByUser }

// Leaf is a node with a single value.
type Leaf struct {
	node
	typ          *Type
	units        string
	hasUnits     bool
	defaultValue string
	hasDefault   bool
	mandatory    bool
	key          bool
	referencedBy []Node
}

func (l *Leaf) Type() *Type { return l.typ }

// Mandatory returns what the leaf declares. A key leaf always has a value,
// whatever it declares.
func (l *Leaf) Mandatory() bool { return l.mandatory }

// Default returns the leaf's own default or else, unless the leaf is mandatory
// or a list key, the one of its typedef.
func (l *Leaf) Default() (value string, ok bool) {
	if td := l.typ.typedef; !l.hasDefault && !l.mandatory && !l.key && td != nil {
		return td.Default()
	}
	return l.defaultValue, l.hasDefault
}

// Units returns the leaf's own units, or else those of its typedef.
func (l *Leaf) Units() string { return unitsOf(l.units, l.hasUnits, l.typ) }

func unitsOf(own string, hasOwn bool, typ *Type) string {
	if !hasOwn && typ.typedef != nil {
		return typ.typedef.units
	}
	return own
}

// IsKey reports whether the leaf is a key of its parent list.
func (l *Leaf) IsKey() bool { return l.key }

// ReferencedBy returns the leaves and leaf-lists with a leafref whose target is
// this leaf, also if the leafref is a member of a union. They are in the order of
// the schema, and each occurs once.
func (l *Leaf) ReferencedBy() iter.Seq[Node] { return slices.Values(l.referencedBy) }

// LeafList is a node with any number of values.
type LeafList struct {
	node
	entries
	typ      *Type
	units    string
	hasUnits bool
	defaults []string

	inheritsDefault bool // false in YANG 1.0
	referencedBy    []Node
}

func (ll *LeafList) Type() *Type { return ll.typ }

// Defaults returns the default values in declaration order. If there are none
// and the leaf-list can be empty, it returns the default of the typedef; not so
// in YANG 1.0, where a leaf-list has no defaults.
func (ll *LeafList) Defaults() iter.Seq[string] {
	if td := ll.typ.typedef; len(ll.defaults) == 0 && ll.min == 0 && ll.inheritsDefault && td != nil && td.hasDefault {
		return func(yield func(string) bool) { yield(td.defaultValue) }
	}
	return slices.Values(ll.defaults)
}

// Units returns the leaf-list's own units, or else those of its typedef.
func (ll *LeafList) Units() string { return unitsOf(ll.units, ll.hasUnits, ll.typ) }

// ReferencedBy is like that of a Leaf.
func (ll *LeafList) ReferencedBy() iter.Seq[Node] { return slices.Values(ll.referencedBy) }

// Choice is a set of alternative cases, of which at most one has data.
type Choice struct {
	node
	branch
	mandatory   bool
	defaultCase *Case
}

func (c *Choice) Mandatory() bool { return c.mandatory }

// DefaultCase returns nil if the choice has no default.
func (c *Choice) DefaultCase() *Case { return c.defaultCase }

func (c *Choice) Cases() iter.Seq[*Case] {
	return func(yield func(*Case) bool) {
		for _, n := range c.schema.nodes {
			if !yield(n.(*Case)) {
				return
			}
		}
	}
}

// Case is one alternative of a Choice.
type Case struct {
	node
	branch
	implicit bool
}

// Implicit reports whether the case is not written in the module, because its
// only node stands directly in the choice. Such a case has the name and
// location of that node.
func (c *Case) Implicit() bool { return c.implicit }

// AnyData is a node with content that YANG can model but the schema does not
// describe.
type AnyData struct {
	node
	mandatory bool
}

func (ad *AnyData) Mandatory() bool { return ad.mandatory }

// AnyXML is a node with arbitrary XML content.
type AnyXML struct {
	node
	mandatory bool
}

func (axml *AnyXML) Mandatory() bool { return axml.mandatory }
