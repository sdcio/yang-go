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

// Package xpath describes the XPath 1.0 expressions of when and must statements
// as trees whose names already carry their namespaces. It does not evaluate them.
//
// Expressions are shared within a schema and must not be changed.
package xpath

// QName is a name with the namespace that it has where the expression is used.
type QName struct {
	Namespace string // empty for a function without a prefix, a variable without one, and *
	Prefix    string // as written; empty if there is none
	Local     string // * in a test for any name
}

// Expr is an expression: a *BinaryExpr, *UnaryExpr, *PathExpr, *FilterExpr,
// *FuncCall, *Literal, *Number or *VarRef. Parentheses only show in how the
// expressions are nested.
type Expr interface{ sealedExpr() }

// BinaryExpr is an operation on two operands. Op is or, and, =, !=, <, <=, >, >=,
// +, -, *, div, mod or |.
type BinaryExpr struct {
	Op          string
	Left, Right Expr
}

// UnaryExpr is a negation. Op is always -.
type UnaryExpr struct {
	Op      string
	Operand Expr
}

// PathExpr is a location path. It starts at the nodes of Start if that is not
// nil, at the root if it is Absolute, and else at the context node. The path /
// has no steps.
type PathExpr struct {
	Start    Expr
	Absolute bool
	Steps    []Step
}

// NodeTest is the kind of nodes that a step selects.
type NodeTest uint8

const (
	TestName                  NodeTest = iota // those with the name of the step
	TestNode                                  // node()
	TestText                                  // text()
	TestComment                               // comment()
	TestProcessingInstruction                 // processing-instruction()
)

// Step is one step of a path. Abbreviations are written out: a is child::a, @a
// is attribute::a, . is self::node(), .. is parent::node(), and // has a step
// descendant-or-self::node() of its own.
type Step struct {
	Axis       string
	Test       NodeTest
	Name       QName  // for TestName only
	Target     string // of TestProcessingInstruction, or empty
	Predicates []Predicate
}

// Predicate is a condition in brackets.
type Predicate struct{ Expr Expr }

// FilterExpr selects some of the nodes of an expression that is not a path, or
// that is in parentheses. It has at least one predicate.
type FilterExpr struct {
	Expr       Expr
	Predicates []Predicate
}

// FuncCall is a call of a function.
type FuncCall struct {
	Name QName
	Args []Expr
}

// Literal is a string. Value has no quotes.
type Literal struct{ Value string }

// Number is a number, which has no sign of its own.
type Number struct{ Value float64 }

// VarRef is a reference to a variable. YANG defines none, so it has no value.
type VarRef struct{ Name QName }

func (*BinaryExpr) sealedExpr() {}
func (*UnaryExpr) sealedExpr()  {}
func (*PathExpr) sealedExpr()   {}
func (*FilterExpr) sealedExpr() {}
func (*FuncCall) sealedExpr()   {}
func (*Literal) sealedExpr()    {}
func (*Number) sealedExpr()     {}
func (*VarRef) sealedExpr()     {}
