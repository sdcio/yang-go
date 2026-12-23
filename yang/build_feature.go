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
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// feature is a feature statement under compilation.
type feature struct {
	statement *syntax.Statement
	unit      *unit
	links     []link[*feature] // the features that its if-feature statements name
	ambiguous bool             // its name is defined twice in the module
	compiled  *Feature
}

// resolveFeatures compiles the features of all modules and the conditions that
// they have themselves.
func (c *compiler) resolveFeatures() {
	var all []*feature
	for _, d := range c.drafts {
		d.features = map[string]*feature{}
		for _, u := range d.units {
			for _, st := range u.file.root.Subs {
				if st.Keyword == "feature" {
					all = append(all, c.collectFeature(st, u, len(all)))
				}
			}
		}
	}
	for _, f := range all {
		for _, st := range f.statement.Subs {
			if st.Keyword != "if-feature" {
				continue
			}
			expr := c.buildIfFeature(st, f.unit)
			if expr == nil {
				continue
			}
			f.compiled.ifFeatures = append(f.compiled.ifFeatures, expr)
			linked := map[int]bool{}
			for _, op := range expr.program {
				if op >= 0 && !linked[op] {
					linked[op] = true
					f.links = append(f.links, link[*feature]{st, all[op]})
				}
			}
		}
	}
	findCycles(all, func(f *feature) []link[*feature] { return f.links },
		func(closing *syntax.Statement, others []*syntax.Statement) {
			c.rejectLink(CodeFeatureCycle, closing, "the feature depends on itself, directly or through others", others...)
		})
	c.schema.features = dependenciesFirst(all)
}

func (c *compiler) collectFeature(st *syntax.Statement, u *unit, index int) *feature {
	d := u.draft
	f := &feature{statement: st, unit: u, compiled: &Feature{
		name:        st.Arg,
		module:      d.Module,
		status:      statuses[argument(st, "status")],
		description: argument(st, "description"),
		reference:   argument(st, "reference"),
		location:    Location(st.Pos),
		index:       index,
		extensions:  c.extensionsIn(st, u),
	}}
	d.Module.features = append(d.Module.features, f.compiled)
	if first := d.features[st.Arg]; first != nil {
		c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("feature %q is already defined", st.Arg), first.statement)
		first.ambiguous = true
	} else {
		d.features[st.Arg] = f
	}
	return f
}

// dependenciesFirst sorts features so that each comes after those that its
// conditions name. It leaves out those that depend on a circle.
func dependenciesFirst(all []*feature) []*Feature {
	waiting := make([]int, len(all)) // number of links to features that are not sorted yet
	dependents := make([][]*feature, len(all))
	var ready []*feature
	for i, f := range all {
		waiting[i] = len(f.links)
		if waiting[i] == 0 {
			ready = append(ready, f)
		}
		for _, l := range f.links {
			target := l.target.compiled.index
			dependents[target] = append(dependents[target], f)
		}
	}
	var sorted []*Feature
	for i := 0; i < len(ready); i++ {
		f := ready[i].compiled
		sorted = append(sorted, f)
		for _, dependent := range dependents[f.index] {
			waiting[dependent.compiled.index]--
			if waiting[dependent.compiled.index] == 0 {
				ready = append(ready, dependent)
			}
		}
	}
	return sorted
}

// findFeature returns the feature that name in the if-feature statement st of u
// refers to. It returns nil if there is none or its meaning is not clear, which is
// reported here or was when the cause was found. Under PolicyTolerant a feature that
// is not defined has the index opUndefined instead.
func (c *compiler) findFeature(st *syntax.Statement, name string, u *unit) *feature {
	d, local, ok := c.resolve(u, st, name)
	if !ok {
		return nil
	}
	f := d.features[local]
	switch {
	case f == nil:
		if d.lacksUnit || d.mayDefine("feature", local) {
			return nil
		}
		if c.policy.Mode == PolicyTolerant {
			c.rejectLink(CodeIfFeatureUndefined, st, fmt.Sprintf("feature %q is not defined, so it is never enabled", name))
			return &feature{compiled: &Feature{name: local, module: d.Module, index: opUndefined}}
		}
		c.rejectLink(CodeUnknownFeature, st, fmt.Sprintf("feature %q is not defined", name))
		return nil
	case f.ambiguous:
		return nil
	case d == u.draft && !u.sees(f.unit):
		owner := f.unit.file
		if !u.mayLackView(owner, "feature", local) {
			c.rejectLink(CodeUnknownFeature, st, u.invisible("feature", name, owner), f.statement)
		}
		return nil
	}
	return f
}

// nodeConditions returns the if-feature conditions of n: those that hold for the
// node itself, and those of the uses and augment statements that added it.
func (c *compiler) nodeConditions(n Node) []*IfFeatureExpr {
	var exprs []*IfFeatureExpr
	add := func(o origin) {
		c.expansion = o.expansion
		if expr := c.buildIfFeature(o.statement, o.unit); expr != nil {
			exprs = append(exprs, expr)
		}
	}
	for _, o := range c.statementsOf(n, "if-feature") {
		add(o)
	}
	for _, o := range c.conditions[n] {
		if o.statement.Keyword == "if-feature" {
			add(o)
		}
	}
	return exprs
}

