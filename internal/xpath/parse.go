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

package xpath

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/sdcio/yang-go/yang/xpath"
)

// The limits keep every walk over a tree from exhausting the stack.
const (
	maxNesting   = 500    // of parentheses, brackets and calls
	maxOperators = 10_000 // that are nested in one another without parentheses
)

// Expression is a parsed expression and what has to be checked in it. The
// offsets are in bytes.
type Expression struct {
	Tree       xpath.Expr
	Calls      []Call
	Prefixed   []Name // all names with a prefix, those of functions and variables included
	Unprefixed []Name // the names of nodes without a prefix
}

// Name is a name as written.
type Name struct {
	Text        string
	Start, Stop int
}

// Call is a call of a function.
type Call struct {
	Name
	Args int
}

// Parse parses s. Nodes without a prefix are in the namespace context, and
// namespaceOf tells what a prefix stands for.
func Parse(s, context string, namespaceOf func(prefix string) string) (*Expression, *Error) {
	p := parser{text: s, context: context, namespaceOf: namespaceOf}
	if p.next(); p.err == nil {
		p.result.Tree = p.binary(1)
	}
	if p.err == nil && p.token.kind != end {
		p.unexpected("an operator")
	}
	if p.err != nil {
		return nil, p.err
	}
	return &p.result, nil
}

// parser reads one token ahead. After an error, which is the first one, the token
// is the end, so that all functions return soon. Their results are not used then.
type parser struct {
	text        string
	context     string
	namespaceOf func(string) string

	token     token
	err       *Error
	nesting   int
	operators int
	result    Expression
}

func (p *parser) next() {
	if p.err != nil {
		return
	}
	t, err := scan(p.text, p.token)
	if err != nil {
		p.fail(err.Message, err.Start, err.Stop)
		return
	}
	p.token = t
}

func (p *parser) fail(message string, start, stop int) {
	if p.err == nil {
		p.err = &Error{message, start, stop}
	}
	p.token = token{start: len(p.text), stop: len(p.text)}
}

func (p *parser) unexpected(want string) {
	found := "the end"
	if p.token.kind != end {
		found = strconv.Quote(p.text[p.token.start:p.token.stop])
	}
	p.fail(fmt.Sprintf("expected %s, found %s", want, found), p.token.start, p.token.stop)
}

func (p *parser) at(text string) bool { return p.token.kind == symbol && p.token.text == text }

// accept skips the symbol text if it is next.
func (p *parser) accept(text string) bool {
	if !p.at(text) {
		return false
	}
	p.next()
	return true
}

func (p *parser) expect(text string) {
	if !p.accept(text) {
		p.unexpected(strconv.Quote(text))
	}
}

// nested parses an expression inside parentheses, brackets or a call.
func (p *parser) nested() xpath.Expr {
	if p.nesting == maxNesting {
		p.fail(fmt.Sprintf("the expression is nested deeper than %d levels", maxNesting), p.token.start, p.token.stop)
		return nil
	}
	p.nesting++
	defer func() { p.nesting-- }()
	return p.binary(1)
}

// operator skips an operator.
func (p *parser) operator() {
	if p.operators++; p.operators > maxOperators {
		p.fail(fmt.Sprintf("the expression has more than %d operators", maxOperators), p.token.start, p.token.stop)
	}
	p.next()
}

// precedence has the operators that associate to the left, except |, which
// binds more tightly than the sign.
var precedence = map[string]int{
	"or": 1, "and": 2, "=": 3, "!=": 3, "<": 4, "<=": 4, ">": 4, ">=": 4,
	"+": 5, "-": 5, "*": 6, "div": 6, "mod": 6,
}

// binary parses operators of at least the given precedence.
func (p *parser) binary(lowest int) xpath.Expr {
	left := p.unary()
	for {
		op := p.token.text
		level := precedence[op]
		if p.token.kind != symbol || level < lowest { // zero for other symbols
			return left
		}
		p.operator()
		left = &xpath.BinaryExpr{Op: op, Left: left, Right: p.binary(level + 1)}
	}
}

func (p *parser) unary() xpath.Expr {
	signs := 0
	for ; p.at("-"); signs++ {
		p.operator()
	}
	e := p.path()
	for p.at("|") {
		p.operator()
		e = &xpath.BinaryExpr{Op: "|", Left: e, Right: p.path()}
	}
	for ; signs > 0; signs-- {
		e = &xpath.UnaryExpr{Op: "-", Operand: e}
	}
	return e
}

