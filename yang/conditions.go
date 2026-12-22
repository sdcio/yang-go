package yang

import "github.com/sdcio/yang-go/internal/syntax"

// statementsOf returns the statements with the given keyword that hold for n: its
// substatements, then those that refines add, without those that a deviation
// removes.
func (c *compiler) statementsOf(n Node, keyword string) []origin {
	var found []origin
	add := func(o origin) {
		if o.statement.Keyword == keyword && !c.removed[n][o.statement] {
			found = append(found, o)
		}
	}
	if written := c.origins[n]; written.statement != nil { // nil for an implicit case
		for _, sub := range written.statement.Subs {
			add(origin{sub, written.unit, written.expansion})
		}
	}
	for _, o := range c.added[n] {
		add(o)
	}
	return found
}

// addConditions records that nodes exist only under the conditions of st, the uses
// or augment statement that adds them.
func (c *compiler) addConditions(st *syntax.Statement, nodes []Node) {
	for _, sub := range st.Subs {
		if sub.Keyword != "when" && sub.Keyword != "if-feature" {
			continue
		}
		for _, n := range nodes {
			c.conditions[n] = append(c.conditions[n], origin{sub, c.unit, c.expansion})
		}
	}
}
