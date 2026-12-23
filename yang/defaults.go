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

// checkRequireInstance reports the require-instance statement st in typ if t
// refers to no instance, or if typ does not name the builtin type, which only
// erratum 6031 of RFC 7950 allows, with a warning. It returns false if the type
// is not usable.
func (c *compiler) checkRequireInstance(t *Type, typ, st *syntax.Statement) bool {
	switch {
	case !t.refersToInstance():
		c.report(diagnosticAt(CodeInvalidRequireInstance, Location(st.Pos), st.Keyword,
			fmt.Sprintf("type %q is neither a leafref nor an instance-identifier", typ.Arg)))
		return false
	case t.typedef != nil:
		c.report(diagnosticAt(CodeRequireInstanceOnDerivedType, Location(st.Pos), st.Keyword,
			fmt.Sprintf("%q is a derived type; only a built-in type can have a require-instance statement", typ.Arg)))
	}
	return true
}

// recordTypedefDefault records the default statement that holds for td, which has
// just been compiled.
func (c *compiler) recordTypedefDefault(td *typedef) {
	if td.statement.MayLack("default") {
		return
	}
	if st := td.statement.Sub("default"); st != nil {
		c.typedefDefaults[td.compiled] = placed{st, td.scope.unit}
	} else if base := td.compiled.typ.typedef; base != nil {
		c.typedefDefaults[td.compiled] = c.typedefDefaults[base]
	}
}

// addDefault records st as a default statement of n, a leaf-list. first tells that
// it replaces those that n has.
func (c *compiler) addDefault(n Node, st origin, first bool) {
	var before []origin
	if !first {
		before = c.defaultsOf(n)
	}
	c.defaults[n] = append(slices.Clone(before), st)
}

// removeDefault removes default number i of n, a leaf-list.
func (c *compiler) removeDefault(n Node, i int) {
	c.defaults[n] = slices.Delete(slices.Clone(c.defaultsOf(n)), i, i+1)
}

// defaultsOf returns the default statements of n, a leaf, leaf-list or choice, that
// hold after all refines and deviations. There are none if an error leaves them
// open.
func (c *compiler) defaultsOf(n Node) []origin {
	if n.Kind() == KindLeafList {
		if changed, ok := c.defaults[n]; ok {
			return changed
		}
		return c.statementsOf(n, "default")
	}
	if st := c.property(n, "default"); st.statement != nil {
		return []origin{st}
	}
	return nil
}

// checkTypedefDefaults reports the typedefs whose defaults are not valid. A default
// that a typedef inherits is its fault only if the restrictions that it adds
// exclude the value (RFC 6020 §7.3.4, RFC 7950 §7.3.4). The default of a type with
// a leafref has no meaning before a leaf has the type; see checkInheritedDefault.
func (c *compiler) checkTypedefDefaults() {
	c.expansion = nil
	for _, d := range c.drafts {
		for _, u := range d.units {
			for _, td := range u.typedefs {
				if td.compiled == nil || td.compiled.typ.placement != anywhere {
					continue
				}
				value := c.typedefDefaults[td.compiled]
				if value.statement == nil {
					continue
				}
				text, fault := c.checkValue(value, u.file.version, td.compiled.typ)
				td.compiled.defaultValue = text
				if value.statement != td.statement.Sub("default") {
					c.checkNarrowedDefault(origin{statement: td.statement.Sub("type"), unit: u}, td.compiled.typ, value, nil)
					continue
				}
				for _, d := range faultyDefaults(text, fault, value.statement) {
					c.report(d)
				}
			}
		}
	}
}

// faultyDefaults returns the diagnostics about the default statement st, for which
// checkValue returned text and fault.
func faultyDefaults(text string, fault defaultFault, st *syntax.Statement) []Diagnostic {
	var found []Diagnostic
	if text != st.Arg {
		found = append(found, diagnosticAt(CodeDefaultWhitespace, Location(st.ArgPos), st.Keyword,
			fmt.Sprintf("default %.100q is not valid with the whitespace around it; %.100q is used", st.Arg, text)))
	}
	if fault.code != 0 {
		found = append(found, diagnosticAt(fault.code, Location(st.ArgPos), st.Keyword,
			fmt.Sprintf("default %.100q is not valid: %s", text, fault.problem)))
	}
	return found
}

// checkNarrowedDefault reports the type statement at, which defines t, if it
// excludes value, the default of the typedef that it names. A default that is not
// valid for that typedef either is reported there. n has the type; it is nil for the
// type of a typedef.
func (c *compiler) checkNarrowedDefault(at origin, t *Type, value placed, n Node) {
	if len(at.statement.Subs) == 0 {
		return
	}
	version := at.unit.file.version
	_, fault := c.checkValue(value, version, t)
	if fault.code == 0 {
		return
	}
	if _, own := c.checkValue(value, value.unit.file.version, t.derivedFrom); own.code != 0 {
		return
	}
	d := diagnosticAt(fault.code, Location(at.statement.Pos), at.statement.Keyword,
		fmt.Sprintf("default %.100q of type %q is not valid for the restricted type: %s", value.statement.Arg, at.statement.Arg, fault.problem))
	d.Related = []Location{Location(value.statement.Pos)}
	c.expansion = at.expansion
	c.report(c.about(n, d))
}

