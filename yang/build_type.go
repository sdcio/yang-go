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
	name := typeName{kind: builtinTypes[typ.Arg]}
	if name.kind == 0 {
		td := c.findTypedef(typ, s)
		if td == nil {
			return nil
		}
		name.typedef = c.compileTypedef(td, typ)
		if name.typedef == nil {
			return nil
		}
		name.kind = name.typedef.typ.kind
	}
	if t := c.plainTypes[name]; t != nil && len(typ.Subs) == 0 {
		return t
	}

	t := &Type{kind: name.kind, typedef: name.typedef}
	if t.typedef != nil {
		t.derivedFrom = t.typedef.typ
	}
	if !c.restrict(t, typ, s) {
		return nil
	}
	t.merge()
	if len(typ.Subs) == 0 {
		c.plainTypes[name] = t
	}
	return t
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
// one that is missing.
func (c *compiler) checkTypeRules(t *Type, typ *syntax.Statement, version syntax.Version) bool {
	for _, sub := range typ.Subs {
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
		c.rejectStatement(typ, fmt.Sprintf("type %q requires a %q substatement", typ.Arg, keyword))
		return false
	}
	return true
}

func (c *compiler) rejectStatement(st *syntax.Statement, message string) {
	c.report(diagnosticAt(CodeSyntaxError, Location(st.Pos), st.Keyword, message))
}

// restrict adds what the substatements of typ say to t. It returns false after
// reporting an error.
func (c *compiler) restrict(t *Type, typ *syntax.Statement, s *scope) bool {
	if !c.checkTypeRules(t, typ, s.unit.file.version) {
		return false
	}
	if digits := typ.Sub("fraction-digits"); digits != nil {
		n, _ := strconv.ParseUint(digits.Arg, 10, 8) // the grammar allows 1 to 18
		t.fractionDigits = uint8(n)
	}
	t.requireInstance = t.refersToInstance() && (t.derivedFrom == nil || t.derivedFrom.requireInstance)
	ok := true
	if typ.Sub("enum") != nil {
		t.names, ok = c.assignNames(typ, enumNumbers, t.derivedFrom)
	} else if typ.Sub("bit") != nil {
		t.names, ok = c.assignNames(typ, bitNumbers, t.derivedFrom)
	}
	for _, sub := range typ.Subs {
		switch sub.Keyword {
		case "range":
			t.ranges = c.parseIntervals(sub, t.allowedRanges())
			ok = ok && t.ranges != nil
		case "length":
			t.lengths = c.parseIntervals(sub, t.allowedLengths())
			ok = ok && t.lengths != nil
		case "require-instance":
			t.requireInstance = sub.Arg == "true" && t.refersToInstance()
		case "type":
			if version := s.unit.file.version; version == syntax.Version1 && (sub.Arg == "empty" || sub.Arg == "leafref") {
				c.rejectArgument(sub, fmt.Sprintf("a union cannot have a member of type %q in YANG %s", sub.Arg, version))
				ok = false
				continue
			}
			member := c.buildType(sub, s)
			t.members = append(t.members, member)
			ok = ok && member != nil
		}
	}
	return ok
}

// allowedRanges returns the values that a range statement in t restricts.
func (t *Type) allowedRanges() []Range {
	switch {
	case t.derivedFrom != nil && t.derivedFrom.effective.ranges != nil:
		return t.derivedFrom.effective.ranges
	case t.kind != BuiltinDecimal64:
		return []Range{integerRanges[t.kind]}
	case t.derivedFrom != nil:
		return []Range{decimalRange(t.derivedFrom.effective.fractionDigits)}
	}
	return []Range{decimalRange(t.fractionDigits)}
}

func (t *Type) allowedLengths() []Range {
	if t.derivedFrom != nil && t.derivedFrom.effective.lengths != nil {
		return t.derivedFrom.effective.lengths
	}
	return []Range{fullLength}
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

// merge computes the Effective Type of t from that of the level below. What t
// restricts replaces what it had there, because it is part of that.
func (t *Type) merge() {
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
