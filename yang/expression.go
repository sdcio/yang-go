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
	"unicode/utf8"

	"github.com/sdcio/yang-go/internal/syntax"
	parser "github.com/sdcio/yang-go/internal/xpath"
	"github.com/sdcio/yang-go/yang/xpath"
)

// WhenExpr is a condition for a node to exist. Its fields must not be changed,
// because nodes share it.
type WhenExpr struct {
	Raw  string // as written
	Expr xpath.Expr
}

// MustExpr is a constraint on valid data. Its fields must not be changed,
// because nodes share it.
type MustExpr struct {
	Raw          string // as written
	Expr         xpath.Expr
	ErrorMessage string
	ErrorAppTag  string
	Extensions   []*ExtensionInstance // written directly in the must statement
}

// mustKey identifies equal MustExpr values. The statement is that of the extensions,
// and zero if there are none.
type mustKey struct {
	raw                       string
	expr                      xpath.Expr
	errorMessage, errorAppTag string
	extended                  placed
}

// expressionCache lets equal expressions share memory.
type expressionCache struct {
	parsed  map[boundText]xpath.Expr // nil if there is an error
	whens   map[WhenExpr]*WhenExpr
	musts   map[mustKey]*MustExpr
	checked map[placed]bool // what does not depend on the node is reported; see checkOnce
	atRoot  map[origin]bool // CodeXPathUnprefixedAtRoot is decided
}

// boundText is an expression in a file, which gives prefixes their meaning. The
// other names are in the namespace context.
type boundText struct {
	unit    *unit
	text    string
	context string
}

func newExpressionCache() expressionCache {
	return expressionCache{
		map[boundText]xpath.Expr{}, map[WhenExpr]*WhenExpr{}, map[mustKey]*MustExpr{}, map[placed]bool{}, map[origin]bool{},
	}
}

// compileExpressions compiles the when and must statements that hold for nodes
// and all nodes below them.
func (c *compiler) compileExpressions(nodes []Node) {
	for _, n := range nodes {
		common := n.sealedNode()
		around := contextAround(n)
		context := around
		if common.inDataView() || common.startsOperation() {
			context = xpathContext{namespace: n.Namespace()}
		}
		for _, o := range c.statementsOf(n, "when") {
			common.when = c.appendWhen(common.when, o, context)
		}
		for _, o := range c.conditions[n] {
			if o.statement.Keyword == "when" {
				common.when = c.appendWhen(common.when, o, around)
			}
		}
		for _, o := range c.statementsOf(n, "must") {
			if expr := c.compileExpression(o, context); expr != nil {
				common.must = append(common.must, c.shareMust(o, expr))
			}
		}
		if inside := branchOf(n); inside != nil {
			c.compileExpressions(inside.schema.nodes)
		}
	}
}

func (c *compiler) appendWhen(whens []*WhenExpr, o origin, context xpathContext) []*WhenExpr {
	expr := c.compileExpression(o, context)
	if expr == nil {
		return whens
	}
	return append(whens, share(c.expressions.whens, WhenExpr{o.statement.Arg, expr}))
}

// shareMust returns the constraint of the must statement o, which means expr.
func (c *compiler) shareMust(o origin, expr xpath.Expr) *MustExpr {
	key := mustKey{
		raw:          o.statement.Arg,
		expr:         expr,
		errorMessage: argument(o.statement, "error-message"),
		errorAppTag:  argument(o.statement, "error-app-tag"),
	}
	extensions := c.extensionsIn(o.statement, o.unit)
	if extensions != nil {
		key.extended = placed{o.statement, o.unit}
	}
	if c.expressions.musts[key] == nil {
		c.expressions.musts[key] = &MustExpr{key.raw, expr, key.errorMessage, key.errorAppTag, extensions}
	}
	return c.expressions.musts[key]
}

// share returns the first pointer to a value equal to v.
func share[T comparable](known map[T]*T, v T) *T {
	if known[v] == nil {
		known[v] = &v
	}
	return known[v]
}

// xpathContext is what the context node of an expression means for its names.
type xpathContext struct {
	namespace string // of names without a prefix
	root      bool   // the context node is the root, and namespace is a guess
}

