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

// anyKind stands for all node kinds.
var anyKind []NodeKind

// refinable names the kinds of node that each substatement of refine applies to
// (RFC 6020 §7.12.2, RFC 7950 §7.13.2).
var refinable = map[string][]NodeKind{
	"description":  anyKind,
	"reference":    anyKind,
	"config":       anyKind,
	"default":      {KindLeaf, KindLeafList, KindChoice},
	"mandatory":    {KindLeaf, KindChoice, KindAnyData, KindAnyXML},
	"presence":     {KindContainer},
	"must":         {KindContainer, KindList, KindLeaf, KindLeafList, KindAnyData, KindAnyXML},
	"min-elements": {KindList, KindLeafList},
	"max-elements": {KindList, KindLeafList},
	"if-feature":   {KindContainer, KindList, KindLeaf, KindLeafList, KindChoice, KindCase, KindAnyData, KindAnyXML},
}

// refinedProperties are those that later steps look up by keyword.
var refinedProperties = []string{"config", "default", "mandatory", "min-elements", "max-elements", "must"}

// refine applies the refine statement st to one of nodes, which its uses
// statement added below parent, or to a node below them.
func (c *compiler) refine(st *syntax.Statement, nodes []Node, parent Node) {
	target, known := c.findDescendant(origin{st, c.unit, c.expansion}, c.module, parent, &children{nodes: nodes}, st.Arg)
	if target == nil {
		if known {
			c.rejectLink(CodeUnknownChildName, st, fmt.Sprintf("the grouping has no node %q", st.Arg))
		}
		return
	}
	for _, keyword := range refinedProperties {
		if st.MayLack(keyword) {
			c.forgetProperty(target, keyword)
		}
	}
	first := map[string]bool{}
	for _, sub := range st.Subs {
		kinds, ok := refinable[sub.Keyword]
		if !ok {
			continue // see refineExtensions
		}
		if kinds != nil && !slices.Contains(kinds, target.Kind()) ||
			target.Kind() == KindLeafList && sub.Keyword == "default" && c.unit.file.version == syntax.Version1 {
			c.rejectStatement(sub, fmt.Sprintf("statement %q cannot refine %q, which is %s in YANG %s",
				sub.Keyword, target.Name(), kindOf(target), c.unit.file.version))
			continue
		}
		c.refineProperty(sub, target, !first[sub.Keyword])
		first[sub.Keyword] = true
	}
	c.refineExtensions(st, target)
}

// refineBroken is refine for a statement that was left out because of an error.
func (c *compiler) refineBroken(st *syntax.Statement, nodes []Node, parent Node) {
	if st.BadArg {
		return
	}
	if target, _ := c.findDescendant(origin{st, c.unit, c.expansion}, c.module, parent, &children{nodes: nodes}, st.Arg); target != nil {
		for _, keyword := range refinedProperties {
			c.forgetProperty(target, keyword)
		}
	}
}

// forgetProperty leaves open which statement with the given keyword holds for n.
func (c *compiler) forgetProperty(n Node, keyword string) { c.refined[nodeName{n, keyword}] = origin{} }

// refineProperty replaces the property of target that st states, or adds to it.
// first is false for a statement that follows another with the same keyword.
func (c *compiler) refineProperty(st *syntax.Statement, target Node, first bool) {
	common := target.sealedNode()
	stated := origin{st, c.unit, c.expansion}
	if st.Keyword != "must" && slices.Contains(refinedProperties, st.Keyword) {
		c.refined[nodeName{target, st.Keyword}] = stated
	}
	switch st.Keyword {
	case "description":
		common.description = st.Arg
	case "reference":
		common.reference = st.Arg
	case "must", "if-feature":
		c.added[target] = append(c.added[target], stated)
	case "presence":
		n := target.(*Container)
		n.presence, n.hasPresence = st.Arg, true
	case "min-elements":
		entriesOf(target).min = c.parseLimit(st)
	case "max-elements":
		e := entriesOf(target)
		e.max, e.bounded = c.parseMaximum(st)
	case "mandatory":
		setMandatory(target, st.Arg == "true")
	case "default":
		switch n := target.(type) {
		case *Leaf:
			n.defaultValue, n.hasDefault = st.Arg, true
		case *LeafList:
			if first {
				n.defaults = nil
			}
			n.defaults = append(n.defaults, st.Arg)
			c.addDefault(n, stated, first)
		}
	}
}

