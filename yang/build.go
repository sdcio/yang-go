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
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// build turns the statements of all modules into nodes. The nodes of a module
// come before those of its submodules.
func (c *compiler) build() {
	for _, d := range c.drafts {
		c.module = d.Module
		for _, u := range d.units {
			c.unit = u
			d.top.schema.nodes = append(d.top.schema.nodes, c.buildNodes(u.file.root, nil)...)
		}
	}
}

// buildNodes returns the nodes that the statements directly below st define,
// complete except for what depends on other nodes.
func (c *compiler) buildNodes(st *syntax.Statement, parent Node) []Node {
	defer c.enterScope(st)()
	c.recordGaps(st, parent)
	var nodes []Node
	for _, sub := range st.Subs {
		if sub.Keyword == "uses" {
			nodes = append(nodes, c.expandUses(sub, parent)...)
		} else if n := c.buildNode(sub, parent); n != nil {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// enterScope makes the definitions directly below st visible until the function
// that it returns is called.
func (c *compiler) enterScope(st *syntax.Statement) (leave func()) {
	outer := c.scope
	if inner := c.unit.scopes[st]; inner != nil {
		c.scope = inner
	}
	return func() { c.scope = outer }
}

// recordGaps records which children parent lacks because of errors directly
// below st, one of the statements that define them.
func (c *compiler) recordGaps(st *syntax.Statement, parent Node) {
	canAdd := func(keyword string) bool { return st.Sub(keyword) != nil || st.MayLack(keyword) }
	if code, ok := emptyCodes[st.Keyword]; ok && c.severity(code) == SeverityError && !slices.ContainsFunc(dataKeywords, canAdd) {
		c.incomplete[placeOf(parent, c.module)] = true // st is reported as empty
	}
	if !st.Incomplete() {
		return
	}
	names, unnamed := st.Missing(childKeywords...)
	for _, name := range names {
		c.absent[childName{placeOf(parent, c.module), name}] = true
	}
	if unnamed || c.unit.mayLack(st, "uses") {
		c.incomplete[placeOf(parent, c.module)] = true
	}
}

// mayLack reports whether a statement with the given keyword can be missing
// directly below st, a statement of u.
func (u *unit) mayLack(st *syntax.Statement, keyword string) bool {
	return st.MayLack(keyword) && u.file.gaps.MayLack(keyword)
}

// buildCases is buildNodes for a choice. A node that stands directly in the
// choice gets a case of its own.
func (c *compiler) buildCases(st *syntax.Statement, choice *Choice) []Node {
	c.recordGaps(st, choice)
	var cases []Node
	for _, sub := range st.Subs {
		if sub.Keyword == "case" {
			cases = append(cases, c.buildNode(sub, choice))
			continue
		}
		implicit := &Case{implicit: true, node: node{
			kind: KindCase, name: sub.Arg, module: c.module, parent: choice, location: Location(sub.Pos), expansion: c.expansion,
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
	c.depth++
	defer func() { c.depth-- }()
	common := node{
		kind:        kind,
		name:        st.Arg,
		module:      c.module,
		parent:      parent,
		location:    Location(st.Pos),
		expansion:   c.expansion,
		status:      statuses[argument(st, "status")],
		description: argument(st, "description"),
		reference:   argument(st, "reference"),
		attached:    c.attach(st),
	}
	mandatory := argument(st, "mandatory") == "true"

	var built Node
	switch kind {
	case KindContainer:
		n := &Container{node: common, presence: argument(st, "presence"), hasPresence: st.Sub("presence") != nil}
		n.schema.nodes = c.buildNodes(st, n)
		built = n
	case KindList:
		n := &List{node: common, entries: c.buildEntries(st), keyless: st.Sub("key") == nil && !c.unit.mayLack(st, "key")}
		n.schema.nodes = c.buildNodes(st, n)
		built = n
	case KindLeaf:
		built = &Leaf{
			node:         common,
			typ:          c.buildLeafType(st),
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
			typ:             c.buildLeafType(st),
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
	case KindRPC:
		n := &RPC{node: common}
		n.operation = c.buildOperation(st, n)
		built = n
	case KindAction:
		c.checkPlacement(st, parent)
		n := &Action{node: common}
		n.operation = c.buildOperation(st, n)
		built = n
	case KindNotification:
		c.checkPlacement(st, parent)
		n := &Notification{node: common}
		n.schema.nodes = c.buildNodes(st, n)
		built = n
	}
	c.origins[built] = origin{st, c.unit, c.expansion}
	return built
}

// nodeKinds lacks input and output, which buildOperation compiles.
var nodeKinds = map[string]NodeKind{
	"container":    KindContainer,
	"list":         KindList,
	"leaf":         KindLeaf,
	"leaf-list":    KindLeafList,
	"choice":       KindChoice,
	"case":         KindCase,
	"anydata":      KindAnyData,
	"anyxml":       KindAnyXML,
	"rpc":          KindRPC,
	"action":       KindAction,
	"notification": KindNotification,
}

var (
	childKeywords = slices.Sorted(maps.Keys(nodeKinds))
	// dataKeywords name the statements of which a list, input or output needs one.
	dataKeywords = []string{"anydata", "anyxml", "choice", "container", "leaf", "leaf-list", "list", "uses"}
)

// emptyCodes has the code for each statement that lacks one of dataKeywords.
var emptyCodes = map[string]DiagnosticCode{
	"list":   CodeEmptyList,
	"input":  CodeEmptyInputOutput,
	"output": CodeEmptyInputOutput,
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

// buildLeafType returns the type of a leaf or leaf-list statement. All nodes
// that a statement in a grouping defines share it.
func (c *compiler) buildLeafType(st *syntax.Statement) *Type {
	typ, known := c.types[placed{st, c.unit}]
	if !known {
		typ = c.buildType(st.Sub("type"), c.scope)
		c.types[placed{st, c.unit}] = typ
	}
	return typ
}

func (c *compiler) buildEntries(st *syntax.Statement) entries {
	e := entries{orderedByUser: argument(st, "ordered-by") == "user"}
	if limit := st.Sub("min-elements"); limit != nil {
		e.min = c.parseLimit(limit)
	}
	if limit := st.Sub("max-elements"); limit != nil {
		e.max, e.bounded = c.parseMaximum(limit)
	}
	return e
}

func (c *compiler) parseMaximum(st *syntax.Statement) (n uint64, bounded bool) {
	if st.Arg == "unbounded" {
		return 0, false
	}
	return c.parseLimit(st), true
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
	prefix, _, _ := strings.Cut(name, ":")
	if !declared && !u.file.gaps.MayDefine("prefix", prefix) {
		c.rejectArgument(st, fmt.Sprintf("the prefix of %q is not declared in this file", name))
	}
	return d, local, d != nil
}
