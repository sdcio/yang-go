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

// Package grammar checks parsed statements against the grammar of YANG 1.0 and
// YANG 1.1. It judges the form of a module, not whether names and values in it
// refer to something meaningful.
package grammar

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// Check returns every finding in root and its substatements. root is a module
// or submodule that declares the given version.
//
// Statements that break a rule without a recovery are dropped from the tree.
// Every statement that is left has a valid argument and all substatements that
// it requires, except inside extension statements, where nothing is dropped.
// usable is false if root itself does not. It is also false, with a single
// finding, if the statement that selects the version is misspelled.
func Check(root *syntax.Statement, version syntax.Version) (findings []syntax.Finding, usable bool) {
	c := checker{version: version}
	if st := misspelledVersion(root); st != nil {
		c.rejectUnknown(st, root)
		return c.findings, false
	}
	usable = c.check(root, statements[root.Keyword])
	c.reportDisorder()
	return c.findings, usable
}

// misspelledVersion returns an unknown statement that probably selects YANG 1.1,
// or nil. The rules of YANG 1.0 would then reject much of a correct module.
func misspelledVersion(root *syntax.Statement) *syntax.Statement {
	var found *syntax.Statement
	for _, sub := range root.Subs {
		if sub.Keyword == "yang-version" {
			return nil
		}
		if sub.Arg == syntax.Version11.String() && isUnknown(sub) {
			found = sub
		}
	}
	return found
}

// IsStatement reports whether keyword names a YANG statement, of any version.
func IsStatement(keyword string) bool { return statements[keyword] != nil || keyword == "deviate" }

func isUnknown(st *syntax.Statement) bool { return !st.IsExtension() && !IsStatement(st.Keyword) }

type checker struct {
	version  syntax.Version
	findings []syntax.Finding
	disorder disorder
}

func (c *checker) report(rule syntax.Rule, pos syntax.Position, keyword, message string, related ...*syntax.Statement) {
	f := syntax.Finding{Rule: rule, Pos: pos, Keyword: keyword, Message: message}
	for _, st := range related {
		f.Related = append(f.Related, st.Pos)
	}
	c.findings = append(c.findings, f)
}

func (c *checker) reject(st *syntax.Statement, message string, related ...*syntax.Statement) {
	c.report(syntax.RuleGrammar, st.Pos, st.Keyword, message, related...)
}

func (c *checker) rejectUnknown(sub, parent *syntax.Statement) {
	c.reject(sub, fmt.Sprintf("statement %q is not allowed in %q in YANG %s", sub.Keyword, parent.Keyword, c.version))
	sub.Unknown = isUnknown(sub)
}

// check applies the rules of a statement to st and to everything below it. It
// drops what is not usable there, and reports whether st itself is usable.
func (c *checker) check(st *syntax.Statement, rules *statement) (usable bool) {
	c.checkArgument(st, rules.argument)
	usable = !st.BadArg

	written := st.Subs
	st.Subs = nil
	first := make(map[string]*syntax.Statement, len(written))
	unknown := false
	for _, sub := range written {
		if sub.IsExtension() {
			c.checkExtension(sub)
			st.Subs = append(st.Subs, sub)
			continue
		}
		inGrammar := rules.sub(sub.Keyword).count(c.version)
		inTable := find(rules.tableSubs, sub.Keyword).count(c.version)
		if inGrammar == never && inTable == never {
			c.rejectUnknown(sub, st)
			st.Drop(sub)
			unknown = true
			continue
		}
		previous := first[sub.Keyword]
		subUsable := true
		switch {
		case inGrammar.permits(previous):
		case inTable.permits(previous):
			var related []*syntax.Statement
			if previous != nil {
				related = append(related, previous)
			}
			c.report(rules.tableRule, sub.Pos, sub.Keyword, fmt.Sprintf("the grammar of YANG %s does not allow this %q in \"%s %s\"",
				c.version, sub.Keyword, st.Keyword, st.Arg), related...)
		default:
			c.reject(sub, fmt.Sprintf("statement %q occurs more than once in %q", sub.Keyword, st.Keyword), previous)
			subUsable = false
		}
		if previous == nil {
			first[sub.Keyword] = sub
		}
		if subRules := c.rulesFor(sub, st); subRules == nil || !c.check(sub, subRules) {
			subUsable = false
		}
		if subUsable {
			st.Subs = append(st.Subs, sub)
		} else {
			st.Drop(sub)
		}
	}

	for i := range rules.subs {
		sub := &rules.subs[i]
		if sub.count(c.version) != required || st.Sub(sub.keyword) != nil {
			continue
		}
		usable = false
		if first[sub.keyword] == nil && !st.MayLack(sub.keyword) {
			c.reject(st, fmt.Sprintf("statement %q requires a %q substatement", st.Keyword, sub.keyword))
			st.Drop(&syntax.Statement{Keyword: sub.keyword, BadArg: true})
		}
	}
	if len(rules.oneOf) > 0 && !unknown && !containsAny(first, rules.oneOf) && !slices.ContainsFunc(rules.oneOf, st.MayLack) {
		c.report(rules.emptyRule, st.Pos, st.Keyword,
			fmt.Sprintf("statement %q requires at least one substatement such as %q", st.Keyword, rules.oneOf[0]))
	}

	switch st.Keyword {
	case "type":
		if !c.checkTypeFamily(st) {
			return false
		}
	case "refine":
		if c.version == syntax.Version11 && !st.HasBlock {
			c.report(syntax.RuleRefineBlock, st.Pos, st.Keyword, `statement "refine" requires a block in YANG 1.1`)
		}
	case "deviation":
		usable = c.checkDeviates(st) && usable
	case "module", "submodule":
		c.checkRevisionOrder(st)
		if !c.checkSections(written, rules) {
			return usable
		}
	}
	c.checkCanonicalOrder(written, rules)
	return usable
}

