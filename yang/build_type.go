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
	"strconv"

	"github.com/sdcio/yang-go/internal/syntax"
)

// typeName is what a type statement refers to.
type typeName struct {
	kind    BuiltinKind
	typedef *Typedef // nil for a builtin type
}

// buildType compiles the type statement typ, which stands in s. It returns nil
// if the type, or one that it depends on, has errors. All are reported by then,
// so callers just leave out what needs the type.
func (c *compiler) buildType(typ *syntax.Statement, s *scope) *Type {
	return c.resolveType(nil, typ, s)
}

// typeFrame is one type statement on the explicit work stack of resolveType.
// If owner is non-nil, the frame compiles owner's type statement.
type typeFrame struct {
	owner    *typedef
	typ      *syntax.Statement
	scope    *scope
	pending  *typedef // typedef waited on before building typ
	result   *Type    // union type whose members are being built
	subIndex int      // next substatement index of a union type
	ok       bool
}

// resolveType compiles typ (and, if owner is non-nil, finishes owner) using an
// explicit stack so long typedef or union chains cannot exhaust the call stack.
func (c *compiler) resolveType(owner *typedef, typ *syntax.Statement, s *scope) *Type {
	if owner != nil {
		c.startTypedef(owner, nil)
	}
	stack := []typeFrame{{owner: owner, typ: typ, scope: s}}
	var final *Type

	finish := func(res *Type) {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if f.owner != nil {
			if res != nil && len(f.owner.statement.Dropped("type")) == 0 {
				f.owner.compiled = newTypedef(f.owner.statement, res, f.owner.scope.unit.draft.Module)
				f.owner.compiled.extensions = c.extensionsIn(f.owner.statement, f.owner.scope.unit)
				c.recordTypedefDefault(f.owner)
			}
			f.owner.state = typedefDone
			c.derivation = c.derivation[:len(c.derivation)-1]
			if len(stack) == 0 {
				final = res
			}
			return
		}
		if len(stack) == 0 {
			final = res
			return
		}
		parent := &stack[len(stack)-1]
		if res != nil && parent.scope.unit.file.version == syntax.Version1 && (res.kind == BuiltinEmpty || res.kind == BuiltinLeafRef) {
			c.rejectYang10UnionMember(f.typ, parent.scope.unit.file.version)
			parent.ok = false
			return
		}
		parent.result.members = append(parent.result.members, res)
		parent.ok = parent.ok && res != nil
	}

	for len(stack) > 0 {
		f := &stack[len(stack)-1]
		if f.result != nil {
			if c.pushNextUnionMember(&stack) {
				continue
			}
			var res *Type
			if f.ok {
				f.result.merge()
				res = f.result
			}
			finish(res)
			continue
		}

		if f.typ == nil {
			finish(nil)
			continue
		}

		name, resolved, pushed := c.resolveTypeName(&stack)
		if pushed {
			continue
		}
		if !resolved {
			finish(nil)
			continue
		}
		plain := len(f.typ.Subs) == 0 && !f.typ.Incomplete()
		if t := c.plainTypes[name]; t != nil && plain {
			finish(t)
			continue
		}

		t := &Type{kind: name.kind, typedef: name.typedef, extensions: c.extensionsIn(f.typ, f.scope.unit)}
		if t.typedef != nil {
			t.derivedFrom = t.typedef.typ
		}
		if t.kind == BuiltinUnion && t.typedef == nil {
			if !c.checkTypeRules(t, f.typ, f.scope.unit.file.version) {
				finish(nil)
				continue
			}
			f.result, f.ok = t, !f.typ.Incomplete()
			continue
		}

		var res *Type
		if c.restrict(t, f.typ, f.scope) {
			t.merge()
			if plain {
				c.plainTypes[name] = t
			}
			res = t
		}
		finish(res)
	}
	return final
}

func (c *compiler) resolveTypeName(stack *[]typeFrame) (name typeName, resolved, pushed bool) {
	f := &(*stack)[len(*stack)-1]
	if td := f.pending; td != nil {
		f.pending = nil
		if td.compiled == nil {
			return typeName{}, false, false
		}
		return typeName{kind: td.compiled.typ.kind, typedef: td.compiled}, true, false
	}
	if kind := builtinTypes[f.typ.Arg]; kind != 0 {
		return typeName{kind: kind}, true, false
	}
	td := c.findTypedef(f.typ, f.scope)
	if td == nil {
		return typeName{}, false, false
	}
	switch td.state {
	case typedefDone:
		if td.compiled == nil {
			return typeName{}, false, false
		}
		return typeName{kind: td.compiled.typ.kind, typedef: td.compiled}, true, false
	case typedefInProgress:
		c.rejectTypedefCycle(td, f.typ)
		return typeName{}, false, false
	}
	f.pending = td
	c.startTypedef(td, f.typ)
	*stack = append(*stack, typeFrame{owner: td, typ: td.statement.Sub("type"), scope: td.scope})
	return typeName{}, false, true
}

