package yang

import (
	"fmt"
	"slices"

	"github.com/sdcio/yang-go/internal/syntax"
)

// scope holds the typedefs and groupings that stand directly below one
// statement. Their names are valid everywhere below that statement.
type scope struct {
	unit      *unit
	parent    *scope // nil at the top level of the file
	typedefs  map[string]*typedef
	groupings map[string]*grouping
}

// definition is what typedef and grouping statements have in common.
type definition struct {
	statement *syntax.Statement
	scope     *scope // where it stands
	ambiguous bool   // its name is defined twice in one scope
}

// typedef is a typedef statement under compilation.
type typedef struct {
	definition
	state    typedefState
	compiled *Typedef // nil if the definition has errors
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
			u.collectDefinitions()
			all[i] = append(all[i], u.typedefs...)
		}
	}
	for _, defs := range all {
		for _, td := range defs {
			c.checkTypedefName(td)
		}
	}
	for i, d := range c.drafts {
		for _, td := range all[i] {
			compiled := c.compileTypedef(td)
			if td.scope.parent == nil && compiled != nil {
				d.Module.typedefs = append(d.Module.typedefs, compiled)
			}
		}
	}
}

// collectDefinitions records the scopes of u, and its typedefs and groupings in
// the order of the file. Extension statements are not searched.
func (u *unit) collectDefinitions() {
	u.scopes = map[*syntax.Statement]*scope{}
	var visit func(st *syntax.Statement, outer *scope, within *grouping)
	visit = func(st *syntax.Statement, outer *scope, within *grouping) {
		inner := outer
		if outer == nil || st.Sub("typedef") != nil || st.Sub("grouping") != nil {
			inner = &scope{unit: u, parent: outer, typedefs: map[string]*typedef{}, groupings: map[string]*grouping{}}
			u.scopes[st] = inner
		}
		for _, sub := range st.Subs {
			switch {
			case sub.IsExtension():
			case sub.Keyword == "typedef":
				td := &typedef{definition: definition{statement: sub, scope: inner}}
				u.typedefs = append(u.typedefs, td)
				if inner.typedefs[sub.Arg] == nil {
					inner.typedefs[sub.Arg] = td
				}
				if outer == nil && u.draft.typedefs[sub.Arg] == nil {
					u.draft.typedefs[sub.Arg] = td
				}
			case sub.Keyword == "grouping":
				visit(sub, inner, u.addGrouping(sub, inner, within))
			default:
				if sub.Keyword == "uses" {
					within.addUses(sub, inner)
				}
				if len(sub.Subs) > 0 {
					visit(sub, inner, within)
				}
			}
		}
	}
	visit(u.file.root, nil, nil)
}

// checkTypedefName reports a name that a builtin type or another typedef of the
// same or a higher scope has. All files of a module share one top level.
func (c *compiler) checkTypedefName(td *typedef) {
	name := td.statement.Arg
	if _, builtin := builtinTypes[name]; builtin {
		c.rejectArgument(td.statement, fmt.Sprintf("%q is the name of a built-in type", name))
		return
	}
	var top *definition
	if first := td.scope.unit.draft.typedefs[name]; first != nil {
		top = &first.definition
	}
	c.checkDefinitionName(&td.definition, top, func(s *scope) *definition {
		if found := s.typedefs[name]; found != nil {
			return &found.definition
		}
		return nil
	})
}

// checkDefinitionName reports def if another definition of the same kind and
// name stands in the same or a higher scope. in finds the one in a scope, and
// top is the first at the top level of the module, or nil.
func (c *compiler) checkDefinitionName(def, top *definition, in func(*scope) *definition) {
	other := in(def.scope)
	for s := def.scope.parent; s != nil && other == def; s = s.parent {
		if higher := in(s); higher != nil {
			other = higher
		}
	}
	if other == def && top != nil {
		other = top
	}
	if other == def {
		return
	}
	c.rejectLink(CodeSyntaxError, def.statement,
		fmt.Sprintf("%s %q is already defined", def.statement.Keyword, def.statement.Arg), other.statement)
	if other.scope == def.scope || other.scope.parent == nil && def.scope.parent == nil {
		def.ambiguous, other.ambiguous = true, true
	}
}

// compileTypedef returns nil if td has errors or is part of a circle, after
// reporting that once.
func (c *compiler) compileTypedef(td *typedef) *Typedef {
	if td.state == typedefDone {
		return td.compiled
	}
	c.resolveType(td, td.statement.Sub("type"), td.scope)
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
		if !d.lacksUnit && !d.mayDefine("typedef", name) {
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