// entriesOf returns the limits of a list or leaf-list.
func entriesOf(n Node) *entries {
	if list, ok := n.(*List); ok {
		return &list.entries
	}
	return &n.(*LeafList).entries
}

// kindOf returns the kind of n for a message, such as "a container".
func kindOf(n Node) string {
	switch n.Kind() {
	case KindInput:
		return "an input"
	case KindOutput:
		return "an output"
	}
	for keyword, kind := range nodeKinds {
		if kind != n.Kind() {
			continue
		}
		if strings.HasPrefix(keyword, "a") || keyword == "rpc" {
			return "an " + keyword
		}
		return "a " + keyword
	}
	return "a node" // not reached: every node that is built has a keyword
}

// augmentUses applies the augments of a uses statement to the nodes that it
// added below parent. One can add to the nodes of another, in any order. If
// incomplete, another one has an error, and targets that are not found are not
// reported.
func (c *compiler) augmentUses(augments []*syntax.Statement, nodes []Node, parent Node, incomplete bool) {
	shallowFirst(augments, func(st *syntax.Statement) string { return st.Arg })
	for _, st := range augments {
		target, known := c.findDescendant(origin{st, c.unit, c.expansion}, c.module, parent, &children{nodes: nodes}, st.Arg)
		if target != nil {
			c.augment(st, target, parent)
		} else if known && !incomplete {
			c.rejectLink(CodeUnappliedAugment, st, fmt.Sprintf("the grouping has no node %q", st.Arg))
		}
	}
}

// augment adds the nodes in the augment statement st to target, and returns them.
// base is the node around the uses statement that st is part of, or nil at the
// top level. ok is false if target cannot have nodes like these, which is
// reported.
func (c *compiler) augment(st *syntax.Statement, target, base Node) (nodes []Node, ok bool) {
	parent, ok := target.(BranchNode)
	if !ok {
		if !slices.ContainsFunc(st.Subs, func(sub *syntax.Statement) bool {
			return sub.Keyword == "uses" || slices.Contains(childKeywords, sub.Keyword)
		}) {
			c.checkConditions(st)
			return nil, false // reported as empty; it has no effect
		}
		c.rejectArgument(st, fmt.Sprintf("%q cannot have child nodes, because it is %s", target.Name(), kindOf(target)))
		c.incomplete[placeOf(target, nil)] = true
		return nil, false
	}
	choice, isChoice := target.(*Choice)
	for _, sub := range st.Subs {
		if !c.canAdd(sub.Keyword, target.Kind()) {
			c.rejectStatement(sub, fmt.Sprintf("statement %q cannot be added to %q, which is %s in YANG %s",
				sub.Keyword, target.Name(), kindOf(target), c.unit.file.version))
			c.incomplete[placeOf(target, nil)] = true
			return nil, false
		}
	}
	depth := c.depth
	defer func() { c.depth = depth }()
	for n := target; n != base; n = n.Parent() {
		c.depth++
	}
	if isChoice {
		nodes = c.buildCases(st, choice)
	} else {
		nodes = c.buildNodes(st, target)
	}
	c.addConditions(st, nodes)
	c.addProvided(nodes, c.provide(ExtensionFromAugment, st, c.unit))
	if len(nodes) == 0 {
		c.checkConditions(st)
	}
	c.buildIfFeatures(st, c.unit) // a uses in st can add no nodes
	parent.sealedBranch().schema.add(nodes)
	return nodes, true
}

// canAdd reports whether an augment with the given substatement suits its target.
// A choice takes cases and what stands for one (RFC 6020 §7.9.2, RFC 7950
// §7.9.2); other nodes take anything else, but only a container or list takes an
// action or notification (RFC 7950 §7.17).
func (c *compiler) canAdd(keyword string, target NodeKind) bool {
	toChoice := target == KindChoice
	switch keyword {
	case "case":
		return toChoice
	case "uses":
		return !toChoice
	case "action", "notification":
		return target == KindContainer || target == KindList
	case "choice":
		return !toChoice || c.unit.file.version != syntax.Version1
	}
	return true
}