func (c *compiler) pushNextUnionMember(stack *[]typeFrame) bool {
	f := &(*stack)[len(*stack)-1]
	version := f.scope.unit.file.version
	for f.subIndex < len(f.typ.Subs) {
		sub := f.typ.Subs[f.subIndex]
		f.subIndex++
		if sub.Keyword != "type" {
			continue
		}
		if version == syntax.Version1 && (sub.Arg == "empty" || sub.Arg == "leafref") {
			c.rejectYang10UnionMember(sub, version)
			f.ok = false
			continue
		}
		*stack = append(*stack, typeFrame{typ: sub, scope: f.scope})
		return true
	}
	return false
}

func (c *compiler) rejectYang10UnionMember(sub *syntax.Statement, version syntax.Version) {
	c.rejectArgument(sub, fmt.Sprintf("a union cannot have a member of type %q in YANG %s", sub.Arg, version))
}

// typeRule states which types a substatement of type can be used with.
type typeRule struct {
	kinds []BuiltinKind
	// restricts tells by YANG version whether the substatement can restrict a
	// derived type. If not, it is only part of naming the builtin type.
	restricts [2]bool
}

var (
	inBoth  = [2]bool{true, true}
	in11    = [2]bool{syntax.Version11: true}
	inNone  = [2]bool{}
	numbers = []BuiltinKind{
		BuiltinInt8, BuiltinInt16, BuiltinInt32, BuiltinInt64,
		BuiltinUint8, BuiltinUint16, BuiltinUint32, BuiltinUint64, BuiltinDecimal64,
	}
)

var typeRules = map[string]typeRule{
	"range":           {numbers, inBoth},
	"length":          {[]BuiltinKind{BuiltinString, BuiltinBinary}, inBoth},
	"pattern":         {[]BuiltinKind{BuiltinString}, inBoth},
	"enum":            {[]BuiltinKind{BuiltinEnumeration}, in11},
	"bit":             {[]BuiltinKind{BuiltinBits}, in11},
	"fraction-digits": {[]BuiltinKind{BuiltinDecimal64}, inNone},
	"path":            {[]BuiltinKind{BuiltinLeafRef}, inNone},
	"base":            {[]BuiltinKind{BuiltinIdentityRef}, inNone},
	"type":            {[]BuiltinKind{BuiltinUnion}, inNone},
}

// requiredInType names the substatement without which a builtin type has no
// meaning.
var requiredInType = map[BuiltinKind]string{
	BuiltinDecimal64:   "fraction-digits",
	BuiltinEnumeration: "enum",
	BuiltinBits:        "bit",
	BuiltinLeafRef:     "path",
	BuiltinIdentityRef: "base",
	BuiltinUnion:       "type",
}

// checkTypeRules reports the first substatement of typ that does not suit t, or
// one that is missing, unless it was left out because of an error.
func (c *compiler) checkTypeRules(t *Type, typ *syntax.Statement, version syntax.Version) bool {
	for _, sub := range typ.Subs {
		if sub.Keyword == "require-instance" && !c.checkRequireInstance(t, typ, sub) {
			return false
		}
		rule, ok := typeRules[sub.Keyword]
		if !ok {
			continue
		}
		if !slices.Contains(rule.kinds, t.kind) {
			c.rejectStatement(sub, fmt.Sprintf("statement %q cannot be used with type %q", sub.Keyword, typ.Arg))
			return false
		}
		if t.typedef != nil && !rule.restricts[version] {
			c.rejectStatement(sub, fmt.Sprintf("statement %q cannot restrict the derived type %q in YANG %s", sub.Keyword, typ.Arg, version))
			return false
		}
	}
	if keyword := requiredInType[t.kind]; t.typedef == nil && keyword != "" && typ.Sub(keyword) == nil {
		if !typ.MayLack(keyword) {
			c.rejectStatement(typ, fmt.Sprintf("type %q requires a %q substatement", typ.Arg, keyword))
		}
		return false
	}
	return true
}

func (c *compiler) rejectStatement(st *syntax.Statement, message string) {
	c.report(diagnosticAt(CodeSyntaxError, Location(st.Pos), st.Keyword, message))
}

