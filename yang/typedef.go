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
	broken    bool   // its statement was left out because of an error; only its name is known
	ambiguous bool   // its name is defined twice in one scope
}

// typedef is a typedef statement under compilation.
type typedef struct {
	definition
	state    typedefState
	compiled *Typedef // nil if the definition has errors
	step     int      // index in compiler.derivation while in progress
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
// the order of the file. Extension statements are not searched. Broken
// definitions are part of their scope, so that statements that name them are not
// blamed, but not recorded in u.
func (u *unit) collectDefinitions() {
	u.scopes = map[*syntax.Statement]*scope{}
	enter := func(td *typedef, defs map[string]*typedef) {
		first := defs[td.statement.Arg]
		if first == nil {
			defs[td.statement.Arg] = td
		} else if td.broken {
			first.ambiguous = true
		}
	}
	var visit func(st *syntax.Statement, outer *scope, within *grouping)
	visit = func(st *syntax.Statement, outer *scope, within *grouping) {
		inner := outer
		broken, brokenGroupings := st.Dropped("typedef"), st.Dropped("grouping")
		if outer == nil || st.Sub("typedef") != nil || st.Sub("grouping") != nil || len(broken)+len(brokenGroupings) > 0 {
			inner = &scope{unit: u, parent: outer, typedefs: map[string]*typedef{}, groupings: map[string]*grouping{}}
			u.scopes[st] = inner
		}
		for _, sub := range st.Subs {
			switch {
			case sub.IsExtension():
			case sub.Keyword == "typedef":
				td := &typedef{definition: definition{statement: sub, scope: inner}}
				u.typedefs = append(u.typedefs, td)
				enter(td, inner.typedefs)
				if outer == nil {
					enter(td, u.draft.typedefs)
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
		for _, sub := range broken {
			if sub.BadArg {
				continue
			}
			td := &typedef{definition: definition{statement: sub, scope: inner, broken: true}, state: typedefDone}
			enter(td, inner.typedefs)
			if outer == nil {
				enter(td, u.draft.typedefs)
			}
		}
		for _, sub := range brokenGroupings {
			if !sub.BadArg {
				u.enterGrouping(&grouping{definition: definition{statement: sub, scope: inner, broken: true}})
			}
		}
	}
	visit(u.file.root, nil, nil)
}

// checkTypedefName reports a name that a builtin type or another typedef of the
// same or a higher scope has. All files of a module share one top level. A
// broken typedef is no reason to report another one with its name.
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
	if !other.broken {
		c.rejectLink(CodeSyntaxError, def.statement,
			fmt.Sprintf("%s %q is already defined", def.statement.Keyword, def.statement.Arg), other.statement)
	}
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

// startTypedef makes td the innermost typedef in progress. reference is the type
// statement that needs it, or nil.
func (c *compiler) startTypedef(td *typedef, reference *syntax.Statement) {
	td.state, td.step = typedefInProgress, len(c.derivation)
	c.derivation = append(c.derivation, typedefStep{td, reference})
}

// maxCycleSteps limits how many statements of a circle a diagnostic refers to.
// Many circles can share a long derivation.
const maxCycleSteps = 100

func (c *compiler) rejectTypedefCycle(td *typedef, closing *syntax.Statement) {
	steps := c.derivation[td.step+1:]
	var others []*syntax.Statement
	for _, step := range steps[:min(len(steps), maxCycleSteps)] {
		others = append(others, step.reference)
	}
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
	td := s.typedef(typ.Arg)
	if td != nil && d == s.unit.draft && s.find(name) == nil && !c.checkVisible(typ, td, s.unit) {
		return nil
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

// typedef returns the typedef that a type in s names, even if s must not use it,
// or nil.
func (s *scope) typedef(name string) *typedef {
	d, local, _ := s.unit.resolve(name)
	if d == nil {
		return nil
	}
	if d == s.unit.draft {
		if td := s.find(local); td != nil {
			return td
		}
	}
	return d.typedefs[local]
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

// included returns the names of the submodules that u itself includes.
func (u *unit) included() map[string]bool {
	if u.includedNames == nil {
		u.includedNames = map[string]bool{}
		for _, st := range u.file.root.Subs {
			if st.Keyword == "include" {
				u.includedNames[st.Arg] = true
			}
		}
	}
	return u.includedNames
}

// mayLackView reports whether an error in u can be the reason why it does not see
// a definition with the given keyword and name in owner, another file of its
// module.
func (u *unit) mayLackView(owner *sourceFile, keyword, name string) bool {
	return u.file.gaps.MayDefine("include", owner.name) || u.file.gaps.MayDefine(keyword, name)
}

// checkVisible reports whether u can use td, which stands at the top level of
// another file of its module. In YANG 1.1 all files of a module see each other.
// In YANG 1.0 a file sees the submodules that it includes itself, and never the
// module that it belongs to. There is no diagnostic if an error in u can be the
// reason.
func (c *compiler) checkVisible(typ *syntax.Statement, td *typedef, u *unit) bool {
	owner := td.scope.unit.file
	switch {
	case u.sees(td.scope.unit):
		return true
	case u.mayLackView(owner, "typedef", td.statement.Arg):
		return false
	case !owner.isSubmodule():
		c.rejectLink(CodeUnknownType, typ, fmt.Sprintf(
			"type %q is defined in module %.100q, whose definitions a YANG 1 submodule cannot use", typ.Arg, owner.name), td.statement)
		return false
	}
	c.rejectLink(CodeTypedefInUnincludedSubmodule, typ, fmt.Sprintf(
		"type %q is defined in submodule %.100q, which %s %.100q does not include", typ.Arg, owner.name, u.file.root.Keyword, u.file.name), td.statement)
	return true
}
