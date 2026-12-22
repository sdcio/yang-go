package yang

import "github.com/sdcio/yang-go/internal/syntax"

// statementsOf returns the statements with the given keyword that hold for n:
// its own substatements, then those that refines and deviations add, without
// those that deviations take away.
func (c *compiler) statementsOf(n Node, keyword string) []origin {
	var found []origin
	add := func(o origin) {
		if o.statement.Keyword == keyword && !c.removed[n][o.statement] {
			found = append(found, o)
		}
	}
	if own := c.origins[n]; own.statement != nil { // nil for an implicit case
		for _, sub := range own.statement.Subs {
			add(origin{sub, own.unit, own.expansion})
		}
	}
	for _, o := range c.added[n] {
		add(o)
	}
	return found
}

// addConditions records that the when and if-feature statements of st, the uses
// or augment statement that created nodes directly, hold for them.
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
