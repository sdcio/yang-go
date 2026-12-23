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
