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
	"iter"
	"slices"
)

// BuiltinKind identifies a YANG builtin type.
type BuiltinKind uint8

const (
	BuiltinBinary BuiltinKind = iota + 1
	BuiltinBits
	BuiltinBoolean
	BuiltinDecimal64
	BuiltinEmpty
	BuiltinEnumeration
	BuiltinIdentityRef
	BuiltinInstanceIdentifier
	BuiltinInt8
	BuiltinInt16
	BuiltinInt32
	BuiltinInt64
	BuiltinLeafRef
	BuiltinString
	BuiltinUint8
	BuiltinUint16
	BuiltinUint32
	BuiltinUint64
	BuiltinUnion
)

var builtinTypes = map[string]BuiltinKind{
	"binary":              BuiltinBinary,
	"bits":                BuiltinBits,
	"boolean":             BuiltinBoolean,
	"decimal64":           BuiltinDecimal64,
	"empty":               BuiltinEmpty,
	"enumeration":         BuiltinEnumeration,
	"identityref":         BuiltinIdentityRef,
	"instance-identifier": BuiltinInstanceIdentifier,
	"int8":                BuiltinInt8,
	"int16":               BuiltinInt16,
	"int32":               BuiltinInt32,
	"int64":               BuiltinInt64,
	"leafref":             BuiltinLeafRef,
	"string":              BuiltinString,
	"uint8":               BuiltinUint8,
	"uint16":              BuiltinUint16,
	"uint32":              BuiltinUint32,
	"uint64":              BuiltinUint64,
	"union":               BuiltinUnion,
}

// Type is one level of a type: a type statement with the restrictions written in
// it. DerivedFrom leads to the level below, and Effective sums up all levels.
// Types are immutable, and nodes with the same type may share one.
type Type struct {
	kind        BuiltinKind
	typedef     *Typedef
	derivedFrom *Type
	effective   *Type

	ranges          []Range
	lengths         []Range
	patterns        []*Pattern
	names           []*assignedName // of an enumeration or bits type
	members         []*Type
	bases           []*Identity
	fractionDigits  uint8
	requireInstance bool
	path            *LeafrefPath
	placement       placement
	extensions      []*ExtensionInstance
}

// BuiltinKind returns the builtin type at the end of the derivation, whatever
// the level.
func (t *Type) BuiltinKind() BuiltinKind { return t.kind }

// Typedef returns the typedef that the type statement names, or nil if it names
// a builtin type.
func (t *Type) Typedef() *Typedef { return t.typedef }

// DerivedFrom returns the type of that typedef, or nil for a builtin type.
func (t *Type) DerivedFrom() *Type { return t.derivedFrom }

// Effective returns the builtin type with the restrictions of all levels merged.
// The result has no typedef and is its own Effective Type.
//
// For a leafref it is the Effective Type of the target, so that it is never a
// leafref unless the target is not known. A union keeps its members, each of which
// has an Effective Type of its own. The type of a Typedef has no targets yet.
func (t *Type) Effective() *Type { return t.effective }

// Ranges returns the intervals that a number must be in, in ascending order. It
// is empty at a level without a range statement, and in an Effective Type if no
// level has one: all values of the builtin type are then valid.
func (t *Type) Ranges() iter.Seq[Range] { return slices.Values(t.ranges) }

// Lengths is Ranges for the length of a string or binary value.
func (t *Type) Lengths() iter.Seq[Range] { return slices.Values(t.lengths) }

// Patterns returns the patterns written at this level, in that order. In an
// Effective Type they are those of all levels, from the builtin type up. A valid
// string has to match every one of them.
func (t *Type) Patterns() iter.Seq[*Pattern] { return slices.Values(t.patterns) }

// FractionDigits returns zero except for a decimal64 type, at the level that
// names the builtin type and in the Effective Type.
func (t *Type) FractionDigits() uint8 { return t.fractionDigits }

// Enums returns the enums written at this level, in that order. In an Effective
// Type they are the valid ones.
func (t *Type) Enums() iter.Seq[*EnumValue] {
	return func(yield func(*EnumValue) bool) {
		for _, name := range t.names {
			if t.kind != BuiltinEnumeration || !yield((*EnumValue)(name)) {
				return
			}
		}
	}
}

// Bits is Enums for a bits type.
func (t *Type) Bits() iter.Seq[*BitValue] {
	return func(yield func(*BitValue) bool) {
		for _, name := range t.names {
			if t.kind != BuiltinBits || !yield((*BitValue)(name)) {
				return
			}
		}
	}
}

// RequireInstance reports whether the instance that a leafref or
// instance-identifier value refers to must exist. It is false for other types.
func (t *Type) RequireInstance() bool { return t.requireInstance }

// LeafrefPath returns the path of a leafref type, at every level, or nil for other
// types. In the type of a node, it has the target.
func (t *Type) LeafrefPath() *LeafrefPath { return t.path }

// IdentityBases returns the bases of an identityref type, in the order written, at
// the level that names the builtin type and in the Effective Type. A valid value
// is derived from all of them; a base itself is not valid.
func (t *Type) IdentityBases() iter.Seq[*Identity] { return slices.Values(t.bases) }

// Identities returns the valid values of an identityref type, at every level and in
// the Effective Type: the identities of all modules, import-only ones included, that
// are derived from every base, directly or through others (RFC 7950 §9.10.2). The
// order is by module name, revision and identity name. If a schema has several
// revisions of a module, those of each count. Conditions are not evaluated; see
// View.IsIdentityEnabled.
//
// For a leafref in the type of a node they are the values of the target. For other
// types there are none; the members of a union have their own. Each call computes
// the result.
func (t *Type) Identities() iter.Seq[*Identity] {
	return slices.Values(derivedFromAll(t.effective.bases))
}

// UnionMembers returns the member types in the order of the union, each with its
// own levels. Members that are unions themselves are not expanded.
func (t *Type) UnionMembers() iter.Seq[*Type] { return slices.Values(t.members) }

// Extensions returns the extensions written directly in the type statement. They
// are no restrictions, so an Effective Type has only those of the level that names
// the builtin type.
func (t *Type) Extensions() iter.Seq[*ExtensionInstance] { return slices.Values(t.extensions) }

// Typedef is a named type. It is immutable.
type Typedef struct {
	name         string
	module       *Module
	typ          *Type
	units        string
	defaultValue string
	hasDefault   bool
	status       Status
	description  string
	reference    string
	location     Location
	extensions   []*ExtensionInstance
}

func (td *Typedef) Name() string { return td.name }

func (td *Typedef) Module() *Module { return td.module }

// Type returns the type that the typedef is derived from. A leafref in it has no
// target, because that depends on the node; follow DerivedFrom from the type of the
// node instead.
func (td *Typedef) Type() *Type { return td.typ }

// Default returns the default of the typedef itself, or else the one of the
// typedef it is derived from.
func (td *Typedef) Default() (value string, ok bool) { return td.defaultValue, td.hasDefault }

// Units returns the units of the typedef itself, or else those of the typedef it
// is derived from.
func (td *Typedef) Units() string { return td.units }

func (td *Typedef) Description() string { return td.description }
func (td *Typedef) Reference() string   { return td.reference }
func (td *Typedef) Status() Status      { return td.status }
func (td *Typedef) Location() Location  { return td.location }

// Extensions returns the extensions written directly in the typedef, not those of
// its type.
func (td *Typedef) Extensions() iter.Seq[*ExtensionInstance] { return slices.Values(td.extensions) }
