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

package yang_test

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// number writes n as a digit string without rounding, such as -12e-1 for -1.2.
func number(n yang.Number) string {
	text := fmt.Sprint(n.Value)
	if n.Negative {
		text = "-" + text
	}
	if n.FractionDigits > 0 {
		text += fmt.Sprintf("e-%d", n.FractionDigits)
	}
	return text
}

func intervals(ranges iter.Seq[yang.Range]) string {
	var all []string
	for r := range ranges {
		all = append(all, number(r.Min)+".."+number(r.Max))
	}
	return strings.Join(all, " ")
}

// typeOf compiles leaf a with the given type statement and optional definitions.
func typeOf(t *testing.T, version, typ, definitions string) *yang.Type {
	t.Helper()
	schema := mustCompile(t, yang.PolicyStrict, moduleText(version, definitions+"\nleaf a { type "+typ+" }"))
	return leafType(t, schema, "/m:a")
}

func TestRangeBounds(t *testing.T) {
	for _, tt := range []struct{ typ, want string }{
		{`int8 { range "min..max"; }`, "-128..127"},
		{`int16 { range "min..max"; }`, "-32768..32767"},
		{`int32 { range "min..max"; }`, "-2147483648..2147483647"},
		{`int64 { range "min..max"; }`, "-9223372036854775808..9223372036854775807"},
		{`uint8 { range "min..max"; }`, "0..255"},
		{`uint16 { range "min..max"; }`, "0..65535"},
		{`uint32 { range "min..max"; }`, "0..4294967295"},
		{`uint64 { range "min..max"; }`, "0..18446744073709551615"},
		{`uint64 { range "18446744073709551614 | 18446744073709551615"; }`, "18446744073709551614..18446744073709551614 18446744073709551615..18446744073709551615"},
		{`int64 { range "-9223372036854775808 .. -9223372036854775807 | 9223372036854775807"; }`,
			"-9223372036854775808..-9223372036854775807 9223372036854775807..9223372036854775807"},
		{`int8 { range "min | -5..-0 | 7 | max"; }`, "-128..-128 -5..0 7..7 127..127"},
		{`decimal64 { fraction-digits 1; range "min..max"; }`, "-9223372036854775808e-1..9223372036854775807e-1"},
		{`decimal64 { fraction-digits 18; range "min..max"; }`, "-9223372036854775808e-18..9223372036854775807e-18"},
		{`decimal64 { fraction-digits 18; range "-9.223372036854775808 .. 9.223372036854775806"; }`,
			"-9223372036854775808e-18..9223372036854775806e-18"},
		{`decimal64 { fraction-digits 2; range "1 .. 3.14 | 10 | 20..max"; }`, "100e-2..314e-2 1000e-2..1000e-2 2000e-2..9223372036854775807e-2"},
		{`decimal64 { fraction-digits 2; range "-0.05..0.500"; }`, "-5e-2..50e-2"},
	} {
		typ := typeOf(t, "1", tt.typ, "")
		if got := intervals(typ.Ranges()); got != tt.want {
			t.Errorf("%s: Ranges() = %q, want %q", tt.typ, got, tt.want)
		}
	}
	for _, tt := range []struct{ typ, want string }{
		{`string { length "min..max"; }`, "0..18446744073709551615"},
		{`string { length "0 | 5..10 | max"; }`, "0..0 5..10 18446744073709551615..18446744073709551615"},
		{`binary { length 4; }`, "4..4"},
	} {
		typ := typeOf(t, "1", tt.typ, "")
		if got := intervals(typ.Lengths()); got != tt.want {
			t.Errorf("%s: Lengths() = %q, want %q", tt.typ, got, tt.want)
		}
	}
}