// rulesFor selects the rules of sub. It reports a deviate statement that has
// none and marks its argument.
func (c *checker) rulesFor(sub, parent *syntax.Statement) *statement {
	switch sub.Keyword {
	case "augment":
		if parent.Keyword == "uses" {
			return usesAugment
		}
		if parent.IsExtension() {
			return nestedAugment
		}
	case "deviate":
		rules := deviations[sub.Arg]
		if !sub.HasArg {
			c.reject(sub, `statement "deviate" requires an argument`)
			sub.BadArg = true
		} else if rules == nil {
			c.rejectArgument(sub, fmt.Sprintf("unknown kind of deviation %q", sub.Arg))
		}
		return rules
	}
	return statements[sub.Keyword]
}

// checkExtension checks the content of an extension statement. YANG 1.1 allows
// only well-formed YANG statements and further extensions there; YANG 1.0 allows
// any statement.
func (c *checker) checkExtension(st *syntax.Statement) {
	if c.version == syntax.Version1 {
		return
	}
	for _, sub := range st.Subs {
		if sub.IsExtension() {
			c.checkExtension(sub)
			continue
		}
		if isUnknown(sub) {
			c.reject(sub, fmt.Sprintf("%q is not a YANG statement", sub.Keyword))
			continue
		}
		if rules := c.rulesFor(sub, st); rules != nil {
			c.check(sub, rules)
		}
	}
}

func (c *checker) checkArgument(st *syntax.Statement, arg *argument) {
	switch {
	case st.BadArg: // reported when the text was parsed
	case arg == nil && st.HasArg:
		c.rejectArgument(st, fmt.Sprintf("statement %q takes no argument", st.Keyword))
	case arg != nil && !st.HasArg:
		c.reject(st, fmt.Sprintf("statement %q requires an argument", st.Keyword))
		st.BadArg = true
	case arg == featureExpression && isPaddedFeatureExpression(c.version, st.Arg):
		c.report(syntax.RuleFeatureSpace, st.ArgPos, st.Keyword, fmt.Sprintf("the grammar does not allow whitespace around the feature expression %q", st.Arg))
	case arg != nil && !arg.valid(c.version, st.Arg):
		c.rejectArgument(st, fmt.Sprintf("%q is not a valid %s in YANG %s", st.Arg, arg.name, c.version))
	case arg == rangeExpression && strings.Contains(st.Arg, "+"):
		c.report(syntax.RulePlusSign, st.ArgPos, st.Keyword, fmt.Sprintf("the grammar does not allow the plus sign in range %q", st.Arg))
	}
}

