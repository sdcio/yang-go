package yang

import (
	"fmt"
	"math"
	"strconv"

	"github.com/sdcio/yang-go/internal/syntax"
)

// build turns the statements of all modules into nodes. The nodes of a module
// come before those of its submodules.
func (c *compiler) build() {
	for _, d := range c.drafts {
		for _, u := range d.units {
			u.scanDefinitions()
		}
	}
	for _, d := range c.drafts {
		for _, u := range d.units {
			c.unit = u
			d.top.schema.nodes = append(d.top.schema.nodes, c.buildNodes(u.file.root, nil)...)
		}
	}
}

// buildNodes returns the nodes that the statements directly below st define,
// complete except for what depends on other nodes.
func (c *compiler) buildNodes(st *syntax.Statement, parent Node) []Node {
	if inner := c.unit.scopes[st]; inner != nil {
		outer := c.scope
		c.scope = inner
		defer func() { c.scope = outer }()
	}
	var nodes []Node
	for _, sub := range st.Subs {
		if n := c.buildNode(sub, parent); n != nil {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// buildCases is buildNodes for a choice. A node that stands directly in the
// choice gets a case of its own.
func (c *compiler) buildCases(st *syntax.Statement, choice *Choice) []Node {
	var cases []Node
	for _, sub := range st.Subs {
		if sub.Keyword == "case" {
			cases = append(cases, c.buildNode(sub, choice))
			continue
		}
		implicit := &Case{implicit: true, node: node{
			kind: KindCase, name: sub.Arg, module: c.unit.draft.Module, parent: choice, location: Location(sub.Pos),
		}}
		if n := c.buildNode(sub, implicit); n != nil {
			implicit.schema.nodes = []Node{n}
			cases = append(cases, implicit)
		}
	}
	return cases
}

// buildNode returns nil if st does not define a node.
func (c *compiler) buildNode(st *syntax.Statement, parent Node) Node {
	kind, ok := nodeKinds[st.Keyword]
	if !ok {
		return nil
	}
	common := node{
		kind:        kind,
		name:        st.Arg,
		module:      c.unit.draft.Module,
		parent:      parent,
		location:    Location(st.Pos),
		status:      statuses[argument(st, "status")],
		description: argument(st, "description"),
		reference:   argument(st, "reference"),
	}
	mandatory := argument(st, "mandatory") == "true"

	var built Node
	switch kind {
	case KindContainer:
		n := &Container{node: common, presence: argument(st, "presence"), hasPresence: st.Sub("presence") != nil}
		n.schema.nodes = c.buildNodes(st, n)
		built = n
	case KindList:
		n := &List{node: common, entries: c.buildEntries(st), keyless: st.Sub("key") == nil}
		n.schema.nodes = c.buildNodes(st, n)
		built = n
	case KindLeaf:
		built = &Leaf{
			node:         common,
			typ:          c.buildType(st.Sub("type"), c.scope),
			units:        argument(st, "units"),
			hasUnits:     st.Sub("units") != nil,
			defaultValue: argument(st, "default"),
			hasDefault:   st.Sub("default") != nil,
			mandatory:    mandatory,
		}
	case KindLeafList:
		n := &LeafList{
			node:            common,
			entries:         c.buildEntries(st),
			typ:             c.buildType(st.Sub("type"), c.scope),
			units:           argument(st, "units"),
			hasUnits:        st.Sub("units") != nil,
			inheritsDefault: c.unit.file.version != syntax.Version1,
		}
		for _, sub := range st.Subs {
			if sub.Keyword == "default" {
				n.defaults = append(n.defaults, sub.Arg)
			}
		}
		built = n
	case KindChoice:
		n := &Choice{node: common, mandatory: mandatory}
		n.schema.nodes = c.buildCases(st, n)
		built = n
	case KindCase:
		n := &Case{node: common}
		n.schema.nodes = c.buildNodes(st, n)
		built = n
	case KindAnyData:
		built = &AnyData{node: common, mandatory: mandatory}
	case KindAnyXML:
		built = &AnyXML{node: common, mandatory: mandatory}
	}
	c.origins[built] = origin{st, c.unit}
	return built
}

var nodeKinds = map[string]NodeKind{
	"container": KindContainer,
	"list":      KindList,
	"leaf":      KindLeaf,
	"leaf-list": KindLeafList,
	"choice":    KindChoice,
	"case":      KindCase,
	"anydata":   KindAnyData,
	"anyxml":    KindAnyXML,
}

var statuses = map[string]Status{
	"current":    StatusCurrent,
	"deprecated": StatusDeprecated,
	"obsolete":   StatusObsolete,
}

// argument returns the argument of the first substatement with the given
// keyword, or an empty string.
func argument(st *syntax.Statement, keyword string) string {
	if sub := st.Sub(keyword); sub != nil {
		return sub.Arg
	}
	return ""
}

func (c *compiler) buildEntries(st *syntax.Statement) entries {
	e := entries{orderedByUser: argument(st, "ordered-by") == "user"}
	if limit := st.Sub("min-elements"); limit != nil {
		e.min = c.parseLimit(limit)
	}
	if limit := st.Sub("max-elements"); limit != nil && limit.Arg != "unbounded" {
		e.max, e.bounded = c.parseLimit(limit), true
	}
	return e
}

func (c *compiler) parseLimit(st *syntax.Statement) uint64 {
	n, err := strconv.ParseUint(st.Arg, 10, 64)
	if err != nil {
		c.rejectArgument(st, fmt.Sprintf("%q is larger than the supported maximum of %d", st.Arg, uint64(math.MaxUint64)))
	}
	return n
}

// resolve returns the module that defines name, a name in the argument of the
// statement st of u, and the name without its prefix. ok is false if the module
// is not known, which is reported here or was when the module was linked.
func (c *compiler) resolve(u *unit, st *syntax.Statement, name string) (d *draft, local string, ok bool) {
	d, local, declared := u.resolve(name)
	if !declared {
		c.rejectArgument(st, fmt.Sprintf("the prefix of %q is not declared in this file", name))
	}
	return d, local, d != nil
}

// scanDefinitions records what the statements of u refer to outside the nodes
// that are built.
func (u *unit) scanDefinitions() {
	var scan func(*syntax.Statement)
	scan = func(st *syntax.Statement) {
		for _, sub := range st.Subs {
			switch sub.Keyword {
			case "uses", "augment":
				u.draft.lacksNodes = true
			}
			scan(sub)
		}
	}
	scan(u.file.root)
}
