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
	"strconv"

	"github.com/sdcio/yang-go/internal/syntax"
)

// checkModules checks the nodes of the implemented modules, which are complete by
// now. Those of import-only modules are checked before they are dropped.
func (c *compiler) checkModules() {
	for _, d := range c.drafts {
		c.checkNodes(d.top.schema.nodes)
	}
}

// checkNodes reports which of nodes, and of the nodes below them, have properties
// that do not go together after all refines, augments and deviations. What
// PolicyTolerant only keeps is not checked, because PolicyStrict removes it.
func (c *compiler) checkNodes(nodes []Node) {
	for _, n := range nodes {
		if record := n.sealedNode().deviation; record != nil && record.notSupported {
			continue
		}
		switch n := n.(type) {
		case *List:
			c.checkLimits(n)
			c.checkKeys(n)
		case *LeafList:
			c.checkLimits(n)
			_, atLeastOne := c.requiredEntries(n)
			c.checkDefaults(n, n.inheritsDefault && !atLeastOne && !c.isUnknown(n, "min-elements"))
			c.checkStateReferences(n)
		case *Leaf:
			mayBeKey := n.key || c.mayBeKey(n)
			if !mayBeKey {
				c.checkMandatoryDefault(n)
			}
			c.checkDefaults(n, !mayBeKey && !n.mandatory && !c.isUnknown(n, "mandatory"))
			c.checkStateReferences(n)
		case *Choice:
			c.checkMandatoryDefault(n)
		}
		if inside := branchOf(n); inside != nil {
			c.checkNodes(inside.schema.nodes)
		}
	}
	c.expansion = nil
}

// reportNode reports d about n, whose statement in the expansion at is wrong only
// together with what the expansions in others add.
func (c *compiler) reportNode(n Node, d Diagnostic, at *expansion, others ...*expansion) {
	cause := at
	for _, other := range others {
		cause = commonExpansion(cause, other)
	}
	c.expansion = at
	c.reportWithin(c.about(n, d), cause)
}

// conflict returns a diagnostic about the statement at because of another one.
func conflict(code DiagnosticCode, at, other origin, message string) Diagnostic {
	d := diagnosticAt(code, Location(at.statement.Pos), at.statement.Keyword, message)
	d.Related = []Location{Location(other.statement.Pos)}
	return d
}

// known returns the statement with the given keyword that holds for n. ok is false
// if there is none or if an error leaves it open.
func (c *compiler) known(n Node, keyword string) (st origin, ok bool) {
	st = c.property(n, keyword)
	return st, st.statement != nil && !c.isUnknown(n, keyword)
}

// checkMandatoryDefault reports a default statement of n, a leaf or choice, that is
// mandatory (RFC 6020 §7.6.4, §7.9.3; RFC 7950 §7.6.4, §7.9.3).
func (c *compiler) checkMandatoryDefault(n Node) {
	value, hasDefault := c.known(n, "default")
	mandatory, ok := c.known(n, "mandatory")
	if hasDefault && ok && mandatory.statement.Arg == "true" {
		c.reportNode(n, conflict(CodeSyntaxError, value, mandatory, fmt.Sprintf("%q is mandatory and cannot have a default", n.Name())),
			value.expansion, mandatory.expansion)
	}
}

// requiredEntries returns the min-elements statement of n, a list or leaf-list,
// and whether it is known to demand an entry.
func (c *compiler) requiredEntries(n Node) (st origin, atLeastOne bool) {
	st, ok := c.known(n, "min-elements")
	return st, ok && isLimit(st.statement) && entriesOf(n).min > 0
}

// isLimit reports whether the argument of st is a number of entries that is not
// too large, which would be reported.
func isLimit(st *syntax.Statement) bool {
	_, err := strconv.ParseUint(st.Arg, 10, 64)
	return err == nil
}

// checkLimits compares the statements about the number of entries of n, a list or
// leaf-list. A default is wrong if there must be an entry (RFC 7950 §7.7.4); it
// is always in a YANG 1.1 file.
func (c *compiler) checkLimits(n Node) {
	least, atLeastOne := c.requiredEntries(n)
	if !atLeastOne {
		return
	}
	limits := entriesOf(n)
	if most, ok := c.known(n, "max-elements"); ok && isLimit(most.statement) && limits.min > limits.max {
		c.reportNode(n, conflict(CodeMinElementsAboveMax, least, most,
			fmt.Sprintf("%q has a min-elements of %d, which is above its max-elements of %d", n.Name(), limits.min, limits.max)), least.expansion, most.expansion)
	}
	if n.Kind() != KindLeafList || c.isUnknown(n, "default") {
		return
	}
	if defaults := c.defaultsOf(n); len(defaults) > 0 {
		c.reportNode(n, conflict(CodeSyntaxError, defaults[0], least,
			fmt.Sprintf("%q must have at least one entry and cannot have a default", n.Name())), defaults[0].expansion, least.expansion)
	}
}

// mayBeKey reports whether an error leaves open if leaf is a key.
func (c *compiler) mayBeKey(leaf *Leaf) bool {
	list, ok := leaf.parent.(*List)
	return ok && !list.keyless && c.property(list, "key").statement == nil
}

