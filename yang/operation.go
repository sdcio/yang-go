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

	"github.com/sdcio/yang-go/internal/syntax"
)

// RPC is an operation at the top level of a module.
type RPC struct {
	node
	operation
}

// Action is an operation that belongs to a container or list.
type Action struct {
	node
	operation
}

// operation holds the parameters of an RPC or action, which always exist.
type operation struct {
	input  *Input
	output *Output
	parts  branch // both of them
}

// Input is never nil. It has no children if the operation takes no parameters.
func (o *operation) Input() *Input { return o.input }

// Output is never nil. It has no children if the operation returns nothing.
func (o *operation) Output() *Output { return o.output }

// Input has the input parameters of an RPC or action as its children. If it is
// not written in the module, its location is that of the operation.
type Input struct {
	node
	branch
}

// Output has the output parameters of an RPC or action as its children. If it is
// not written in the module, its location is that of the operation.
type Output struct {
	node
	branch
}

// Notification is an event that a server reports. It belongs to the module, or
// to a container or list.
type Notification struct {
	node
	branch
}

// buildOperation compiles the content of st, which defines the RPC or action
// parent.
func (c *compiler) buildOperation(st *syntax.Statement, parent Node) operation {
	defer c.enterScope(st)()
	c.recordGaps(st, parent)
	input := &Input{node: c.operationPart(st, KindInput, "input", parent)}
	c.buildPart(st, input)
	output := &Output{node: c.operationPart(st, KindOutput, "output", parent)}
	c.buildPart(st, output)
	return operation{input, output, branch{schema: children{nodes: []Node{input, output}}}}
}

func (c *compiler) operationPart(st *syntax.Statement, kind NodeKind, name string, parent Node) node {
	part := node{kind: kind, name: name, module: c.module, parent: parent, location: Location(st.Pos), expansion: c.expansion}
	if written := st.Sub(name); written != nil {
		part.location, part.attached = Location(written.Pos), c.attach(written)
	}
	return part
}

// buildPart adds the nodes of part, the input or output of the operation that st
// defines.
func (c *compiler) buildPart(st *syntax.Statement, part BranchNode) {
	if c.unit.mayLack(st, part.Name()) {
		c.incomplete[placeOf(part, nil)] = true
	}
	written := st.Sub(part.Name())
	if written == nil {
		return
	}
	c.depth++
	defer func() { c.depth-- }()
	part.sealedBranch().schema.nodes = c.buildNodes(written, part)
	c.origins[part] = origin{written, c.unit, c.expansion}
}

// checkPlacement reports the action or notification statement st if a node that
// it defines cannot be below parent (RFC 7950 §7.15, §7.16). The grammar has
// excluded most of these cases, but not those that a uses or augment leads to.
func (c *compiler) checkPlacement(st *syntax.Statement, parent Node) {
	reject := func(where string, around Node) {
		d := diagnosticAt(CodeSyntaxError, Location(st.Pos), st.Keyword, fmt.Sprintf("%s %q cannot be %s", st.Keyword, st.Arg, where))
		var cause *expansion
		if around != nil {
			d.Related = []Location{around.Location()}
			d = c.about(around, d)
			cause = commonExpansion(c.expansion, around.sealedNode().expansion)
		}
		c.reportWithin(d, cause)
	}
	if parent == nil {
		if st.Keyword == "action" && !c.unused { // an unused grouping can be meant for a container
			reject("at the top level of a module", nil)
		}
		return
	}
	if parent.Kind() == KindCase {
		reject(fmt.Sprintf("directly in case %q", parent.Name()), parent)
		return
	}
	for around := parent; around != nil; around = around.Parent() {
		if around.sealedNode().startsOperation() {
			reject(fmt.Sprintf("inside %s, %q", kindOf(around), around.Name()), around)
			return
		}
		if list, ok := around.(*List); ok && list.keyless {
			reject(fmt.Sprintf("inside list %q, which has no key", list.name), list)
			return
		}
	}
}