// restrict adds what the substatements of typ say to t. It returns false if one
// of them has an error, which is reported here or was when it was left out.
func (c *compiler) restrict(t *Type, typ *syntax.Statement, s *scope) bool {
	if !c.checkTypeRules(t, typ, s.unit.file.version) {
		return false
	}
	if digits := typ.Sub("fraction-digits"); digits != nil {
		n, _ := strconv.ParseUint(digits.Arg, 10, 8) // the grammar allows 1 to 18
		t.fractionDigits = uint8(n)
	}
	t.requireInstance = t.refersToInstance() && (t.derivedFrom == nil || t.derivedFrom.requireInstance)
	ok := !typ.Incomplete()
	assign := func(rule numbering) {
		var assigned bool
		t.names, assigned = c.assignNames(typ, s.unit, rule, t.derivedFrom)
		ok = ok && assigned
	}
	if typ.Sub("enum") != nil {
		assign(enumNumbers)
	} else if typ.Sub("bit") != nil {
		assign(bitNumbers)
	}
	for _, sub := range typ.Subs {
		switch sub.Keyword {
		case "range":
			t.ranges = c.parseIntervals(sub, c.allowedRanges(t))
			ok = ok && t.ranges != nil
		case "length":
			t.lengths = c.parseIntervals(sub, c.allowedLengths(t))
			ok = ok && t.lengths != nil
		case "pattern":
			t.patterns = append(t.patterns, c.buildPattern(sub))
		case "base":
			base := c.findIdentity(sub, s.unit)
			if base == nil {
				ok = false
				continue
			}
			t.bases = append(t.bases, base.compiled)
		case "path":
			t.path = c.buildPath(sub, s.unit)
			ok = ok && t.path != nil
		case "require-instance":
			t.requireInstance = sub.Arg == "true" && t.refersToInstance()
		}
	}
	return ok
}

// allowedRanges returns the values that a range statement in t restricts, with
// a gap between any two intervals.
func (c *compiler) allowedRanges(t *Type) []Range {
	switch {
	case t.derivedFrom != nil && t.derivedFrom.effective.ranges != nil:
		return c.joined(t.derivedFrom.effective.ranges)
	case t.kind != BuiltinDecimal64:
		return []Range{integerRanges[t.kind]}
	case t.derivedFrom != nil:
		return []Range{decimalRange(t.derivedFrom.effective.fractionDigits)}
	}
	return []Range{decimalRange(t.fractionDigits)}
}

func (c *compiler) allowedLengths(t *Type) []Range {
	if t.derivedFrom != nil && t.derivedFrom.effective.lengths != nil {
		return c.joined(t.derivedFrom.effective.lengths)
	}
	return []Range{fullLength}
}

// joined returns the result of join for the intervals of a compiled type, which
// many types can restrict.
func (c *compiler) joined(intervals []Range) []Range {
	key := &intervals[0]
	if c.joinedRanges[key] == nil {
		c.joinedRanges[key] = join(intervals)
	}
	return c.joinedRanges[key]
}

// parseIntervals returns nil after reporting an error in st.
func (c *compiler) parseIntervals(st *syntax.Statement, allowed []Range) []Range {
	intervals, problem := parseIntervals(st.Arg, allowed)
	if problem != "" {
		c.rejectArgument(st, fmt.Sprintf("invalid %s %q: %s", st.Keyword, st.Arg, problem))
	}
	return intervals
}

func (t *Type) refersToInstance() bool {
	return t.kind == BuiltinLeafRef || t.kind == BuiltinInstanceIdentifier
}

// place sets what depends on the level below or on the members: the leafref path
// and what the meaning of t depends on.
func (t *Type) place() {
	switch {
	case t.derivedFrom != nil:
		t.path, t.placement = t.derivedFrom.path, t.derivedFrom.placement
	case t.path != nil && t.path.Absolute:
		t.placement = inModule
	case t.path != nil && t.path.Steps != nil:
		t.placement = atNode
	}
	for _, member := range t.members {
		t.placement = max(t.placement, member.placement)
	}
}

// merge computes the Effective Type of t from that of the level below. What t
// restricts replaces what it had there, because it is part of that. Only patterns
// add up.
func (t *Type) merge() {
	t.place()
	if t.derivedFrom == nil {
		t.effective = t
		return
	}
	below := t.derivedFrom.effective
	merged := *below
	merged.effective = &merged
	changed := false
	if t.ranges != nil {
		merged.ranges, changed = t.ranges, true
	}
	if t.lengths != nil {
		merged.lengths, changed = t.lengths, true
	}
	if t.patterns != nil {
		merged.patterns, changed = slices.Concat(below.patterns, t.patterns), true
	}
	if t.names != nil {
		merged.names, changed = t.names, true
	}
	if t.requireInstance != below.requireInstance {
		merged.requireInstance, changed = t.requireInstance, true
	}
	t.effective = below
	if changed {
		t.effective = &merged
	}
}
