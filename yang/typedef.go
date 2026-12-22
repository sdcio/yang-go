package yang

import (
	"fmt"
	"slices"

	"github.com/sdcio/yang-go/internal/syntax"
)

// scope holds the typedefs that stand directly below one statement. Their names
// are valid everywhere below that statement.
type scope struct {
	unit     *unit
	parent   *scope // nil at the top level of the file
	typedefs map[string]*typedef
}

// typedef is a typedef statement under compilation.
type typedef struct {
	statement *syntax.Statement
	scope     *scope // where it stands
	ambiguous bool   // its name is defined twice in one scope
	state     typedefState
	compiled  *Typedef // nil if the definition has errors
}

type typedefState uint8

const (
	typedefPending typedefState = iota
	typedefInProgress
	typedefDone
)

// typedefStep is one step of a derivation: a typedef being compiled and the type
// statement that led to it, which is nil for the first.
type typedefStep struct {
	typedef   *typedef
	reference *syntax.Statement
}

// resolveTypedefs compiles every typedef of all modules, in any scope and used
// or not, so that types can refer to them. A definition with errors is reported
// once, and what depends on it is not.
func (c *compiler) resolveTypedefs() {
	all := make([][]*typedef, len(c.drafts))
	for i, d := range c.drafts {
		for _, u := range d.units {
			all[i] = append(all[i], u.collectTypedefs()...)
		}
	}
	for _, defs := range all {
		for _, td := range defs {
			c.checkTypedefName(td)
		}
	}
	for i, d := range c.drafts {
		for _, td := range all[i] {
			compiled := c.compileTypedef(td, nil)
			if td.scope.parent == nil && compiled != nil {
				d.Module.typedefs = append(d.Module.typedefs, compiled)
			}
		}
	}
}

// collectTypedefs records the scopes of u and returns its typedefs in the order
// of the file. Extension statements are not searched.
func (u *unit) collectTypedefs() []*typedef {
	var found []*typedef
	u.scopes = map[*syntax.Statement]*scope{}
	var visit func(st *syntax.Statement, outer *scope)
	visit = func(st *syntax.Statement, outer *scope) {
		inner := outer
		if outer == nil || st.Sub("typedef") != nil {
			inner = &scope{unit: u, parent: outer, typedefs: map[string]*typedef{}}
			u.scopes[st] = inner
		}
		for _, sub := range st.Subs {
			switch {
			case sub.IsExtension():
			case sub.Keyword == "typedef":
				td := &typedef{statement: sub, scope: inner}
				found = append(found, td)
				if inner.typedefs[sub.Arg] == nil {
					inner.typedefs[sub.Arg] = td
				}
				if outer == nil && u.draft.typedefs[sub.Arg] == nil {
					u.draft.typedefs[sub.Arg] = td
				}
			case len(sub.Subs) > 0:
				visit(sub, inner)
			}
		}
	}
	visit(u.file.root, nil)
	return found
}

// checkTypedefName reports a name that a builtin type or another typedef of the
// same or a higher scope has. All files of a module share one top level.
func (c *compiler) checkTypedefName(td *typedef) {
	name := td.statement.Arg
	if _, builtin := builtinTypes[name]; builtin {
		c.rejectArgument(td.statement, fmt.Sprintf("%q is the name of a built-in type", name))
		return
	}
	other := td.scope.typedefs[name]
	for s := td.scope.parent; s != nil && other == td; s = s.parent {
		if higher := s.typedefs[name]; higher != nil {
			other = higher
		}
	}
	if top := td.scope.unit.draft.typedefs[name]; other == td && top != nil {
		other = top
	}
	if other == td {
		return
	}
	c.rejectLink(CodeSyntaxError, td.statement, fmt.Sprintf("typedef %q is already defined", name), other.statement)
	if other.scope == td.scope || other.scope.parent == nil && td.scope.parent == nil {
		td.ambiguous, other.ambiguous = true, true
	}
}