func (c *checker) rejectArgument(st *syntax.Statement, message string) {
	st.BadArg = true
	c.report(syntax.RuleGrammar, st.ArgPos, st.Keyword, message)
}

func containsAny(first map[string]*syntax.Statement, keywords []string) bool {
	for _, keyword := range keywords {
		if first[keyword] != nil {
			return true
		}
	}
	return false
}

// checkTypeFamily reports the first substatement that cannot be combined with
// the ones before it, and whether there is none.
func (c *checker) checkTypeFamily(st *syntax.Statement) bool {
	var first *syntax.Statement
	for _, sub := range st.Subs {
		family := typeFamilies[sub.Keyword]
		if family == "" {
			continue
		}
		if first == nil {
			first = sub
		} else if family != typeFamilies[first.Keyword] {
			c.reject(sub, fmt.Sprintf("statement %q cannot be combined with %q", sub.Keyword, first.Keyword), first)
			return false
		}
	}
	return true
}

// checkDeviates reports a not-supported deviation that is not the only one, and
// whether there is none.
func (c *checker) checkDeviates(st *syntax.Statement) bool {
	var first, notSupported *syntax.Statement
	for _, sub := range st.Subs {
		if sub.Keyword != "deviate" {
			continue
		}
		if sub.Arg == "not-supported" && notSupported == nil {
			notSupported = sub
		}
		if first == nil {
			first = sub
		} else if notSupported != nil {
			c.reject(sub, `"deviate not-supported" cannot be combined with another deviate statement`, first)
			return false
		}
	}
	return true
}

// checkRevisionOrder reports the first revision that is newer than the one
// before it.
func (c *checker) checkRevisionOrder(st *syntax.Statement) {
	var previous *syntax.Statement
	for _, sub := range st.Subs {
		if sub.Keyword != "revision" {
			continue
		}
		if previous != nil && sub.Arg > previous.Arg {
			c.report(syntax.RuleRevisionOrder, sub.Pos, sub.Keyword,
				fmt.Sprintf("revision %q is newer than the revision before it", sub.Arg), previous)
			return
		}
		previous = sub
	}
}

// checkSections reports the first of subs, the statements of a module, that
// belongs to an earlier part of it, and whether there is none.
func (c *checker) checkSections(subs []*syntax.Statement, rules *statement) bool {
	section := 0
	var opening *syntax.Statement
	for _, sub := range subs {
		if rules.sub(sub.Keyword) == nil {
			continue
		}
		current, ok := headerSections[sub.Keyword]
		if !ok {
			current = bodySection
		}
		if current < section {
			c.reject(sub, fmt.Sprintf("statement %q must come before %q", sub.Keyword, opening.Keyword), opening)
			return false
		}
		if current > section {
			section, opening = current, sub
		}
	}
	return true
}

// checkCanonicalOrder adds those of subs, the substatements of one statement,
// that are out of the recommended order to the disorder of the file.
func (c *checker) checkCanonicalOrder(subs []*syntax.Statement, rules *statement) {
	rank := -1
	var latest *syntax.Statement
	for _, sub := range subs {
		rule := rules.sub(sub.Keyword)
		if rule == nil {
			continue
		}
		if rule.rank < rank {
			c.disorder.add(sub, latest)
		}
		if rule.rank > rank {
			rank, latest = rule.rank, sub
		}
	}
}

// disorder sums up the statements that are out of canonical order: those that
// follow a statement which usually comes after them.
type disorder struct {
	count         int
	first, before *syntax.Statement // the earliest in the file, and one it follows
}

func (d *disorder) add(st, before *syntax.Statement) {
	d.count++
	if d.first == nil || st.Pos.ByteStart < d.first.Pos.ByteStart {
		d.first, d.before = st, before
	}
}

// reportDisorder makes one finding of all statements that are out of order,
// because generated modules can have thousands of them.
func (c *checker) reportDisorder() {
	d := &c.disorder
	if d.count == 0 {
		return
	}
	total := "1 statement in this file is out of order"
	if d.count > 1 {
		total = fmt.Sprintf("%d statements in this file are out of order", d.count)
	}
	c.report(syntax.RuleCanonicalOrder, d.first.Pos, d.first.Keyword,
		fmt.Sprintf("statement %q usually comes before %q; %s", d.first.Keyword, d.before.Keyword, total), d.before)
}
