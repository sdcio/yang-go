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
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// augmentation is an augment statement at the top level of an implemented module
// or one of its submodules, and what came of it.
type augmentation struct {
	path      string            // to the target
	statement *syntax.Statement // nil if it was left out because of an error; only its path is known
	unit      *unit
	target    Node   // nil if the augment is not applied
	nodes     []Node // that it adds directly to target
	mandatory []Node // of these and the nodes in them, before any deviation
}

// applyAugments adds the nodes of all top-level augments of implemented modules
// to their targets. Those of import-only modules are ignored.
//
// A target that another augment adds is always deeper than the target of that
// other augment. So the augments are applied in the order of the lengths of
// their paths, and those of equal length in the order of module names, which
// does not depend on the order of the set.
func (c *compiler) applyAugments() {
	for _, d := range slices.SortedStableFunc(slices.Values(c.drafts), func(a, b *draft) int { return cmp.Compare(a.name, b.name) }) {
		for _, u := range d.units {
			c.collectAugments(u)
		}
	}
	shallowFirst(c.augments, func(a *augmentation) string { return a.path })

	roots := newChildren(c.implementedNodes())
	for _, a := range c.augments {
		c.module, c.unit, c.scope, c.expansion = a.unit.draft.Module, a.unit, a.unit.scopes[a.unit.file.root], nil
		c.applyAugment(a, &roots)
	}
	c.scope = nil
	for _, a := range c.augments {
		for _, n := range a.nodes {
			a.mandatory = append(a.mandatory, mandatoryNodes(n)...)
		}
	}
}

// implementedNodes returns the top-level nodes of all implemented modules, in the
// order of module names.
func (c *compiler) implementedNodes() []Node {
	var top []Node
	for _, d := range slices.SortedStableFunc(slices.Values(c.drafts), func(a, b *draft) int { return cmp.Compare(a.name, b.name) }) {
		if d.conformance == ConformanceImplemented {
			top = append(top, d.top.schema.nodes...)
		}
	}
	return top
}

// shallowFirst sorts augments by the number of steps in their paths, and keeps
// the order of those with equal numbers. Each augment then comes after those that
// can add its target.
func shallowFirst[T any](augments []T, path func(T) string) {
	slices.SortStableFunc(augments, func(a, b T) int {
		return cmp.Compare(strings.Count(path(a), "/"), strings.Count(path(b), "/"))
	})
}

// collectAugments records the top-level augments of u, or that nodes are missing
// because there are some whose targets are not known or that are ignored.
func (c *compiler) collectAugments(u *unit) {
	d, root := u.draft, u.file.root
	if d.conformance == ConformanceImportOnly {
		d.lacksNodes = d.lacksNodes || root.Sub("augment") != nil || u.mayLack(root, "augment")
		return
	}
	for _, st := range root.Subs {
		if st.Keyword == "augment" {
			c.augments = append(c.augments, &augmentation{path: st.Arg, statement: st, unit: u})
		}
	}
	if !u.mayLack(root, "augment") {
		return
	}
	lost, unnamed := root.Missing("augment")
	if unnamed || slices.Contains(lost, "augment") {
		d.lacksNodes = true
	}
	for _, path := range lost {
		switch {
		case !strings.HasPrefix(path, "/"): // not that of an augment
		case u.declaresPrefixes(path):
			c.augments = append(c.augments, &augmentation{path: path, unit: u})
		default:
			d.lacksNodes = true
		}
	}
}

// declaresPrefixes reports whether u declares all prefixes in path.
func (u *unit) declaresPrefixes(path string) bool {
	for _, step := range strings.Split(path[1:], "/") {
		if _, _, ok := u.resolve(step); !ok {
			return false
		}
	}
	return true
}

// applyAugment looks for the target of a from roots, the top-level nodes of all
// implemented modules, and adds the nodes.
func (c *compiler) applyAugment(a *augmentation, roots *children) {
	st := a.statement
	target, known := c.findDescendant(origin{statement: st, unit: a.unit}, c.module, nil, roots, a.path[1:])
	switch {
	case st == nil:
		if target != nil {
			c.incomplete[placeOf(target, nil)] = true
		}
	case target != nil:
		if nodes, ok := c.augment(st, target, nil); ok {
			a.target, a.nodes = target, nodes
			for _, n := range nodes {
				n.sealedNode().augmented = true
			}
		}
	case !a.unit.declaresPrefixes(a.path):
		a.unit.draft.lacksNodes = true
	case c.neverImplemented(a.unit, a.path) != nil,
		known && (c.namesImportOnly(a.unit, a.path) || !c.pathMayLackNodes(a.unit, a.path)):
		c.rejectLink(CodeUnappliedAugment, st, c.noNode(a.unit, a.path))
	}
}