// contextAround returns the context of a condition on n whose context node is
// around n: the closest data node, RPC, action or notification (RFC 7950 §7.21.5
// with errata 4794 and 5807). The parameters of an operation are the children of
// the node that stands for it (§6.4.1), so an input or output is not one.
//
// If there is no such node, the outermost choice around n gives the namespace, or
// else n itself, which belongs to the module with the uses or augment.
func contextAround(n Node) xpathContext {
	outermost := n
	for at := n.Parent(); at != nil; at = at.Parent() {
		if at.sealedNode().inDataView() || at.sealedNode().startsOperation() {
			return xpathContext{namespace: at.Namespace()}
		}
		outermost = at
	}
	return xpathContext{outermost.Namespace(), true}
}

// compileExpression returns nil if o, a when or must statement, has an error.
func (c *compiler) compileExpression(o origin, context xpathContext) xpath.Expr {
	key := boundText{o.unit, o.statement.Arg, context.namespace}
	expr, known := c.expressions.parsed[key]
	needsNames := context.root && !c.unused && !c.expressions.atRoot[o]
	c.unit, c.expansion = o.unit, o.expansion
	check := c.checkOnce(o.statement)
	if known && !check && !needsNames {
		return expr
	}

	parsed, err := parser.Parse(o.statement.Arg, context.namespace, func(prefix string) string {
		if d := o.unit.prefixes[prefix]; d != nil {
			return d.namespace
		}
		return ""
	})
	if check {
		c.checkExpression(o.statement, parsed, err)
	}
	if err != nil {
		c.expressions.parsed[key] = nil
		return nil
	}
	if needsNames {
		c.expressions.atRoot[o] = true
		if len(parsed.Unprefixed) > 0 {
			name := parsed.Unprefixed[0]
			d := c.diagnosticIn(CodeXPathUnprefixedAtRoot, o.statement, name.Start, name.Stop, fmt.Sprintf(
				"%q has no prefix, and the context node is the root, which has no namespace; it is read as a name in %q", name.Text, context.namespace))
			c.reportWithin(d, nil)
		}
	}
	if expr == nil {
		expr = parsed.Tree
		if len(parsed.Unprefixed) == 0 {
			expr = c.withoutContext(key, expr)
		}
		c.expressions.parsed[key] = expr
	}
	return expr
}

// checkOnce reports whether st, a when or must statement, has not been checked
// yet. Files can be shared by modules, and an error in a grouping counts only in
// those that use it. So each module checks what is in an expansion, and
// reportWithin leaves out what is known.
func (c *compiler) checkOnce(st *syntax.Statement) bool {
	key := placed{statement: st}
	if c.expansion != nil {
		key.unit = c.unit
	}
	checked := c.expressions.checked[key]
	c.expressions.checked[key] = true
	return !checked
}

// withoutContext returns the first tree for an expression that means the same in
// every context.
func (c *compiler) withoutContext(key boundText, expr xpath.Expr) xpath.Expr {
	key.context = ""
	if first := c.expressions.parsed[key]; first != nil {
		return first
	}
	c.expressions.parsed[key] = expr
	return expr
}

// checkConditions reports what is wrong with the when statement of st, a uses or
// augment statement that adds no nodes.
func (c *compiler) checkConditions(st *syntax.Statement) {
	when := st.Sub("when")
	if when == nil || !c.checkOnce(when) {
		return
	}
	parsed, err := parser.Parse(when.Arg, "", func(string) string { return "" })
	c.checkExpression(when, parsed, err)
}

