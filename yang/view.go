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

import "iter"

// FeatureSet tells which features a device supports.
type FeatureSet interface {
	Enabled(moduleName, featureName string) bool
}

// View shows the part of a schema that exists with a set of features. It is
// immutable and does not change the schema, which can have any number of views.
//
// Its methods take only nodes, enums, bits and identities of its schema.
type View struct {
	schema *Schema
	holds  []uint64 // one bit per condition of the schema
}

// View returns the view for a set of features. A feature is enabled if the set has
// it and its own if-feature conditions hold too. A nil set has no features. That
// is not the same as the schema itself, which hides nothing.
//
// The set is asked once for each feature that the schema defines, and not kept.
// Revisions of one module share the answer. A feature that is not defined, which
// PolicyTolerant accepts, is not enabled, so a condition with "not" can hold.
func (s *Schema) View(enabled FeatureSet) *View {
	v := &View{s, make([]uint64, (len(s.conditions)+63)/64)}
	on := make([]bool, len(s.features))
	evaluated := make([]bool, len(s.conditions))
	var stack []bool
	evaluate := func(expr *IfFeatureExpr) bool {
		if !evaluated[expr.index] {
			evaluated[expr.index] = true
			stack = expr.evaluate(on, stack[:0])
			if stack[0] {
				v.holds[expr.index/64] |= 1 << (expr.index % 64)
			}
		}
		return v.hold(expr)
	}
	for _, f := range s.features { // those that the conditions of f name come before f
		on[f.index] = enabled != nil && enabled.Enabled(f.module.name, f.name)
		for _, expr := range f.ifFeatures {
			on[f.index] = evaluate(expr) && on[f.index]
		}
	}
	for _, expr := range s.conditions {
		evaluate(expr)
	}
	return v
}

// evaluate leaves the value of e as the only element of stack, which is empty at
// first. on has the features that are enabled.
func (e *IfFeatureExpr) evaluate(on, stack []bool) []bool {
	for _, op := range e.program {
		last := len(stack) - 1
		switch op {
		case opNot:
			stack[last] = !stack[last]
		case opAnd:
			stack[last-1] = stack[last-1] && stack[last]
			stack = stack[:last]
		case opOr:
			stack[last-1] = stack[last-1] || stack[last]
			stack = stack[:last]
		case opUndefined:
			stack = append(stack, false)
		default:
			stack = append(stack, on[op])
		}
	}
	return stack
}

// hold reports whether all exprs are true.
func (v *View) hold(exprs ...*IfFeatureExpr) bool {
	for _, expr := range exprs {
		if v.holds[expr.index/64]&(1<<(expr.index%64)) == 0 {
			return false
		}
	}
	return true
}

// Schema returns the schema that v is a view of.
func (v *View) Schema() *Schema { return v.schema }

// IsEnabled reports whether n is in the view: its conditions and those of all nodes
// around it in the Schema View hold, choices and cases included.
func (v *View) IsEnabled(n Node) bool { return v.enabledBelow(n, nil) }

// enabledBelow is IsEnabled for a node below parent, which is in the view or nil.
func (v *View) enabledBelow(n, parent Node) bool {
	for ; n != nil && n != parent; n = n.Parent() {
		if !v.hold(n.sealedNode().ifFeatures...) {
			return false
		}
	}
	return true
}

// IsEnumEnabled reports whether the conditions of e hold, and those that the enum
// has in the types that e restricts.
func (v *View) IsEnumEnabled(e *EnumValue) bool { return v.isNameEnabled((*assignedName)(e)) }

// IsBitEnabled is IsEnumEnabled for a bit.
func (v *View) IsBitEnabled(b *BitValue) bool { return v.isNameEnabled((*assignedName)(b)) }

func (v *View) isNameEnabled(a *assignedName) bool {
	for ; a != nil; a = a.below {
		if !v.hold(a.ifFeatures...) {
			return false
		}
	}
	return true
}

// IsIdentityEnabled reports whether the conditions of id hold. Those of its bases
// have no influence.
func (v *View) IsIdentityEnabled(id *Identity) bool { return v.hold(id.ifFeatures...) }

// dataBelow returns the Data View of parent, or of the schema if parent is nil. It
// is empty if parent is not in the view.
func (v *View) dataBelow(parent BranchNode) (data *children, around Node) {
	if parent == nil {
		return &v.schema.data, nil
	}
	if !v.IsEnabled(parent) {
		return &children{}, parent
	}
	return &parent.sealedBranch().data, parent
}

// DataChildren returns those children of parent in the Data View that are enabled,
// or the top-level nodes of the schema if parent is nil. A parent that is not
// enabled has none.
func (v *View) DataChildren(parent BranchNode) iter.Seq[Node] {
	return func(yield func(Node) bool) {
		data, around := v.dataBelow(parent)
		for _, n := range data.nodes {
			if v.enabledBelow(n, around) && !yield(n) {
				return
			}
		}
	}
}

// DataChild returns the one of DataChildren with the given name, or nil.
func (v *View) DataChild(parent BranchNode, namespace, local string) Node {
	data, around := v.dataBelow(parent)
	if n := data.get(namespace, local); n != nil && v.enabledBelow(n, around) {
		return n
	}
	return nil
}

// DataChildrenByName returns those of DataChildren with the given name from all
// namespaces.
func (v *View) DataChildrenByName(parent BranchNode, local string) []Node {
	data, around := v.dataBelow(parent)
	var matches []Node
	for _, n := range data.byName(local) {
		if v.enabledBelow(n, around) {
			matches = append(matches, n)
		}
	}
	return matches
}

// FindDataPath is Schema.FindDataPath for the nodes in the view. Those that are not
// enabled do not make a path ambiguous.
func (v *View) FindDataPath(path string) (Node, error) {
	return v.schema.find(path, dataOf, v.enabledBelow)
}