// noNode returns the message for an absolute path in u that leads nowhere.
func (c *compiler) noNode(u *unit, path string) string {
	if d := c.neverImplemented(u, path); d != nil {
		return fmt.Sprintf("module %q is never implemented, so there is no node %q", d.name, path)
	}
	first, _, _ := strings.Cut(path[1:], "/")
	if d, _, _ := u.resolve(first); c.implemented(d).conformance == ConformanceImportOnly {
		return fmt.Sprintf("module %q is not implemented, so there is no node %q", d.name, path)
	}
	return fmt.Sprintf("there is no node %q", path)
}

// neverImplemented returns the first module that path, in u, names and that the
// caller does not want to be implemented, or nil. The path leads nowhere for
// certain if there is one.
func (c *compiler) neverImplemented(u *unit, path string) *draft {
	for _, step := range strings.Split(path[1:], "/") {
		if d, _, _ := u.resolve(step); d != nil && c.implemented(d).source == sourceNeverImplemented {
			return d
		}
	}
	return nil
}

// namesImportOnly reports whether path, in u, names a module of which no revision
// is implemented. None of its nodes exists, whether or not it has augments that
// are ignored. A module that is left out because of errors in its file does not
// count. If imports cannot add modules, the result is false, and such a path is
// passed over in silence if the module has augments: some sets rely on that.
func (c *compiler) namesImportOnly(u *unit, path string) bool {
	if !c.set.hasUnlistedModules() {
		return false
	}
	for _, step := range strings.Split(path[1:], "/") {
		if d, _, _ := u.resolve(step); d != nil && c.implemented(d).conformance == ConformanceImportOnly && !c.broken[d.name] {
			return true
		}
	}
	return false
}

// pathMayLackNodes reports whether a module that path, in u, names can lack nodes
// because of an error in one of its files.
func (c *compiler) pathMayLackNodes(u *unit, path string) bool {
	for _, step := range strings.Split(path[1:], "/") {
		if d, _, _ := u.resolve(step); d != nil {
			if d = c.implemented(d); d.lacksUnit || d.lacksNodes || c.broken[d.name] {
				return true
			}
		}
	}
	return false
}

// implemented returns the implemented revision of the module d, or d if there is
// none.
func (c *compiler) implemented(d *draft) *draft {
	for _, other := range c.byName[d.name] {
		if other.conformance == ConformanceImplemented {
			return other
		}
	}
	return d
}

// checkAugments reports the augments that add mandatory nodes to a node of
// another module, whose users need not know them. In YANG 1.1 this concerns only
// configuration, and only an augment without a when statement (RFC 6020 §7.15,
// RFC 7950 §7.17).
func (c *compiler) checkAugments() {
	c.expansion = nil
	for _, a := range c.augments {
		if a.target == nil || a.target.Module() == a.unit.draft.Module {
			continue
		}
		configOnly := a.unit.file.version != syntax.Version1
		if configOnly && (a.statement.Sub("when") != nil || a.statement.MayLack("when")) {
			continue
		}
		var related []Location
		for _, m := range a.mandatory {
			removed := m.DeviatedNotSupported() && c.policy.Mode != PolicyTolerant
			if (m.Config() || !configOnly) && !removed {
				related = append(related, m.Location())
			}
		}
		if len(related) == 0 {
			continue
		}
		d := diagnosticAt(CodeAugmentMandatoryCrossModule, Location(a.statement.ArgPos), a.statement.Keyword,
			fmt.Sprintf("the augment adds mandatory nodes to %q, which belongs to module %q", a.target.Name(), a.target.Module().name))
		d.Related = related
		c.report(c.about(a.target, d))
	}
}

// mandatoryNodes returns the nodes that make n mandatory (RFC 6020 §3.1, RFC 7950
// §3): n itself, or those inside it if it is a container without presence. A node
// that another augment adds is the matter of that augment. A case is never
// mandatory, and neither is a node that stands for one.
func mandatoryNodes(n Node) []Node {
	mandatory := false
	switch n := n.(type) {
	case *Leaf:
		mandatory = n.mandatory
	case *Choice:
		mandatory = n.mandatory
	case *AnyData:
		mandatory = n.mandatory
	case *AnyXML:
		mandatory = n.mandatory
	case *List:
		mandatory = n.min > 0
	case *LeafList:
		mandatory = n.min > 0
	case *Container:
		if n.hasPresence {
			return nil
		}
		var inside []Node
		for _, child := range n.schema.nodes {
			if !child.sealedNode().augmented {
				inside = append(inside, mandatoryNodes(child)...)
			}
		}
		return inside
	}
	if mandatory {
		return []Node{n}
	}
	return nil
}