// checkDefaults reports the defaults of n, a leaf or leaf-list, that are not valid
// for its type, including those that have no effect. inherits tells that the
// default of its typedef has an effect if n has none.
func (c *compiler) checkDefaults(n Node, inherits bool) {
	t := *typeOf(n)
	if t == nil || c.isUnknown(n, "type") || c.isUnknown(n, "default") {
		return
	}
	defaults := c.defaultsOf(n)
	typ := c.property(n, "type")
	if len(defaults) == 0 && inherits && t.typedef != nil {
		c.checkInheritedDefault(n, t, typ)
		return
	}
	for i, st := range defaults {
		text, fault := c.checkValue(placed{st.statement, st.unit}, st.unit.file.version, t)
		if text != st.statement.Arg {
			setDefault(n, i, text)
		}
		for _, d := range faultyDefaults(text, fault, st.statement) {
			if written := c.origins[n].statement; typ.statement != written.Sub("type") || st.statement != written.Sub("default") && n.Kind() == KindLeaf {
				d.Related = []Location{Location(typ.statement.Pos)}
			}
			c.reportDefault(d, st, typ.statement, n)
		}
	}
}

// setDefault makes text the value of default number i of n, a leaf or leaf-list,
// or its only one if it has none.
func setDefault(n Node, i int, text string) {
	switch n := n.(type) {
	case *Leaf:
		n.defaultValue, n.hasDefault = text, true
	case *LeafList:
		n.defaults = slices.Clone(n.defaults)
		if len(n.defaults) == 0 {
			n.defaults = []string{""}
		}
		n.defaults[i] = text
	}
}

// checkInheritedDefault reports the default that n gets from its typedef if it is
// not valid because of what the type statement typ adds or because of the target
// of a leafref. Everything else is a fault of the typedef.
func (c *compiler) checkInheritedDefault(n Node, t *Type, typ origin) {
	value := c.typedefDefaults[t.typedef]
	if value.statement == nil {
		return
	}
	if t.placement == anywhere {
		c.checkNarrowedDefault(typ, t, value, n)
		return
	}
	text, fault := c.checkValue(value, value.unit.file.version, t)
	if text != value.statement.Arg {
		setDefault(n, 0, text) // the typedef keeps its own, because the target decides what is valid
	}
	for _, d := range faultyDefaults(text, fault, value.statement) {
		d.Related = []Location{n.Location()}
		c.reportDefault(d, origin{value.statement, value.unit, n.sealedNode().expansion}, nil, n)
	}
}

// badDefault is a finding about the default of a type with leafrefs.
type badDefault struct {
	code    DiagnosticCode
	value   placed
	typ     *syntax.Statement // of the leaf; nil if the default is that of a typedef
	targets string
}

// reportDefault reports d, which concerns the default statement st of n with the
// type statement typ. The type also depends on the targets of its leafrefs: each
// place where they are others can be wrong on its own, but the same ones are wrong
// for the same reason.
func (c *compiler) reportDefault(d Diagnostic, st origin, typ *syntax.Statement, n Node) {
	cause := commonExpansion(st.expansion, c.property(n, "type").expansion)
	var targets []string
	seen := map[Node]bool{}
	for pending := []Node{n}; len(pending) > 0; {
		last := len(pending) - 1
		next := *typeOf(pending[last])
		pending = pending[:last]
		if next == nil {
			continue
		}
		for _, ref := range leafrefsIn(next) {
			target := ref.typ.path.Target
			if target == nil || seen[target] {
				continue
			}
			seen[target] = true
			targets = append(targets, target.SchemaPath())
			cause = commonExpansion(cause, target.sealedNode().expansion)
			cause = commonExpansion(cause, c.property(target, "type").expansion)
			pending = append(pending, target)
		}
	}
	if len(targets) > 0 {
		key := badDefault{d.Code, placed{st.statement, st.unit}, typ, strings.Join(targets, " ")}
		if c.badDefaults[key] {
			return
		}
		c.badDefaults[key] = true
	}
	c.expansion = st.expansion
	c.reportWithin(c.about(n, d), cause)
}

// foundLeafref is a leafref in a type.
type foundLeafref struct {
	typ     *Type // the outermost level that is a leafref
	derived bool  // the path is not written in the type of the node itself
}

// leafrefsIn returns t if it is a leafref, or the leafrefs among its members.
func leafrefsIn(t *Type) []foundLeafref {
	var found []foundLeafref
	visited := map[*Type]bool{}
	var visit func(t *Type, derived bool)
	visit = func(t *Type, derived bool) {
		if t.placement == anywhere || visited[t] {
			return
		}
		visited[t] = true
		derived = derived || t.derivedFrom != nil
		if t.kind == BuiltinLeafRef {
			found = append(found, foundLeafref{t, derived})
			return
		}
		for t.derivedFrom != nil {
			t = t.derivedFrom
		}
		for _, member := range t.members {
			visit(member, derived)
		}
	}
	visit(t, false)
	return found
}