// checkKeys checks that list has the keys it needs and that its key leaves are as
// keys have to be (§7.8.2 in both RFCs; RFC 7950 §7.20.2, §7.21.5). An unused
// grouping can be meant for a place that is not configuration, so the rules about
// that do not apply to it.
func (c *compiler) checkKeys(list *List) {
	config, configKnown := c.configOf(list)
	isConfig := list.config && configKnown && !c.unused
	if list.keyless && isConfig {
		at := c.origins[list]
		d := diagnosticAt(CodeSyntaxError, Location(at.statement.Pos), at.statement.Keyword,
			fmt.Sprintf("list %q represents configuration and needs a key", list.name))
		if config.statement != nil {
			d.Related = []Location{Location(config.statement.Pos)}
		}
		c.reportNode(list, d, at.expansion, config.expansion)
	}
	key := c.property(list, "key")
	reported := map[*syntax.Statement]bool{} // conditions of a uses statement that supplies several keys
	for _, leaf := range list.keys {
		if record := leaf.deviation; record != nil && record.notSupported {
			continue
		}
		if own, ok := c.known(leaf, "config"); ok && isConfig && !leaf.config {
			c.reportNode(leaf, conflict(CodeSyntaxError, own, key, fmt.Sprintf("key %q of list %q must be configuration like the list", leaf.name, list.name)),
				own.expansion, key.expansion, config.expansion)
		}
		if typ, ok := c.known(leaf, "type"); ok && leaf.typ != nil && leaf.typ.kind == BuiltinEmpty && key.unit.file.version == syntax.Version1 {
			d := conflict(CodeSyntaxError, key, typ, fmt.Sprintf("key %q cannot have the type empty in YANG 1", leaf.name))
			d.Location = Location(key.statement.ArgPos)
			c.reportNode(leaf, d, key.expansion, typ.expansion)
		}
		if value, ok := c.known(leaf, "default"); ok {
			c.reportNode(leaf, conflict(CodeKeyLeafHasDefault, value, key, fmt.Sprintf("the default of key %q has no effect", leaf.name)),
				value.expansion, key.expansion)
		}
		for _, keyword := range []string{"when", "if-feature"} {
			for _, st := range c.statementsOf(leaf, keyword) {
				if st.unit.file.version != syntax.Version1 {
					c.reportNode(leaf, conflict(CodeSyntaxError, st, key, fmt.Sprintf("key %q cannot have a condition", leaf.name)), st.expansion, key.expansion)
				}
			}
		}
		for _, st := range c.conditions[leaf] {
			if st.statement.Keyword == "when" && c.ofUses[st.statement] && !reported[st.statement] && st.unit.file.version != syntax.Version1 {
				reported[st.statement] = true
				c.reportNode(leaf, conflict(CodeSyntaxError, st, key, fmt.Sprintf("a uses that supplies key %q cannot have a condition", leaf.name)),
					st.expansion, key.expansion)
			}
		}
	}
}

// configOf returns the config statement that n has or inherits its value from; it
// is empty if none is written. ok is false if an error leaves the value open.
func (c *compiler) configOf(n Node) (st origin, ok bool) {
	for at := n; at != nil; at = at.Parent() {
		if c.isUnknown(at, "config") || n.Config() && !at.Config() { // the latter is reported
			return origin{}, false
		}
		if st.statement == nil {
			if own := c.property(at, "config"); own.statement != nil {
				st = own
			}
		}
	}
	return st, true
}

// checkStateReferences reports the leafrefs in the type of n that lead from
// configuration to state data (RFC 6020 §9.9). In YANG 1.1 this is wrong only if the
// instance must exist (RFC 7950 §9.9). The version is that of the file with the
// path.
func (c *compiler) checkStateReferences(n Node) {
	t := *typeOf(n)
	if t == nil || t.placement == anywhere || !n.Config() || c.unused {
		return
	}
	var config origin
	resolved := false // config is known
	for _, ref := range leafrefsIn(t) {
		path := ref.typ.path
		if path.Target == nil || path.Target.Config() {
			continue
		}
		st := c.paths[path]
		if st.unit.file.version != syntax.Version1 && !ref.typ.requireInstance {
			continue
		}
		if !resolved {
			var ok bool
			if config, ok = c.configOf(n); !ok {
				return
			}
			resolved = true
		}
		state, ok := c.configOf(path.Target)
		if !ok {
			continue
		}
		problem := fmt.Sprintf("leafref path %q leads from configuration to %q, which is state data", path.Raw, path.Target.SchemaPath())
		if path.Absolute {
			key := badPath{st.statement, problem}
			if c.badPaths[key] {
				continue
			}
			c.badPaths[key] = true
		}
		d := diagnosticAt(CodeLeafrefToStateData, Location(st.statement.ArgPos), st.statement.Keyword, problem)
		if ref.derived {
			d.Related = []Location{n.Location()}
		}
		d.Related = append(d.Related, path.Target.Location())
		c.reportNode(n, d, n.sealedNode().expansion, path.Target.sealedNode().expansion, config.expansion, state.expansion)
	}
}
