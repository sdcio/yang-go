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
	"encoding/base64"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sdcio/yang-go/internal/syntax"
)

// defaultFault tells why a value is not a valid default. The code is zero if it is
// valid, or if an error that is reported leaves that open.
type defaultFault struct {
	code    DiagnosticCode
	problem string
}

// invalid is the fault of a value that the builtin type does not have.
func invalid(format string, args ...any) defaultFault {
	return defaultFault{CodeInvalidDefault, fmt.Sprintf(format, args...)}
}

// violation is the fault of a value that only a range, length or pattern excludes.
func violation(format string, args ...any) defaultFault {
	return defaultFault{CodeDefaultViolatesRestriction, fmt.Sprintf(format, args...)}
}

// defaultValue is the argument of a default statement under examination.
type defaultValue struct {
	*compiler
	text     string
	unit     *unit          // of the default statement, which gives prefixes their meaning
	version  syntax.Version // whose rules apply to conditional enums and bits
	rejected map[*Type]bool // union members that do not have the value
}

// checkValue tells what is wrong with the argument of the default statement at as
// a value of t. A conditional enum or bit is not valid if version is 1.1.
//
// text is the value to use: the argument, or under PolicyTolerant the argument
// without the whitespace around it, if only that makes it a value of t. The fault
// is then that of text, which can still violate a restriction.
func (c *compiler) checkValue(at placed, version syntax.Version, t *Type) (text string, fault defaultFault) {
	check := func(text string) defaultFault {
		v := defaultValue{compiler: c, text: text, unit: at.unit, version: version, rejected: map[*Type]bool{}}
		return v.fault(t.effective)
	}
	text = at.statement.Arg
	fault = check(text)
	if fault.code != CodeInvalidDefault || c.policy.Mode != PolicyTolerant {
		return text, fault
	}
	if trimmed := strings.Trim(text, " \t\r\n"); trimmed != text {
		if other := check(trimmed); other.code != CodeInvalidDefault {
			return trimmed, other
		}
	}
	return text, fault
}

// fault checks the value against t, an Effective Type.
func (v *defaultValue) fault(t *Type) defaultFault {
	switch t.kind {
	case BuiltinBinary:
		octets, err := base64.StdEncoding.DecodeString(v.text)
		if err != nil {
			return invalid("it is not in base64 encoding")
		}
		return checkLength(len(octets), t)
	case BuiltinBits:
		return v.bitsFault(t)
	case BuiltinBoolean:
		if v.text != "true" && v.text != "false" {
			return invalid("a boolean is true or false")
		}
	case BuiltinDecimal64:
		return v.decimalFault(t)
	case BuiltinEmpty:
		return invalid("the type empty cannot have a default")
	case BuiltinEnumeration:
		return v.nameFault("enum", v.text, t)
	case BuiltinIdentityRef:
		return v.identityFault(t)
	case BuiltinInstanceIdentifier:
		return v.instanceFault()
	case BuiltinLeafRef: // its target is not known
	case BuiltinString:
		if fault := checkLength(utf8.RuneCountInString(v.text), t); fault.code != 0 {
			return fault
		}
		for _, p := range t.patterns {
			if !p.MatchString(v.text) {
				return violation("it does not satisfy pattern %.100q", p.Raw)
			}
		}
	case BuiltinUnion:
		return v.unionFault(t)
	default:
		return v.integerFault(t)
	}
	return defaultFault{}
}

// unionFault returns no fault if any member of t has the value. If one has it
// except for a restriction, that is the fault.
func (v *defaultValue) unionFault(t *Type) defaultFault {
	result := invalid("no member of the union has it")
	for _, member := range t.members {
		if v.rejected[member] {
			continue
		}
		fault := v.fault(member.effective)
		if fault.code == 0 {
			return fault
		}
		v.rejected[member] = true
		if fault.code == CodeDefaultViolatesRestriction && result.code == CodeInvalidDefault {
			result = fault
		}
	}
	return result
}

// checkLength compares a length with the restriction of t.
func checkLength(length int, t *Type) defaultFault {
	if n := (Number{Value: uint64(length)}); t.lengths != nil && !within([]Range{{n, n}}, t.lengths) {
		return violation("its length of %d is not allowed", length)
	}
	return defaultFault{}
}

// checkRange compares n with what the builtin type of t has, which is in all, and
// with the restriction of t.
func checkRange(n Number, all Range, t *Type) defaultFault {
	switch value := []Range{{n, n}}; {
	case !within(value, []Range{all}):
		return invalid("it is too large or too small for the type")
	case t.ranges != nil && !within(value, t.ranges):
		return violation("it is not in the range of the type")
	}
	return defaultFault{}
}

// integerFault takes hexadecimal and octal numbers too, which only a default can
// have (§9.2.1 in both RFCs).
func (v *defaultValue) integerFault(t *Type) defaultFault {
	digits, negative := cutSign(v.text)
	base := 10
	if hex, ok := strings.CutPrefix(digits, "0x"); ok {
		digits, base = hex, 16
	} else if len(digits) > 1 && digits[0] == '0' {
		digits, base = digits[1:], 8
	}
	value, err := strconv.ParseUint(digits, base, 64)
	if err != nil {
		return invalid("it is not an integer that the type has")
	}
	return checkRange(Number{Negative: negative && value != 0, Value: value}, integerRanges[t.kind], t)
}

func (v *defaultValue) decimalFault(t *Type) defaultFault {
	digits, _ := cutSign(v.text)
	whole, fraction, hasPoint := strings.Cut(digits, ".")
	if !isDigits(whole) || hasPoint && !isDigits(fraction) {
		return invalid("it is not a decimal number")
	}
	n, ok := parseNumber(v.text, t.fractionDigits)
	if !ok {
		return invalid("the type has no such number with %d fraction digits", t.fractionDigits)
	}
	return checkRange(n, decimalRange(t.fractionDigits), t)
}

