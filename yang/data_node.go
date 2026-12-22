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
	defaultValue string
	hasDefault   bool
	mandatory    bool
	key          bool
}

func (l *Leaf) Type() *Type { return l.typ }

// Mandatory returns what the leaf declares. A key leaf always has a value,
// whatever it declares.
func (l *Leaf) Mandatory() bool { return l.mandatory }

func (l *Leaf) Default() (value string, ok bool) { return l.defaultValue, l.hasDefault }

func (l *Leaf) Units() string { return l.units }

// IsKey reports whether the leaf is a key of its parent list.
func (l *Leaf) IsKey() bool { return l.key }

// LeafList is a node with any number of values.
type LeafList struct {
	node
	entries
	typ      *Type
	units    string
	defaults []string
}

func (ll *LeafList) Type() *Type { return ll.typ }

// Defaults returns the default values in declaration order.
func (ll *LeafList) Defaults() iter.Seq[string] { return slices.Values(ll.defaults) }

func (ll *LeafList) Units() string { return ll.units }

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