// checkExpression reports what is wrong with the argument of st, whatever node it
// holds for.
func (c *compiler) checkExpression(st *syntax.Statement, e *parser.Expression, err *parser.Error) {
	if err != nil {
		c.report(c.diagnosticIn(CodeSyntaxError, st, err.Start, err.Stop, "invalid expression: "+err.Message))
		return
	}
	undeclared := map[string]bool{} // reported once
	for _, name := range e.Prefixed {
		prefix, _, _ := strings.Cut(name.Text, ":")
		if _, declared := c.unit.prefixes[prefix]; declared || undeclared[prefix] {
			continue
		}
		undeclared[prefix] = true
		if !c.unit.file.gaps.MayDefine("prefix", prefix) {
			c.report(c.diagnosticIn(CodeSyntaxError, st, name.Start, name.Stop,
				fmt.Sprintf("the prefix of %q is not declared in this file", name.Text)))
		}
	}
	type fault struct {
		code     DiagnosticCode
		function string
	}
	reported := map[fault]bool{} // at the first call
	slices.SortFunc(e.Calls, func(a, b parser.Call) int { return cmp.Compare(a.Start, b.Start) })
	for _, call := range e.Calls {
		reject := func(code DiagnosticCode, format string, args ...any) {
			if !reported[fault{code, call.Text}] {
				reported[fault{code, call.Text}] = true
				c.report(c.diagnosticIn(code, st, call.Start, call.Stop, fmt.Sprintf(format, args...)))
			}
		}
		prefix, _, prefixed := strings.Cut(call.Text, ":")
		f, standard := functions[call.Text]
		switch {
		case prefixed && undeclared[prefix]:
			continue
		case !standard:
			reject(CodeXPathNonStandardFunction, "neither XPath 1.0 nor YANG 1.1 has a function %q", call.Text)
			continue
		case f.yang11 && c.unit.file.version == syntax.Version1:
			reject(CodeXPathFunctionRequiresYang11, "function %q is part of YANG 1.1, but this file is written in YANG 1", call.Text)
		}
		if call.Args < f.min || f.max != anyNumber && call.Args > f.max {
			reject(CodeXPathFunctionArity, "function %q takes %s, not %d", call.Text, f.arity(), call.Args)
		}
	}
}

// diagnosticIn returns a diagnostic about the bytes from start to stop of the
// argument of st. If their place in the file is not known, its position is that of the
// argument, and the message has the number of the character.
func (c *compiler) diagnosticIn(code DiagnosticCode, st *syntax.Statement, start, stop int, message string) Diagnostic {
	if pos, ok := st.PositionIn(start, stop); ok {
		return diagnosticAt(code, Location(pos), st.Keyword, message)
	}
	return diagnosticAt(code, Location(st.ArgPos), st.Keyword,
		fmt.Sprintf("%s (at character %d of the argument)", message, utf8.RuneCountInString(st.Arg[:start])+1))
}

// xpathFunction describes the arguments that a function takes.
type xpathFunction struct {
	min, max int
	yang11   bool // it does not exist in YANG 1.0
}

const anyNumber = -1

func (f xpathFunction) arity() string {
	switch {
	case f.max == anyNumber:
		return fmt.Sprintf("at least %d arguments", f.min)
	case f.min != f.max:
		return fmt.Sprintf("%d to %d arguments", f.min, f.max)
	case f.min == 1:
		return "1 argument"
	}
	return fmt.Sprintf("%d arguments", f.min)
}

// functions has the core function library (XPath 1.0 §4) and what YANG adds
// (RFC 6020 §6.4.1, RFC 7950 §10).
var functions = map[string]xpathFunction{
	"last":                 {min: 0, max: 0},
	"position":             {min: 0, max: 0},
	"count":                {min: 1, max: 1},
	"id":                   {min: 1, max: 1},
	"local-name":           {min: 0, max: 1},
	"namespace-uri":        {min: 0, max: 1},
	"name":                 {min: 0, max: 1},
	"string":               {min: 0, max: 1},
	"concat":               {min: 2, max: anyNumber},
	"starts-with":          {min: 2, max: 2},
	"contains":             {min: 2, max: 2},
	"substring-before":     {min: 2, max: 2},
	"substring-after":      {min: 2, max: 2},
	"substring":            {min: 2, max: 3},
	"string-length":        {min: 0, max: 1},
	"normalize-space":      {min: 0, max: 1},
	"translate":            {min: 3, max: 3},
	"boolean":              {min: 1, max: 1},
	"not":                  {min: 1, max: 1},
	"true":                 {min: 0, max: 0},
	"false":                {min: 0, max: 0},
	"lang":                 {min: 1, max: 1},
	"number":               {min: 0, max: 1},
	"sum":                  {min: 1, max: 1},
	"floor":                {min: 1, max: 1},
	"ceiling":              {min: 1, max: 1},
	"round":                {min: 1, max: 1},
	"current":              {min: 0, max: 0},
	"re-match":             {min: 2, max: 2, yang11: true},
	"deref":                {min: 1, max: 1, yang11: true},
	"derived-from":         {min: 2, max: 2, yang11: true},
	"derived-from-or-self": {min: 2, max: 2, yang11: true},
	"enum-value":           {min: 1, max: 1, yang11: true},
	"bit-is-set":           {min: 2, max: 2, yang11: true},
}