// buildIfFeatures compiles the if-feature statements directly below st, a
// statement of u.
func (c *compiler) buildIfFeatures(st *syntax.Statement, u *unit) []*IfFeatureExpr {
	var exprs []*IfFeatureExpr
	for _, sub := range st.Subs {
		if sub.Keyword == "if-feature" {
			if expr := c.buildIfFeature(sub, u); expr != nil {
				exprs = append(exprs, expr)
			}
		}
	}
	return exprs
}

// buildIfFeature compiles the if-feature statement st of u. It returns nil if a
// feature is not known, which is reported once.
func (c *compiler) buildIfFeature(st *syntax.Statement, u *unit) *IfFeatureExpr {
	key := placed{st, u}
	expr, known := c.ifFeatures[key]
	if !known {
		expr = c.parseIfFeature(st, u)
		c.ifFeatures[key] = expr
	}
	return expr
}

func (c *compiler) parseIfFeature(st *syntax.Statement, u *unit) *IfFeatureExpr {
	tokens := featureTokens(st.Arg)
	features := map[string]*feature{}
	complete := true
	identity := strings.Builder{} // the text and the features that it names
	identity.WriteString(st.Arg)
	for _, token := range tokens {
		if token.role != 'f' {
			continue
		}
		f, known := features[token.text]
		if !known {
			f = c.findFeature(st, token.text, u)
			features[token.text] = f
			complete = complete && f != nil
		}
		switch {
		case !complete:
		case f.compiled.index == opUndefined:
			fmt.Fprintf(&identity, " %s:%s", f.compiled.module.name, f.compiled.name)
		default:
			fmt.Fprintf(&identity, " %d", f.compiled.index)
		}
	}
	if !complete {
		return nil
	}
	if shared := c.ifFeatureTexts[identity.String()]; shared != nil {
		return shared
	}
	expr := &IfFeatureExpr{Raw: st.Arg, index: len(c.schema.conditions)}
	expr.Expr, expr.program = parseFeatureExpr(tokens, features)
	c.schema.conditions = append(c.schema.conditions, expr)
	c.ifFeatureTexts[identity.String()] = expr
	return expr
}

// featureToken is a part of an if-feature expression. Its role is f for a feature,
// n, a or o for the operators, or a parenthesis.
type featureToken struct {
	text string
	role byte
}

// featureTokens splits s, a valid if-feature expression.
//
// The words not, and, or are operators or names of features. Only one reading
// makes the whole expression valid. It is found from the end, where an operand is
// complete: what follows a word then tells what it is.
func featureTokens(s string) []featureToken {
	var tokens []featureToken
	for s = strings.TrimLeft(s, " \t\r\n"); s != ""; s = strings.TrimLeft(s, " \t\r\n") {
		length := strings.IndexAny(s, " \t\r\n()")
		switch length {
		case -1:
			length = len(s)
		case 0:
			length = 1 // a parenthesis
		}
		tokens = append(tokens, featureToken{text: s[:length]})
		s = s[length:]
	}
	operandFollows := false
	for i := range slices.Backward(tokens) {
		token := &tokens[i]
		switch {
		case token.text == "(" || token.text == ")":
			token.role = token.text[0]
			operandFollows = token.text == "("
		case !operandFollows:
			token.role = 'f'
			operandFollows = true
		case token.text == "not":
			token.role = 'n'
		default: // and, or
			token.role = token.text[0]
			operandFollows = false
		}
	}
	return tokens
}

// parseFeatureExpr returns the expression that tokens form and its postfix form.
// It does not recurse, so that a long expression cannot exhaust the call stack.
func parseFeatureExpr(tokens []featureToken, features map[string]*feature) (FeatureExpr, []int) {
	var (
		operands []FeatureExpr
		pending  []byte // operators and open parentheses
		program  []int
	)
	// apply applies the pending operators that bind at least as tightly as one of
	// the given strength.
	strengths := map[byte]int{'n': 3, 'a': 2, 'o': 1, '(': 0}
	apply := func(strength int) {
		for len(pending) > 0 && strengths[pending[len(pending)-1]] >= strength {
			operator := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			last := len(operands) - 1
			if operator == 'n' {
				operands[last] = FeatureNot{operands[last]}
				program = append(program, opNot)
				continue
			}
			left, right := operands[last-1], operands[last]
			operands = operands[:last]
			if operator == 'a' {
				operands[last-1] = FeatureAnd{left, right}
				program = append(program, opAnd)
			} else {
				operands[last-1] = FeatureOr{left, right}
				program = append(program, opOr)
			}
		}
	}
	for _, token := range tokens {
		switch token.role {
		case 'f':
			f := features[token.text].compiled
			operands = append(operands, FeatureRef{f.module.name, f.name})
			program = append(program, f.index)
		case 'n', '(':
			pending = append(pending, token.role)
		case ')':
			apply(1)
			pending = pending[:len(pending)-1]
		default:
			apply(strengths[token.role])
			pending = append(pending, token.role)
		}
	}
	apply(1)
	return operands[0], program
}
