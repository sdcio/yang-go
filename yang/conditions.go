package yang

import "github.com/sdcio/yang-go/internal/syntax"

// statementsOf returns the substatements of n with the given keyword that hold
// after all refines and deviations: those written in n itself, then those added.
func (c *compiler) statementsOf(n Node, keyword string) []origin {
	var found []origin
	gone := c.removed[n]
	if written := c.origins[n]; written.statement != nil { // nil for an implicit case
		for _, sub := range written.statement.Subs {
			if sub.Keyword == keyword && !gone[sub] {
				found = append(found, origin{sub, written.unit, written.expansion})
			}
		}
	}
	for _, added := range c.added[n] {
		if added.statement.Keyword == keyword && !gone[added.statement] {
			found = append(found, added)
		}
	}
	return found
}

// addConditions records the when and if-feature statements of st, a uses or
// augment statement in the current unit, for the nodes that it adds directly.
func (c *compiler) addConditions(st *syntax.Statement, nodes []Node) {
	for _, sub := range st.Subs {
		if sub.Keyword != "when" && sub.Keyword != "if-feature" {
			continue
		}
		c.ofUses[sub] = st.Keyword == "uses"
		for _, n := range nodes {
			c.conditions[n] = append(c.conditions[n], origin{sub, c.unit, c.expansion})
		}
	}
}