var anyDescendant = xpath.Step{Axis: "descendant-or-self", Test: xpath.TestNode}

func (p *parser) path() xpath.Expr {
	path := &xpath.PathExpr{}
	switch {
	case p.accept("/"):
		path.Absolute = true
		if !p.atStep() {
			return path
		}
	case p.accept("//"):
		path.Absolute = true
		path.Steps = append(path.Steps, anyDescendant)
	case p.atStep():
	default:
		start := p.filter()
		switch {
		case p.accept("/"):
		case p.accept("//"):
			path.Steps = append(path.Steps, anyDescendant)
		default:
			return start
		}
		path.Start = start
	}
	for {
		path.Steps = append(path.Steps, p.step())
		switch {
		case p.accept("/"):
		case p.accept("//"):
			path.Steps = append(path.Steps, anyDescendant)
		default:
			return path
		}
	}
}

func (p *parser) atStep() bool {
	switch p.token.kind {
	case name, axis, nodeType:
		return true
	}
	return p.at(".") || p.at("..") || p.at("@")
}

func (p *parser) step() xpath.Step {
	switch {
	case p.accept("."):
		return xpath.Step{Axis: "self", Test: xpath.TestNode}
	case p.accept(".."):
		return xpath.Step{Axis: "parent", Test: xpath.TestNode}
	}
	step := xpath.Step{Axis: "child"}
	if p.token.kind == axis {
		step.Axis = p.token.text
		p.next()
	} else if p.accept("@") {
		step.Axis = "attribute"
	}
	switch p.token.kind {
	case name:
		step.Name = p.name(p.context)
		p.next()
	case nodeType:
		step.Test = nodeTests[p.token.text]
		p.next()
		p.expect("(")
		if step.Test == xpath.TestProcessingInstruction && p.token.kind == literal {
			step.Target = p.token.text
			p.next()
		}
		p.expect(")")
	default:
		p.unexpected("the name of a node")
	}
	step.Predicates = p.predicates()
	return step
}

var nodeTests = map[string]xpath.NodeTest{
	"node":                   xpath.TestNode,
	"text":                   xpath.TestText,
	"comment":                xpath.TestComment,
	"processing-instruction": xpath.TestProcessingInstruction,
}

// name returns the name in the current token, which is in the namespace
// unprefixed if it has no prefix.
func (p *parser) name(unprefixed string) xpath.QName {
	t := p.token
	written := Name{t.text, t.start, t.stop}
	prefix, local, prefixed := strings.Cut(t.text, ":")
	switch {
	case prefixed:
		p.result.Prefixed = append(p.result.Prefixed, written)
		return xpath.QName{Namespace: p.namespaceOf(prefix), Prefix: prefix, Local: local}
	case t.text == "*":
		return xpath.QName{Local: "*"}
	case t.kind == name:
		p.result.Unprefixed = append(p.result.Unprefixed, written)
	}
	return xpath.QName{Namespace: unprefixed, Local: t.text}
}

func (p *parser) predicates() []xpath.Predicate {
	var all []xpath.Predicate
	for p.accept("[") {
		all = append(all, xpath.Predicate{Expr: p.nested()})
		p.expect("]")
	}
	return all
}

// filter parses an operand that is not a path, with its predicates.
func (p *parser) filter() xpath.Expr {
	var e xpath.Expr
	t := p.token
	switch {
	case p.accept("("):
		e = p.nested()
		p.expect(")")
	case t.kind == literal:
		e = &xpath.Literal{Value: t.text}
		p.next()
	case t.kind == number:
		value, _ := strconv.ParseFloat(t.text, 64) // infinite if it is too large
		e = &xpath.Number{Value: value}
		p.next()
	case t.kind == variable:
		e = &xpath.VarRef{Name: p.name("")}
		p.next()
	case t.kind == function:
		call := &xpath.FuncCall{Name: p.name("")}
		p.next()
		p.expect("(")
		if !p.at(")") {
			call.Args = append(call.Args, p.nested())
			for p.accept(",") {
				call.Args = append(call.Args, p.nested())
			}
		}
		p.expect(")")
		p.result.Calls = append(p.result.Calls, Call{Name{t.text, t.start, t.stop}, len(call.Args)})
		e = call
	default:
		p.unexpected("an expression")
		return nil
	}
	if predicates := p.predicates(); predicates != nil {
		return &xpath.FilterExpr{Expr: e, Predicates: predicates}
	}
	return e
}