func cutSign(text string) (digits string, negative bool) {
	if text != "" && (text[0] == '+' || text[0] == '-') {
		return text[1:], text[0] == '-'
	}
	return text, false
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func (v *defaultValue) bitsFault(t *Type) defaultFault {
	set := map[string]bool{}
	for _, name := range strings.Fields(v.text) {
		if set[name] {
			return invalid("bit %.100q is repeated", name)
		}
		set[name] = true
		if fault := v.nameFault("bit", name, t); fault.code != 0 {
			return fault
		}
	}
	return defaultFault{}
}

// nameFault checks an enum or bit. In YANG 1.1 it must not depend on a feature
// (RFC 7950 §7.6.4, §7.7.4), at whatever level of the type the condition is.
func (v *defaultValue) nameFault(keyword, name string, t *Type) defaultFault {
	assigned := v.namesOf(t)[name]
	if assigned == nil {
		return invalid("the type has no %s %.100q", keyword, name)
	}
	for ; assigned != nil && v.version != syntax.Version1; assigned = assigned.below {
		if len(assigned.ifFeatures) > 0 {
			return invalid("%s %.100q has an if-feature statement", keyword, name)
		}
	}
	return defaultFault{}
}

// identityFault resolves the name like that in a base statement (§9.10.3 in both
// RFCs).
func (v *defaultValue) identityFault(t *Type) defaultFault {
	d, name, declared := v.unit.resolve(v.text)
	if !declared {
		return v.prefixFault(v.text)
	}
	if d == nil {
		return defaultFault{}
	}
	id := d.identities[name]
	switch {
	case id == nil:
		if d.lacksUnit || d.mayDefine("identity", name) {
			return defaultFault{}
		}
		return invalid("identity %.100q is not defined", v.text)
	case id.ambiguous:
		return defaultFault{}
	case d == v.unit.draft && !v.unit.sees(id.unit):
		if v.unit.mayLackView(id.unit.file, "identity", name) {
			return defaultFault{}
		}
		return invalid("%s", v.unit.invisible("identity", v.text, id.unit.file))
	}
	ancestors, complete := id.ancestors()
	for _, base := range t.bases {
		if !ancestors[base] && complete {
			return invalid("identity %.100q is not derived from %q", v.text, base.module.name+":"+base.name)
		}
	}
	return defaultFault{}
}

// ancestors returns all identities that id is derived from. complete is false if an
// error leaves open whether there are more.
func (id *identity) ancestors() (found map[*Identity]bool, complete bool) {
	found, complete = map[*Identity]bool{}, true
	for pending := []*identity{id}; len(pending) > 0; {
		last := len(pending) - 1
		next := pending[last]
		pending = pending[:last]
		bases := 0
		for _, st := range next.statement.Subs {
			if st.Keyword == "base" {
				bases++
			}
		}
		if next.circular || next.statement.MayLack("base") || bases > len(next.bases) {
			complete = false
		}
		for _, base := range next.bases {
			if !found[base.target.compiled] {
				found[base.target.compiled] = true
				pending = append(pending, base.target)
			}
		}
	}
	return found, complete
}

// prefixFault returns the fault of a name whose prefix the file does not declare.
func (v *defaultValue) prefixFault(name string) defaultFault {
	prefix, _, _ := strings.Cut(name, ":")
	if v.unit.file.gaps.MayDefine("prefix", prefix) {
		return defaultFault{}
	}
	return invalid("the prefix of %.100q is not declared in this file", name)
}

// The rule instance-identifier in RFC 6020 §12 and RFC 7950 §14, by YANG version.
// All names have a prefix (RFC 6020 §9.13.3, RFC 7950 §9.13.2). YANG 1.1 allows
// several predicates only for keys, and no position zero.
var (
	instanceIdentifiers = func() (byVersion [2]*regexp.Regexp) {
		const (
			identifier = `[A-Za-z_][A-Za-z0-9_.-]*`
			name       = identifier + `:` + identifier
			value      = `[ \t]*=[ \t]*(?:"[^"]*"|'[^']*')[ \t]*\]`
			key        = `\[[ \t]*` + name + value
			own        = `\[[ \t]*\.` + value
			position   = `\[[ \t]*(?:[1-9][0-9]*)[ \t]*\]`
			zero       = `\[[ \t]*0[ \t]*\]`
		)
		byVersion[syntax.Version1] = regexp.MustCompile(`^(?:/` + name + `(?:` + key + `|` + own + `|` + position + `|` + zero + `)*)+$`)
		byVersion[syntax.Version11] = regexp.MustCompile(`^(?:/` + name + `(?:(?:` + key + `)+|` + own + `|` + position + `)?)+$`)
		return byVersion
	}()
	quotedValues  = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	prefixedNames = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.-]*:[A-Za-z_][A-Za-z0-9_.-]*`)
)

// instanceFault does not look for the node, because only data can lack it.
func (v *defaultValue) instanceFault() defaultFault {
	if !instanceIdentifiers[v.unit.file.version].MatchString(v.text) {
		return invalid("it is not an instance-identifier in which every name has a prefix")
	}
	names := prefixedNames.FindAllString(quotedValues.ReplaceAllString(v.text, ""), -1)
	i := slices.IndexFunc(names, func(name string) bool {
		_, _, declared := v.unit.resolve(name)
		return !declared
	})
	if i < 0 {
		return defaultFault{}
	}
	return v.prefixFault(names[i])
}