func TestRangesPerLevel(t *testing.T) {
	const definitions = `
typedef base { type int32 { range "1..4 | 10..20"; } }
typedef same { type base; }
typedef narrow { type same { range "min..3 | 11..max"; } }
typedef name { type string { length "1..64"; } }
typedef code { type name { length "min | 8..max"; } }
typedef price { type decimal64 { fraction-digits 2; range "0..100"; } }`
	for _, tt := range []struct {
		typ       string
		read      func(*yang.Type) string
		levels    []string // from the leaf down
		effective string
	}{
		{`narrow { range "2 | 12..max"; }`, ranges, []string{"2..2 12..20", "1..3 11..20", "", "1..4 10..20"}, "2..2 12..20"},
		{`narrow;`, ranges, []string{"", "1..3 11..20", "", "1..4 10..20"}, "1..3 11..20"},
		{`same;`, ranges, []string{"", "", "1..4 10..20"}, "1..4 10..20"},
		{`int32;`, ranges, []string{""}, ""},
		{`code { length "min | 9..max"; }`, lengths, []string{"1..1 9..64", "1..1 8..64", "1..64"}, "1..1 9..64"},
		{`code { pattern "a*"; }`, lengths, []string{"", "1..1 8..64", "1..64"}, "1..1 8..64"},
		{`price { range "min..9.5"; }`, ranges, []string{"0e-2..950e-2", "0e-2..10000e-2"}, "0e-2..950e-2"},
		{`price { range "min..9.5"; }`, fractionDigits, []string{"0", "2"}, "2"},
	} {
		typ := typeOf(t, "1.1", tt.typ, definitions)
		var got []string
		for level := typ; level != nil; level = level.DerivedFrom() {
			got = append(got, tt.read(level))
		}
		if !slices.Equal(got, tt.levels) {
			t.Errorf("%s: levels = %q, want %q", tt.typ, got, tt.levels)
		}
		if got := tt.read(typ.Effective()); got != tt.effective {
			t.Errorf("%s: Effective Type has %q, want %q", tt.typ, got, tt.effective)
		}
	}
}

func ranges(typ *yang.Type) string         { return intervals(typ.Ranges()) }
func lengths(typ *yang.Type) string        { return intervals(typ.Lengths()) }
func fractionDigits(typ *yang.Type) string { return fmt.Sprint(typ.FractionDigits()) }