// compileTypedef returns nil if td has errors or is part of a circle, after
// reporting that once. reference is the type statement that names td, or nil.
func (c *compiler) compileTypedef(td *typedef, reference *syntax.Statement) *Typedef {
	switch td.state {
	case typedefDone:
		return td.compiled
	case typedefInProgress:
		c.rejectTypedefCycle(td, reference)
		return nil
	}
	td.state = typedefInProgress
	c.derivation = append(c.derivation, typedefStep{td, reference})
	st := td.statement
	if typ := c.buildType(st.Sub("type"), td.scope); typ != nil {
		td.compiled = newTypedef(st, typ, td.scope.unit.draft.Module)
	}
	c.derivation = c.derivation[:len(c.derivation)-1]
	td.state = typedefDone
	return td.compiled
}

// newTypedef returns the typedef that st defines. It has the units and default of
// the typedef that typ names, unless st gives its own.
func newTypedef(st *syntax.Statement, typ *Type, module *Module) *Typedef {
	td := &Typedef{
		name:        st.Arg,
		module:      module,
		typ:         typ,
		status:      statuses[argument(st, "status")],
		description: argument(st, "description"),
		reference:   argument(st, "reference"),
		location:    Location(st.Pos),
	}
	if base := typ.typedef; base != nil {
		td.units, td.defaultValue, td.hasDefault = base.units, base.defaultValue, base.hasDefault
	}
	if units := st.Sub("units"); units != nil {
		td.units = units.Arg
	}
	if value := st.Sub("default"); value != nil {
		td.defaultValue, td.hasDefault = value.Arg, true
	}
	return td
}

func (c *compiler) rejectTypedefCycle(td *typedef, closing *syntax.Statement) {
	var others []*syntax.Statement
	for i := len(c.derivation) - 1; c.derivation[i].typedef != td; i-- {
		others = append(others, c.derivation[i].reference)
	}
	slices.Reverse(others)
	c.rejectLink(CodeSyntaxError, closing,
		fmt.Sprintf("typedef %q is derived from itself, directly or through others", td.statement.Arg), others...)
}

// findTypedef returns the typedef that the type statement typ in s names. It
// returns nil if there is none or its meaning is not clear, which is reported
// here or was when the cause was found.
func (c *compiler) findTypedef(typ *syntax.Statement, s *scope) *typedef {
	d, name, ok := c.resolve(s.unit, typ, typ.Arg)
	if !ok {
		return nil
	}
	td := d.typedefs[name]
	if d == s.unit.draft {
		if local := s.find(name); local != nil {
			td = local
		} else if td != nil && !c.checkVisible(typ, td, s.unit) {
			return nil
		}
	}
	switch {
	case td == nil:
		if !d.lacksUnit {
			c.rejectLink(CodeUnknownType, typ, fmt.Sprintf("type %q is not defined", typ.Arg))
		}
		return nil
	case td.ambiguous:
		return nil
	}
	return td
}

// find returns the typedef with the given name in the nearest scope of the
// file, or nil.
func (s *scope) find(name string) *typedef {
	for ; s != nil; s = s.parent {
		if td := s.typedefs[name]; td != nil {
			return td
		}
	}
	return nil
}

// checkVisible reports whether u can use td, which stands at the top level of
// another file of its module. In YANG 1.1 all files of a module see each other.
// In YANG 1.0 a file sees the submodules that it includes itself, and never the
// module that it belongs to.
func (c *compiler) checkVisible(typ *syntax.Statement, td *typedef, u *unit) bool {
	owner := td.scope.unit.file
	switch {
	case u.file.version != syntax.Version1 || includes(u.file.root, owner.name):
		return true
	case !owner.isSubmodule():
		c.rejectLink(CodeUnknownType, typ, fmt.Sprintf(
			"type %q is defined in module %q, whose definitions a YANG 1 submodule cannot use", typ.Arg, owner.name), td.statement)
		return false
	}
	c.rejectLink(CodeTypedefInUnincludedSubmodule, typ, fmt.Sprintf(
		"type %q is defined in submodule %q, which %s %q does not include", typ.Arg, owner.name, u.file.root.Keyword, u.file.name), td.statement)
	return true
}