func TestInvalidRange(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		// Bounds that the restricted type does not have.
		{"above int8", `leaf a { type int8 { range "0..128"; } }`, []string{"syntax_error range 28"}},
		{"below uint8", `leaf a { type uint8 { range "-1..5"; } }`, []string{"syntax_error range 29"}},
		{"above uint64", `leaf a { type uint64 { range "18446744073709551616"; } }`, []string{"syntax_error range 30"}},
		{"below int64", `leaf a { type int64 { range "-9223372036854775809..0"; } }`, []string{"syntax_error range 29"}},
		{"fraction in an integer", `leaf a { type int8 { range "1.0"; } }`, []string{"syntax_error range 28"}},
		{"too many fraction digits", `leaf a { type decimal64 { fraction-digits 1; range "1.25"; } }`, []string{"syntax_error range 52"}},
		{"above decimal64", `leaf a { type decimal64 { fraction-digits 18; range "9.223372036854775808"; } }`, []string{"syntax_error range 53"}},
		{"length above uint64", `leaf a { type string { length "18446744073709551616"; } }`, []string{"syntax_error length 31"}},

		// Order of the intervals.
		{"reversed", `leaf a { type int8 { range "5..1"; } }`, []string{"syntax_error range 28"}},
		{"descending", `leaf a { type int8 { range "5..6 | 1..2"; } }`, []string{"syntax_error range 28"}},
		{"overlapping", `leaf a { type int8 { range "1..5 | 5..6"; } }`, []string{"syntax_error range 28"}},
		{"after max", `leaf a { type string { length "max | 5"; } }`, []string{"syntax_error length 31"}},
		{"adjacent", `leaf a { type int8 { range "1..5 | 6..7"; } }`, nil},

		// Restrictions that allow more than the base type.
		{"wider", `typedef t { type int32 { range "1..4 | 10..20"; } } leaf a { type t { range "11..100"; } }`, []string{"syntax_error range 77"}},
		{"across a gap", `typedef t { type int32 { range "1..4 | 10..20"; } } leaf a { type t { range "4..10"; } }`, []string{"syntax_error range 77"}},
		{"inside a gap", `typedef t { type int32 { range "1..4 | 10..20"; } } leaf a { type t { range "1 | 6"; } }`, []string{"syntax_error range 77"}},
		{"across adjacent intervals", `typedef t { type int32 { range "1..4 | 5..20"; } } leaf a { type t { range "3..6 | 8"; } }`, nil},
		{"several in one interval", `typedef t { type int32 { range "1..4 | 10..20"; } } leaf a { type t { range "1 | 3 | 10 | 12..20"; } }`, nil},
		{"wider than a level further down", `typedef t { type int8 { range "1..4"; } } typedef u { type t; } leaf a { type u { range "0..4"; } }`,
			[]string{"syntax_error range 89"}},
		{"wider length", `typedef t { type string { length "1..10"; } } typedef u { type t { length "0..5"; } }`, []string{"syntax_error length 75"}},
		{"wider decimal64", `typedef t { type decimal64 { fraction-digits 2; range "0..1.5"; } } leaf a { type t { range "0..1.51"; } }`, []string{"syntax_error range 93"}},
		{"wider in a union member", `typedef t { type int8 { range "1..4"; } } leaf a { type union { type t { range 5; } type string; } }`, []string{"syntax_error range 80"}},

		{"types derived from a broken one", `typedef t { type int8 { range "1..500"; } } typedef u { type t { range "200..300"; } } leaf a { type u { range 400; } }`,
			[]string{"syntax_error range 31"}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

// assigned lists names with their numbers.
func assigned[N interface{ Name() string }, I int32 | uint32](values iter.Seq[N], number func(N) I) string {
	var all []string
	for v := range values {
		all = append(all, fmt.Sprintf("%s=%d", v.Name(), number(v)))
	}
	return strings.Join(all, " ")
}

func enums(typ *yang.Type) string { return assigned(typ.Enums(), (*yang.EnumValue).Value) }
func bits(typ *yang.Type) string  { return assigned(typ.Bits(), (*yang.BitValue).Position) }

func TestAssignedValues(t *testing.T) {
	for _, tt := range []struct{ typ, want string }{
		{`enumeration { enum a; enum b; enum "c d"; }`, "a=0 b=1 c d=2"},
		{`enumeration { enum zero; enum one; enum seven { value 7; } enum eight; }`, "zero=0 one=1 seven=7 eight=8"},
		{`enumeration { enum a { value 5; } enum b { value 2; } enum c; }`, "a=5 b=2 c=6"},
		{`enumeration { enum a { value -5; } enum b; enum c { value -10; } enum d; }`, "a=-5 b=-4 c=-10 d=-3"},
		{`enumeration { enum a { value -2147483648; } enum b { value 2147483647; } enum c { value 0; } }`, "a=-2147483648 b=2147483647 c=0"},
	} {
		for _, version := range bothVersions {
			typ := typeOf(t, version, tt.typ, "")
			if got := enums(typ); got != tt.want || enums(typ.Effective()) != tt.want {
				t.Errorf("%s: Enums() = %q and %q, want %q", tt.typ, got, enums(typ.Effective()), tt.want)
			}
		}
	}
	for _, tt := range []struct{ typ, want string }{
		{`bits { bit a; bit b; }`, "a=0 b=1"},
		{`bits { bit a { position 8; } bit b; bit c { position 0; } bit d; }`, "a=8 b=9 c=0 d=10"},
		{`bits { bit a { position 4294967294; } bit b; }`, "a=4294967294 b=4294967295"},
	} {
		for _, version := range bothVersions {
			typ := typeOf(t, version, tt.typ, "")
			if got := bits(typ); got != tt.want || bits(typ.Effective()) != tt.want {
				t.Errorf("%s: Bits() = %q and %q, want %q", tt.typ, got, bits(typ.Effective()), tt.want)
			}
		}
	}
	// A condition has no influence on the numbers.
	if got := enums(typeOf(t, "1.1", `enumeration { enum a; enum b { if-feature f; } enum c; }`, "feature f;")); got != "a=0 b=1 c=2" {
		t.Errorf("Enums() with if-feature = %q", got)
	}
}

func TestEnumAndBitProperties(t *testing.T) {
	typ := typeOf(t, "1", `enumeration { enum a { status deprecated; description "about a"; reference "RFC 1"; } enum b; }`, "")
	all := slices.Collect(typ.Enums())
	if a := all[0]; a.Status() != yang.StatusDeprecated || a.Description() != "about a" || a.Reference() != "RFC 1" {
		t.Errorf("a = %v, %q, %q", a.Status(), a.Description(), a.Reference())
	}
	if b := all[1]; b.Status() != yang.StatusCurrent || b.Description() != "" || b.Reference() != "" {
		t.Errorf("b = %v, %q, %q", b.Status(), b.Description(), b.Reference())
	}
	typ = typeOf(t, "1", `bits { bit a { status obsolete; description "about a"; reference "RFC 1"; } }`, "")
	if a := slices.Collect(typ.Bits())[0]; a.Status() != yang.StatusObsolete || a.Description() != "about a" || a.Reference() != "RFC 1" {
		t.Errorf("a = %v, %q, %q", a.Status(), a.Description(), a.Reference())
	}
}

func TestRestrictedEnumAndBits(t *testing.T) {
	const definitions = `
typedef color { type enumeration { enum white { value 1; } enum yellow { value 2; } enum red { value 3; } } }
typedef warm { type color { enum red; enum yellow { value 2; } } }
typedef flags { type bits { bit a; bit b { position 5; } bit c; } }`
	for _, tt := range []struct {
		typ       string
		read      func(*yang.Type) string
		levels    []string
		effective string
	}{
		{`warm { enum red { value 3; } }`, enums, []string{"red=3", "red=3 yellow=2", "white=1 yellow=2 red=3"}, "red=3"},
		{`warm;`, enums, []string{"", "red=3 yellow=2", "white=1 yellow=2 red=3"}, "red=3 yellow=2"},
		{`flags { bit c; bit a { position 0; } }`, bits, []string{"c=6 a=0", "a=0 b=5 c=6"}, "c=6 a=0"},
	} {
		typ := typeOf(t, "1.1", tt.typ, definitions)
		var got []string
		for level := typ; level != nil; level = level.DerivedFrom() {
			got = append(got, tt.read(level))
		}
		if !slices.Equal(got, tt.levels) {
			t.Errorf("%s: levels = %q, want %q", tt.typ, got, tt.levels)
		}
		if got := tt.read(typ.Effective()); got != tt.effective {
			t.Errorf("%s: Effective Type has %q, want %q", tt.typ, got, tt.effective)
		}
	}
}

func TestInvalidEnumAndBits(t *testing.T) {
	const (
		color = `typedef color { type enumeration { enum white { value 1; } enum red; } } `
		flags = `typedef flags { type bits { bit a; bit b; } } `
	)
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"repeated name", `leaf a { type enumeration { enum x; enum y; enum x; } }`, []string{"syntax_error enum 50 -> 29"}},
		{"repeated value", `leaf a { type enumeration { enum x; enum y { value 0; } } }`, []string{"syntax_error value 52 -> 29"}},
		{"value above int32", `leaf a { type enumeration { enum x { value 2147483648; } } }`, []string{"syntax_error value 44"}},
		{"value below int32", `leaf a { type enumeration { enum x { value -2147483649; } } }`, []string{"syntax_error value 44"}},
		{"no value left", `leaf a { type enumeration { enum x { value 2147483647; } enum y; enum z; } }`, []string{"syntax_error enum 63"}},
		{"names after an unknown value", `leaf a { type enumeration { enum x { value 99999999999999999999; } enum y; enum z { value 0; } enum z { value 1; } } }`,
			[]string{"syntax_error value 44", "syntax_error enum 101 -> 76"}},
		{"repeated bit", `leaf a { type bits { bit x; bit x; } }`, []string{"syntax_error bit 33 -> 22"}},
		{"repeated position", `leaf a { type bits { bit x { position 1; } bit y { position 1; } } }`, []string{"syntax_error position 61 -> 22"}},
		{"position above uint32", `leaf a { type bits { bit x { position 4294967296; } } }`, []string{"syntax_error position 39"}},
		{"no position left", `leaf a { type bits { bit x { position 4294967295; } bit y; } }`, []string{"syntax_error bit 57"}},

		{"added enum", color + `leaf a { type color { enum red; enum black; } }`, []string{"syntax_error enum 111"}},
		{"changed value", color + `leaf a { type color { enum white; enum red { value 4; } } }`, []string{"syntax_error value 125"}},
		{"repeated restriction", color + `leaf a { type color { enum red; enum red; } }`, []string{"syntax_error enum 111 -> 96"}},
		{"added bit", flags + `leaf a { type flags { bit c; } }`, []string{"syntax_error bit 73"}},
		{"changed position", flags + `leaf a { type flags { bit b { position 0; } } }`, []string{"syntax_error position 86"}},
		{"users of a broken enumeration", `typedef t { type enumeration { enum x; enum x; } } leaf a { type t { enum y; } } leaf b { type t { length 1; } }`,
			[]string{"syntax_error enum 45 -> 32"}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}

	// RFC 6020 does not let enumeration and bits be restricted.
	newSet().
		implement("m.yang", module("m", "1", color+"\n"+flags+"\nleaf a { type color { enum red; } }\nleaf b { type flags { bit a; } }")).
		checkErrors(t, "m.yang syntax_error enum 4:23", "m.yang syntax_error bit 5:23")
}

func TestUnionMembers(t *testing.T) {
	const definitions = `
typedef percent { type uint8 { range "0..100"; } units "%"; default 5; }
typedef limit { type union { type percent { range "1..max"; } type enumeration { enum none; } } }`
	typ := typeOf(t, "1", `union { type limit; type percent; type string { length 1; } }`, definitions)
	var got []string
	for member := range typ.UnionMembers() {
		got = append(got, levels(member))
	}
	if want := []string{"m:limit -", "m:percent -", "-"}; !slices.Equal(got, want) {
		t.Errorf("members = %q, want %q", got, want)
	}

	limit := slices.Collect(typ.UnionMembers())[0]
	if len(slices.Collect(limit.UnionMembers())) != 0 {
		t.Error("a level without type statements has members")
	}
	for _, union := range []*yang.Type{limit.Effective(), limit.DerivedFrom()} {
		members := slices.Collect(union.UnionMembers())
		if len(members) != 2 || ranges(members[0]) != "1..100" || ranges(members[0].DerivedFrom()) != "0..100" || enums(members[1]) != "none=0" {
			t.Errorf("limit has members %v", members)
		}
	}
}

// YANG 1.0 forbids empty and leafref as union members, directly or through a
// typedef.
func TestUnionMembersOfYang10(t *testing.T) {
	const body = `typedef e { type empty; }
typedef r { type leafref { path "/m:b"; } }
leaf a { type union { type string; type empty; type leafref { path "/m:b"; } type e; type r; } }
leaf b { type string; }`
	mustCompile(t, yang.PolicyStrict, moduleText("1.1", body))
	newSet().implement("m.yang", module("m", "1", body)).
		checkErrors(t,
			"m.yang syntax_error type 4:41",
			"m.yang syntax_error type 4:53",
			"m.yang syntax_error type 4:83",
			"m.yang syntax_error type 4:91",
		)
}

func TestSubstatementsOfTypes(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		// A substatement for another builtin type.
		{"range on string", `leaf a { type string { range 1; } }`, []string{"syntax_error range 24"}},
		{"length on integer", `leaf a { type int8 { length 1; } }`, []string{"syntax_error length 22"}},
		{"length on integer typedef", `typedef t { type int8; } leaf a { type t { length 1; pattern x; } }`, []string{"syntax_error length 44"}},
		{"pattern on binary", `leaf a { type binary { pattern x; } }`, []string{"syntax_error pattern 24"}},
		{"enum on string", `leaf a { type string { enum x; } }`, []string{"syntax_error enum 24"}},
		{"bit on enumeration", `leaf a { type enumeration { bit x; } }`, []string{"syntax_error bit 29"}},
		{"fraction-digits on integer", `leaf a { type int8 { fraction-digits 1; } }`, []string{"syntax_error fraction-digits 22"}},
		{"path on string", `leaf a { type string { path "../b"; } }`, []string{"syntax_error path 24"}},
		{"base on string", `leaf a { type string { base x; } }`, []string{"syntax_error base 24"}},
		{"type on string", `leaf a { type string { type string; } }`, []string{"syntax_error type 24"}},
		{"range on boolean", `leaf a { type boolean { range 1; } }`, []string{"syntax_error range 25"}},
		{"length on empty", `leaf a { type empty { length 1; } }`, []string{"syntax_error length 23"}},
		{"range on instance-identifier", `leaf a { type instance-identifier { range 1; } }`, []string{"syntax_error range 37"}},

		// Missing parts of a builtin type.
		{"decimal64", `leaf a { type decimal64; }`, []string{"syntax_error type 10"}},
		{"decimal64 with a range", `leaf a { type decimal64 { range 1; } }`, []string{"syntax_error type 10"}},
		{"enumeration", `leaf a { type enumeration; }`, []string{"syntax_error type 10"}},
		{"bits", `leaf a { type bits { } }`, []string{"syntax_error type 10"}},
		{"leafref", `leaf a { type leafref; }`, []string{"syntax_error type 10"}},
		{"identityref", `leaf a { type identityref; }`, []string{"syntax_error type 10"}},
		{"union", `leaf a { type union; }`, []string{"syntax_error type 10"}},
		{"member of a union", `leaf a { type union { type union; type bits; } }`, []string{"syntax_error type 23", "syntax_error type 35"}},

		// Parts that a derived type cannot change.
		{"fraction-digits", `typedef t { type decimal64 { fraction-digits 2; } } leaf a { type t { fraction-digits 2; } }`, []string{"syntax_error fraction-digits 71"}},
		{"path", `typedef t { type leafref { path "../b"; } } leaf a { type t { path "../b"; } }`, []string{"syntax_error path 63"}},
		{"base", `identity i; typedef t { type identityref { base i; } } leaf a { type t { base i; } }`, []string{"syntax_error base 74"}},
		{"union members", `typedef t { type union { type int8; } } leaf a { type t { type int8; } }`, []string{"syntax_error type 59"}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

// Every builtin type can be used directly and through a typedef. The Effective
// Type of a leafref is that of its target.
func TestBuiltinTypes(t *testing.T) {
	for typ, want := range map[string]yang.BuiltinKind{
		`binary;`:                          yang.BuiltinBinary,
		`bits { bit x; }`:                  yang.BuiltinBits,
		`boolean;`:                         yang.BuiltinBoolean,
		`decimal64 { fraction-digits 3; }`: yang.BuiltinDecimal64,
		`empty;`:                           yang.BuiltinEmpty,
		`enumeration { enum x; }`:          yang.BuiltinEnumeration,
		`identityref { base i; }`:          yang.BuiltinIdentityRef,
		`instance-identifier;`:             yang.BuiltinInstanceIdentifier,
		`int8;`:                            yang.BuiltinInt8,
		`int16;`:                           yang.BuiltinInt16,
		`int32;`:                           yang.BuiltinInt32,
		`int64;`:                           yang.BuiltinInt64,
		`leafref { path "../b"; }`:         yang.BuiltinLeafRef,
		`string;`:                          yang.BuiltinString,
		`uint8;`:                           yang.BuiltinUint8,
		`uint16;`:                          yang.BuiltinUint16,
		`uint32;`:                          yang.BuiltinUint32,
		`uint64;`:                          yang.BuiltinUint64,
		`union { type int8; }`:             yang.BuiltinUnion,
	} {
		for _, version := range bothVersions {
			definitions := "identity i; leaf b { type string; } typedef t { type " + typ + " }"
			for _, a := range []*yang.Type{typeOf(t, version, typ, definitions), typeOf(t, version, "t;", definitions)} {
				effective := want
				if want == yang.BuiltinLeafRef {
					effective = yang.BuiltinString
				}
				if a.BuiltinKind() != want || a.Effective().BuiltinKind() != effective {
					t.Errorf("%s: BuiltinKind() = %v and %v, want %v", typ, a.BuiltinKind(), a.Effective().BuiltinKind(), want)
				}
			}
		}
	}
}

func TestRequireInstance(t *testing.T) {
	const definitions = `
leaf b { type string; }
typedef on { type leafref { path "/m:b"; } }
typedef off { type leafref { path "/m:b"; require-instance false; } }
typedef id { type instance-identifier { require-instance false; } }`
	for typ, want := range map[string]bool{
		`on;`:                            true,
		`on { require-instance false; }`: false,
		`off;`:                           false,
		`off { require-instance true; }`: true,
		`id;`:                            false,
		`instance-identifier;`:           true,
		`instance-identifier { require-instance true; }`: true,
		`string;`: false,
	} {
		schema, diags := compileText(t, yang.PolicyTolerant, moduleText("1.1", definitions+"\nleaf a { type "+typ+" }"))
		if derived := strings.HasPrefix(typ, "o") && strings.Contains(typ, "{"); schema == nil || (len(diags) != 0) != derived {
			t.Fatalf("%s: diagnostics = %+v", typ, diags)
		}
		a := leafType(t, schema, "/m:a")
		effective := want && a.BuiltinKind() == yang.BuiltinInstanceIdentifier
		if a.RequireInstance() != want || a.Effective().RequireInstance() != effective {
			t.Errorf("%s: RequireInstance() = %v and %v, want %v", typ, a.RequireInstance(), a.Effective().RequireInstance(), want)
		}
	}
}
