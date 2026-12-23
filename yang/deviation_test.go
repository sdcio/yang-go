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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sdcio/yang-go/yang"
)

var builtinNames = map[yang.BuiltinKind]string{
	yang.BuiltinIdentityRef: "identityref",
	yang.BuiltinString:      "string", yang.BuiltinInt8: "int8", yang.BuiltinEnumeration: "enumeration",
}

// valid compiles s, which must give nothing but remarks on the order of
// statements under both policies. It returns both schemas.
func (s *fileSet) valid(t *testing.T) []*yang.Schema {
	t.Helper()
	var schemas []*yang.Schema
	for modeName, mode := range policyModes {
		schema, diags := s.compile(mode)
		for _, d := range diags {
			if d.Code != yang.CodeCanonicalStatementOrder {
				t.Errorf("%s: unexpected %s: %s", modeName, located(d), d.Message)
			}
		}
		if schema == nil {
			t.Fatalf("%s: no schema", modeName)
		}
		schemas = append(schemas, schema)
	}
	return schemas
}

// invalid is checkErrors without the remarks on the order of statements.
func (s *fileSet) invalid(t *testing.T, want ...string) {
	t.Helper()
	for modeName, mode := range policyModes {
		schema, diags := s.compile(mode)
		var got []string
		for _, d := range diags {
			if d.Code != yang.CodeCanonicalStatementOrder {
				got = append(got, located(d))
			}
		}
		if schema != nil || !slices.Equal(got, want) {
			t.Errorf("%s: schema = %v, findings = %q, want %q", modeName, schema != nil, got, want)
		}
	}
}

// properties writes what a deviation can change in n, except for its must
// statements, leaving out what n does not have.
func properties(n yang.Node) string {
	var all []string
	add := func(format string, values ...any) { all = append(all, fmt.Sprintf(format, values...)) }
	if !n.Config() {
		add("state")
	}
	if m, ok := n.(interface{ Mandatory() bool }); ok && m.Mandatory() {
		add("mandatory")
	}
	if e, ok := n.(interface {
		MinElements() uint64
		MaxElements() (uint64, bool)
	}); ok {
		if e.MinElements() > 0 {
			add("min=%d", e.MinElements())
		}
		if limit, bounded := e.MaxElements(); bounded {
			add("max=%d", limit)
		}
	}
	if typed, ok := n.(interface {
		Type() *yang.Type
		Units() string
	}); ok {
		add("%s", builtinNames[typed.Type().BuiltinKind()])
		if typed.Units() != "" {
			add("units=%s", typed.Units())
		}
	}
	switch n := n.(type) {
	case *yang.Leaf:
		if value, ok := n.Default(); ok {
			add("default=%s", value)
		}
	case *yang.LeafList:
		for value := range n.Defaults() {
			add("default=%s", value)
		}
	case *yang.Choice:
		if n.DefaultCase() != nil {
			add("default=%s", n.DefaultCase().Name())
		}
	case *yang.List:
		for unique := range n.Uniques() {
			add("unique=%s(%s)", unique.Raw(), names(unique.Leaves()))
		}
	}
	return strings.Join(all, " ")
}

// deviating returns a set in which module d deviates from module m.
func deviating(version, target, deviations string) *fileSet {
	return newSet().
		implement("m.yang", module("m", version, target)).
		implement("d.yang", module("d", version, "import m { prefix t; }\n"+deviations))
}

func TestDeviatedProperties(t *testing.T) {
	const typedefs = `typedef p { type int8; default 7; units u; } `
	for name, tt := range map[string]struct {
		versions             []string
		target, path, change string
		want                 string
	}{
		"add to a leaf": {bothVersions, `leaf a { type string; }`, "/t:a",
			`deviate add { units u; default x; config false; }`, "state string units=u default=x"},
		"add mandatory":          {bothVersions, `leaf a { type string; }`, "/t:a", `deviate add { mandatory true; }`, "mandatory string"},
		"add limits":             {bothVersions, `leaf-list a { type string; }`, "/t:a", `deviate add { min-elements 1; max-elements 2; }`, "min=1 max=2 string"},
		"add to leaf-list":       {[]string{"1.1"}, `leaf-list a { type string; default x; }`, "/t:a", `deviate add { default y; default z; }`, "string default=x default=y default=z"},
		"add unique":             {bothVersions, `list a { config false; unique b; leaf b { type string; } container c { leaf d { type string; } } }`, "/t:a", `deviate add { unique "t:b c/d"; }`, "state unique=b(b) unique=t:b c/d(b d)"},
		"add over a typedef":     {bothVersions, typedefs + `leaf a { type p; }`, "/t:a", `deviate add { default 1; units v; }`, "int8 units=v default=1"},
		"add to a choice":        {bothVersions, `choice a { case b; }`, "/t:a", `deviate add { default b; }`, "default=b"},
		"several deviates":       {bothVersions, `leaf a { type string; units u; default x; }`, "/t:a", `deviate delete { units u; } deviate add { units v; } deviate replace { default y; }`, "string units=v default=y"},
		"replace in a leaf":      {bothVersions, `leaf a { type string; units u; default x; config true; }`, "/t:a", `deviate replace { type int8; units v; default 1; config false; }`, "state int8 units=v default=1"},
		"replace mandatory":      {bothVersions, `leaf a { type string; mandatory true; }`, "/t:a", `deviate replace { mandatory false; }`, "string"},
		"replace limits":         {bothVersions, `list a { config false; min-elements 1; max-elements 2; leaf b { type string; } }`, "/t:a", `deviate replace { min-elements 3; max-elements unbounded; }`, "state min=3"},
		"replace implicit":       {bothVersions, `leaf-list a { type string; }`, "/t:a", `deviate replace { config false; min-elements 1; max-elements 2; }`, "state min=1 max=2 string"},
		"replace all defaults":   {[]string{"1.1"}, `leaf-list a { type string; default x; default y; }`, "/t:a", `deviate replace { default z; }`, "string default=z"},
		"replace default case":   {bothVersions, `choice a { default b; case b; case c; }`, "/t:a", `deviate replace { default c; }`, "default=c"},
		"replace typedef's type": {bothVersions, typedefs + `leaf a { type p; }`, "/t:a", `deviate replace { type string; }`, "string"},
		"delete from a leaf":     {bothVersions, `leaf a { type string; units u; default x; }`, "/t:a", `deviate delete { units u; default x; }`, "string"},
		"delete shows typedef's": {bothVersions, typedefs + `leaf a { type p; units v; default 1; }`, "/t:a", `deviate delete { units v; default 1; }`, "int8 units=u default=7"},
		"delete one default":     {[]string{"1.1"}, `leaf-list a { type string; default x; default y; default z; }`, "/t:a", `deviate delete { default y; }`, "string default=x default=z"},
		"delete unique":          {bothVersions, `list a { config false; unique b; unique c; leaf b { type string; } leaf c { type string; } }`, "/t:a", `deviate delete { unique b; }`, "state unique=c(c)"},
		"delete default case":    {bothVersions, `choice a { default b; case b; }`, "/t:a", `deviate delete { default b; }`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range tt.versions {
				for _, schema := range deviating(version, tt.target, `deviation "`+tt.path+`" { `+tt.change+` }`).valid(t) {
					n := mustFindSchema[yang.Node](t, schema, "/m:a")
					if got := properties(n); got != tt.want {
						t.Errorf("%s: properties = %q, want %q", version, got, tt.want)
					}
				}
			}
		})
	}
}

// A property has to suit the kind of the node, and be there or not depending on the
// kind of deviation.
func TestInvalidDeviations(t *testing.T) {
	for name, tt := range map[string]struct {
		versions       []string
		target, change string
		want           []string
	}{
		"add what is there": {bothVersions, `leaf a { type string; units u; default x; config true; mandatory false; }`,
			`deviate add { units v; default y; config false; mandatory true; }`, []string{"units 3:34", "default 3:43", "config 3:54", "mandatory 3:68"}},
		"add limits twice":             {bothVersions, `leaf-list a { type string; min-elements 0; max-elements 5; }`, `deviate add { min-elements 1; max-elements 2; }`, []string{"min-elements 3:34", "max-elements 3:50"}},
		"replace what is not there":    {bothVersions, `leaf a { type string; }`, `deviate replace { units v; default y; }`, []string{"units 3:38", "default 3:47"}},
		"replace a typedef's":          {bothVersions, `typedef p { type string; units u; default x; } leaf a { type p; }`, `deviate replace { units v; default y; }`, []string{"units 3:38", "default 3:47"}},
		"delete what is not there":     {bothVersions, `leaf a { type string; }`, `deviate delete { units u; default x; must "1"; }`, []string{"units 3:37", "default 3:46", "must 3:57"}},
		"delete other values":          {bothVersions, `leaf a { type string; must "a"; }`, `deviate delete { must "b"; }`, []string{"must 3:37"}},
		"delete one of several others": {[]string{"1.1"}, `leaf-list a { type string; default x; default y; }`, `deviate delete { default z; }`, []string{"default 3:37"}},
		"delete a typedef's":           {bothVersions, `typedef p { type string; units u; default x; } leaf a { type p; }`, `deviate delete { units v; default y; }`, []string{"units 3:37", "default 3:46"}},
		"delete twice":                 {bothVersions, `leaf a { type string; units u; }`, `deviate delete { units u; } deviate delete { units u; }`, []string{"units 3:65"}},
		"add after add":                {bothVersions, `leaf a { type string; }`, `deviate add { units u; } deviate add { units v; }`, []string{"units 3:59"}},
		"leaf property in a container": {bothVersions, `container a;`, `deviate add { units u; default x; mandatory true; min-elements 1; unique b; }`, []string{"units 3:34", "default 3:43", "mandatory 3:54", "min-elements 3:70", "unique 3:86"}},
		"list property in a leaf":      {bothVersions, `leaf a { type string; }`, `deviate add { max-elements 1; unique b; }`, []string{"max-elements 3:34", "unique 3:50"}},
		"must in a choice":             {bothVersions, `choice a;`, `deviate add { must "1"; }`, []string{"must 3:34"}},
		"config of an RPC":             {bothVersions, `rpc a;`, `deviate replace { config false; }`, []string{"config 3:38"}},
		"must in a notification":       {[]string{"1"}, `notification a;`, `deviate add { must "1"; }`, []string{"must 3:34"}},
		"default of a leaf-list":       {[]string{"1"}, `leaf-list a { type string; }`, `deviate add { default x; }`, []string{"default 3:34"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range tt.versions {
				var want []string
				for _, position := range tt.want {
					want = append(want, "d.yang syntax_error "+position)
				}
				deviating(version, tt.target, `deviation "/t:a" { `+tt.change+` }`).invalid(t, want...)
			}
		})
	}
}

// The only default or units of a node is deleted whatever the argument, as in the
// models of SR Linux, which write a default with an undeclared prefix.
func TestDeviateDeleteMismatch(t *testing.T) {
	for name, tt := range map[string]struct {
		versions       []string
		target, change string
		positions      []string
		want           string
	}{
		"units and default": {bothVersions, `leaf a { type string; units u; default x; }`, `deviate delete { units v; default y; }`,
			[]string{"units 3:37", "default 3:46"}, "string"},
		"prefix of an identity": {bothVersions, `identity b; identity i { base b; } leaf a { type identityref { base b; } default i; }`,
			`deviate delete { default x:i; }`, []string{"default 3:37"}, "identityref"},
		"default case":         {bothVersions, `choice a { default b; case b; }`, `deviate delete { default t:b; }`, []string{"default 3:37"}, ""},
		"only default of many": {[]string{"1.1"}, `leaf-list a { type string; default x; }`, `deviate delete { default y; }`, []string{"default 3:37"}, "string"},
		"then add": {bothVersions, `leaf a { type string; default x; }`, `deviate delete { default y; } deviate add { default z; }`,
			[]string{"default 3:37"}, "string default=z"},
		"typedef's shows": {bothVersions, `typedef p { type string; default p; } leaf a { type p; default x; }`, `deviate delete { default y; }`,
			[]string{"default 3:37"}, "string default=p"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range tt.versions {
				set := deviating(version, tt.target, `deviation "/t:a" { `+tt.change+` }`)
				var want []string
				for _, position := range tt.positions {
					want = append(want, "deviate_delete_mismatch "+position)
				}
				for modeName, mode := range policyModes {
					schema, diags := set.compile(mode)
					severity := yang.SeverityError
					if mode == yang.PolicyTolerant {
						severity = yang.SeverityWarning
					}
					var got []string
					for _, d := range diags {
						got = append(got, finding(d))
						if d.Severity != severity || d.Location.File != "d.yang" || d.Path != "/m:a" {
							t.Errorf("%s/%s: diagnostic = %+v", version, modeName, d)
						}
					}
					if !slices.Equal(got, want) || (schema != nil) != (mode == yang.PolicyTolerant) {
						t.Fatalf("%s/%s: schema = %v, findings = %q, want %q", version, modeName, schema != nil, got, want)
					}
					if schema != nil {
						if got := properties(mustFindSchema[yang.Node](t, schema, "/m:a")); got != tt.want {
							t.Errorf("%s: properties = %q, want %q", version, got, tt.want)
						}
					}
				}
			}
		})
	}
}

// The type is part of the deviating module, and so are its names.
func TestDeviatedTypeBelongsToTheDeviatingModule(t *testing.T) {
	for _, version := range bothVersions {
		schema := deviating(version, `typedef same { type string; } leaf a { type same; } leaf b { type same; }`, `
typedef same { type int8 { range "1..5"; } }
identity i;
deviation "/t:a" { deviate replace { type same { range "2..3"; } } }
deviation "/t:b" { deviate replace { type t:same; } }`).valid(t)[0]
		if got := levels(leafType(t, schema, "/m:a")); got != "d:same -" {
			t.Errorf("%s: levels of a = %q", version, got)
		}
		if got := ranges(leafType(t, schema, "/m:a").Effective()); got != "2..3" {
			t.Errorf("%s: ranges of a = %q", version, got)
		}
		if got := levels(leafType(t, schema, "/m:b")); got != "m:same -" {
			t.Errorf("%s: levels of b = %q", version, got)
		}
	}
	deviating("1.1", `leaf a { type int8; }`, `deviation "/t:a" { deviate replace { type absent; } }`).
		invalid(t, "d.yang unknown_type type 3:43")
}

// The prefix of the deviating module does not stand for that of the list.
func TestDeviatedUniqueNamesAugmentedLeaf(t *testing.T) {
	for _, version := range bothVersions {
		schema := deviating(version, `list l { key k; leaf k { type string; } leaf x { type int8; } }`, `
augment "/t:l" { leaf x { type string; } }
deviation "/t:l" { deviate add { unique "d:x"; unique "x"; } }`).valid(t)[0]
		var types []string
		for unique := range mustFind(t, schema, "/m:l").(*yang.List).Uniques() {
			for leaf := range unique.Leaves() {
				types = append(types, builtinNames[leaf.Type().BuiltinKind()])
			}
		}
		if got := strings.Join(types, " "); got != "string int8" {
			t.Errorf("%s: types of the unique leaves = %q", version, got)
		}
	}
}

// Every config property below a deviated node follows it.
func TestDeviatedConfigIsInherited(t *testing.T) {
	const target = `container a { container b { leaf c { type string; } } } container x { leaf y { type string; config true; } }`
	schema := deviating("1.1", target, `deviation "/t:a" { deviate add { config false; } }`).valid(t)[0]
	if mustFind(t, schema, "/m:a/b/c").Config() {
		t.Error("the leaf below state data is configuration")
	}
	deviating("1.1", target, `deviation "/t:x" { deviate add { config false; } }`).invalid(t, "m.yang syntax_error config 2:100")
	deviating("1.1", target, `deviation "/t:x" { deviate add { config false; } } deviation "/t:x/t:y" { deviate replace { config false; } }`).
		valid(t)
}

// retained compiles s under both policies. Strict has to give no diagnostic, and
// Tolerant a warning at each of the given places.
func (s *fileSet) retained(t *testing.T, want ...string) (strict, tolerant *yang.Schema) {
	t.Helper()
	strict, diags := s.compile(yang.PolicyStrict)
	if strict == nil || len(diags) != 0 {
		t.Fatalf("Strict: schema = %v, diagnostics = %+v", strict != nil, diags)
	}
	tolerant, diags = s.compile(yang.PolicyTolerant)
	var got []string
	for _, d := range diags {
		if d.Severity != yang.SeverityWarning || d.Code != yang.CodeDeviateNotSupportedRetained {
			t.Errorf("Tolerant: diagnostic = %+v", d)
		}
		got = append(got, fmt.Sprintf("%s:%d", d.Location.File, d.Location.Line))
	}
	if tolerant == nil || !slices.Equal(got, want) {
		t.Fatalf("Tolerant: schema = %v, warnings = %q, want %q", tolerant != nil, got, want)
	}
	return strict, tolerant
}

func notSupported(schema *yang.Schema) string {
	var paths []string
	for _, path := range strings.Fields(tree(schema)) {
		if n, err := schema.FindSchemaPath(path); err == nil && n.DeviatedNotSupported() {
			paths = append(paths, path)
		}
	}
	return strings.Join(paths, " ")
}

func TestDeviateNotSupported(t *testing.T) {
	for name, tt := range map[string]struct {
		target, path string
		strict       string // the tree
		marked       string
	}{
		"leaf":           {`leaf a { type string; } leaf b { type string; }`, "/t:a", "/m:b", "/m:a"},
		"subtree":        {`container a { container b { leaf c { type string; } } leaf d { type string; } }`, "/t:a/t:b", "/m:a /m:a/d", "/m:a/b /m:a/b/c"},
		"last in a list": {`list a { config false; leaf b { type string; } }`, "/t:a/t:b", "/m:a", "/m:a/b"},
		"case":           {`choice a { case b { leaf c { type string; } } case d; }`, "/t:a/t:b", "/m:a /m:a/d", "/m:a/b /m:a/b/c"},
		"implicit case":  {`choice a { leaf b { type string; } case d; }`, "/t:a/t:b", "/m:a /m:a/d", "/m:a/b /m:a/b/b"},
		"node of an implicit case": {`choice a { leaf b { type string; } case d; }`, "/t:a/t:b/t:b",
			"/m:a /m:a/d", "/m:a/b /m:a/b/b"},
		"only node of a case": {`choice a { case b { leaf b { type string; } } }`, "/t:a/t:b/t:b", "/m:a /m:a/b", "/m:a/b/b"},
		"rpc":                 {`rpc a { input { leaf b { type string; } } } leaf c { type string; }`, "/t:a", "/m:c", "/m:a /m:a/input /m:a/input/b /m:a/output"},
		"input": {`rpc a { input { leaf b { type string; } } output { leaf c { type string; } } }`, "/t:a/t:input",
			"/m:a /m:a/input /m:a/output /m:a/output/c", "/m:a/input /m:a/input/b"},
		"leaf of an output": {`rpc a { output { leaf c { type string; } } }`, "/t:a/t:output/t:c", "/m:a /m:a/input /m:a/output", "/m:a/output/c"},
		"notification":      {`notification a; notification b;`, "/t:a", "/m:b", "/m:a"},
		"key and list":      {`container x { list a { key b; leaf b { type string; } } }`, "/t:x/t:a", "/m:x", "/m:x/a /m:x/a/b"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range bothVersions {
				set := deviating(version, tt.target, `deviation "`+tt.path+`" { deviate not-supported; }`)
				strict, tolerant := set.retained(t, "d.yang:3")
				if got := tree(strict); got != tt.strict {
					t.Errorf("%s: Strict tree = %q, want %q", version, got, tt.strict)
				}
				if got := notSupported(strict); got != "" {
					t.Errorf("%s: Strict marks %q", version, got)
				}
				whole := newSet().implement("m.yang", module("m", version, tt.target)).mustCompile(t)
				if got := tree(tolerant); got != tree(whole) {
					t.Errorf("%s: Tolerant tree = %q, want %q", version, got, tree(whole))
				}
				if got := notSupported(tolerant); got != tt.marked {
					t.Errorf("%s: marked = %q, want %q", version, got, tt.marked)
				}
			}
		})
	}
}

// Without the node, what names it is wrong. The deviation is given as the reason.
func TestDeviationRemovesNamedNode(t *testing.T) {
	for name, tt := range map[string]struct{ target, path, want string }{
		"key":          {`list l { key k; leaf k { type string; } leaf b { type string; } }`, "/t:l/t:k", "m.yang unknown_child_name key 2:14"},
		"unique":       {`list l { unique "c/k"; config false; container c { leaf k { type string; } } }`, "/t:l/t:c/t:k", "m.yang unknown_child_name unique 2:17"},
		"default case": {`choice l { default k; case k; }`, "/t:l/t:k", "m.yang unknown_child_name default 2:20"},
	} {
		t.Run(name, func(t *testing.T) {
			set := deviating("1.1", tt.target, `deviation "`+tt.path+`" { deviate not-supported; }`)
			schema, diags := set.compile(yang.PolicyStrict)
			if schema != nil || len(diags) != 1 || located(diags[0]) != tt.want || lines(diags[0].Related) != "d.yang:3" {
				t.Errorf("Strict: diagnostics = %+v, want %s", diags, tt.want)
			}
			if schema, diags := set.compile(yang.PolicyTolerant); schema == nil || len(diags) != 1 {
				t.Errorf("Tolerant: schema = %v, diagnostics = %+v", schema != nil, diags)
			}
		})
	}
}

func TestDeviationsOfAugmentedNodes(t *testing.T) {
	for _, version := range bothVersions {
		newSet().
			implement("m.yang", module("m", version, `container top; list l { key k; leaf k { type string; } }`)).
			implement("a.yang", module("a", version, `import m { prefix m; }
augment "/m:top" { container box { leaf x { type string; } leaf y { type string; } } }
augment "/m:top/a:box" { leaf late { type string; } }`)).
			implement("0.yang", strings.Replace(module("d", version, `import m { prefix m; } import a { prefix aug; }
deviation "/m:top/aug:box/aug:x" { deviate replace { type int8; } }
deviation "/m:top/aug:box/aug:y" { deviate not-supported; }
deviation "/m:top/aug:box/aug:late" { deviate add { default 5; } }`), "module d", "module _d", 1)).
			inEveryOrder(func(set *fileSet) {
				schema, _ := set.compile(yang.PolicyStrict)
				if schema == nil {
					t.Fatalf("%s: no schema", version)
				}
				box := mustFind(t, schema, "/m:top/a:box").(*yang.Container)
				if got := names(box.DataChildren()); got != "x late" {
					t.Errorf("%s: children = %q", version, got)
				}
				if got := properties(box.DataChild("urn:a", "x")) + ", " + properties(box.DataChild("urn:a", "late")); got != "int8, string default=5" {
					t.Errorf("%s: leaves = %q", version, got)
				}
			})
	}
}

// Each expansion of a grouping has its own nodes and properties.
func TestDeviationOfOneExpansion(t *testing.T) {
	for _, version := range bothVersions {
		schema, diags := deviating(version, `
grouping g { list l { config false; unique x; min-elements 1; leaf x { type string; units u; } leaf y { type string; } } }
container a { uses g; } container b { uses g; }`, `
deviation "/t:a/t:l" { deviate replace { min-elements 2; } deviate delete { unique x; } }
deviation "/t:a/t:l/t:x" { deviate replace { type int8; units v; } }
deviation "/t:a/t:l/t:y" { deviate not-supported; }`).compile(yang.PolicyStrict)
		if schema == nil {
			t.Fatalf("%s: %+v", version, diags)
		}
		for path, want := range map[string]string{
			"/m:a/l": "state min=2", "/m:a/l/x": "state int8 units=v",
			"/m:b/l": "state min=1 unique=x(x)", "/m:b/l/x": "state string units=u", "/m:b/l/y": "state string",
		} {
			if got := properties(mustFind(t, schema, path)); got != want {
				t.Errorf("%s: %s: %q, want %q", version, path, got, want)
			}
		}
		if n, err := schema.FindDataPath("/m:a/l/y"); err == nil {
			t.Errorf("%s: found %v", version, n)
		}
	}
}

// Modules apply in the order of their names, whatever the order of the set, and a
// node goes only after all other deviations of what is in it.
func TestDeviationsOfSeveralModules(t *testing.T) {
	deviation := func(name, body string) string { return module(name, "1.1", "import m { prefix t; }\n"+body) }
	newSet().
		implement("m.yang", module("m", "1.1", `leaf a { type string; units u; } container gone { leaf x { type string; } }`)).
		implement("1.yang", deviation("c", `deviation "/t:a" { deviate add { units w; } }`+"\n"+`deviation "/t:gone/t:x" { deviate add { units w; } }`)).
		implement("2.yang", deviation("b", `deviation "/t:a" { deviate delete { units u; } }`+"\n"+`deviation "/t:gone" { deviate not-supported; }`)).
		implement("3.yang", deviation("d", `deviation "/t:gone" { deviate not-supported; }`+"\n"+`deviation "/t:a" { deviate add { default x; } deviate replace { config false; } }`)).
		inEveryOrder(func(set *fileSet) {
			strict, tolerant := set.retained(t, "2.yang:4", "3.yang:3")
			if got := tree(strict); got != "/m:a" {
				t.Fatalf("tree = %q", got)
			}
			for _, schema := range []*yang.Schema{strict, tolerant} {
				a := mustFind(t, schema, "/m:a")
				if got := properties(a); got != "state string units=w default=x" {
					t.Errorf("order %v: properties = %q", set.inputs, got)
				}
				var applied []string
				for _, d := range a.Provenance().Deviations {
					applied = append(applied, fmt.Sprintf("%s %s:%d", d.Module.Name(), d.Location.File, d.Location.Line))
				}
				if got := strings.Join(applied, ", "); got != "b 2.yang:3, c 1.yang:3, d 3.yang:4" {
					t.Errorf("order %v: deviations = %q", set.inputs, got)
				}
			}
			gone := mustFind(t, tolerant, "/m:gone")
			if got := len(gone.Provenance().Deviations); got != 2 {
				t.Errorf("%d deviations of the retained node, want 2", got)
			}
		})
}

func TestNodeWithoutDeviations(t *testing.T) {
	schema := deviating("1.1", `container a { leaf b { type string; } }`, `deviation "/t:a" { deviate add { must "b"; } }`).valid(t)[0]
	if got := mustFind(t, schema, "/m:a/b").Provenance().Deviations; got != nil {
		t.Errorf("deviations = %+v, want none of the parent", got)
	}
	list := mustFind(t, schema, "/m:a").Provenance().Deviations
	list[0].Module = nil
	if mustFind(t, schema, "/m:a").Provenance().Deviations[0].Module == nil {
		t.Error("a caller can change the schema")
	}
}

// must statements are not exposed yet, but a delete has to find them.
func TestDeviatedMust(t *testing.T) {
	const refined = `grouping g { container a { must "1"; must "2"; } } uses g { refine a { must "3"; } }`
	for _, change := range []string{
		`deviate add { must "4"; } deviate delete { must "4"; }`,
		`deviate delete { must "1"; must "2"; must "3"; } deviate add { must "1"; }`,
	} {
		deviating("1.1", refined, `deviation "/t:a" { `+change+` }`).valid(t)
	}
	deviating("1.1", refined, `deviation "/t:a" { deviate delete { must "3"; must "3"; } }`).
		invalid(t, "d.yang syntax_error must 3:47")
	deviating("1.1", `rpc r; notification n;`, `deviation "/t:r/t:input" { deviate add { must "1"; } } deviation "/t:n" { deviate add { must "1"; } }`).
		valid(t)
}

func TestDeviationWithoutTarget(t *testing.T) {
	for name, tt := range map[string]struct {
		set  *fileSet
		want []string
	}{
		"no such node": {deviating("1.1", `container a;`, `deviation "/t:a/t:b" { deviate not-supported; }`),
			[]string{"d.yang unknown_child_name deviation 3:11"}},
		"choice left out of the path": {deviating("1.1", `choice c { leaf a { type string; } }`, `deviation "/t:a" { deviate not-supported; }`),
			[]string{"d.yang unknown_child_name deviation 3:11"}},
		"prefix not declared": {deviating("1.1", `container a;`, `deviation "/x:a" { deviate not-supported; }`),
			[]string{"d.yang syntax_error deviation 3:11"}},
		"import-only target": {newSet().
			importOnly("m.yang", module("m", "1.1", `container a;`)).
			implement("d.yang", module("d", "1.1", `import m { prefix t; } deviation "/t:a" { deviate not-supported; }`)),
			[]string{"d.yang unknown_child_name deviation 2:34"}},
		"missing module": {newSet().
			implement("d.yang", module("d", "1.1", `import m { prefix t; } deviation "/t:a" { deviate not-supported; }`)),
			[]string{"d.yang missing_import import 2:8"}},
	} {
		t.Run(name, func(t *testing.T) { tt.set.invalid(t, tt.want...) })
	}
}

// The nodes of an augment that is not applied do not exist either, but that is
// reported once.
func TestDeviationOfUnappliedAugment(t *testing.T) {
	deviating("1.1", `container a;`, `
augment "/t:a/t:b" { leaf c { type string; } }
deviation "/t:a/t:b/d:c" { deviate not-supported; }`).check(t, yang.SeverityWarning, "d.yang unapplied_augment augment 4:9")
}

// A module that says how the server deviates has to be implemented. Older
// revisions of an implemented one do not count.
func TestDeviatingModuleImportOnly(t *testing.T) {
	const body = `import m { prefix t; } deviation "/t:a" { deviate not-supported; } deviation "/t:b" { deviate not-supported; }`
	target := module("m", "1.1", `leaf a { type string; } leaf b { type string; }`)
	newSet().implement("m.yang", target).importOnly("d.yang", module("d", "1.1", body)).
		invalid(t, "d.yang syntax_error deviation 2:24")

	older := strings.Replace(module("d", "1.1", body), "import m { prefix t; }", "import m { prefix t; } revision 2019-01-01;", 1)
	newer := module("d", "1.1", `revision 2020-01-01;`)
	schema := newSet().implement("m.yang", target).importOnly("old.yang", older).implement("new.yang", newer).valid(t)[0]
	if got := tree(schema); got != "/m:a /m:b" {
		t.Errorf("tree = %q, want no deviation applied", got)
	}
}

func TestDeviationInSubmodule(t *testing.T) {
	for _, version := range bothVersions {
		strict, _ := newSet().
			implement("t.yang", module("t", version, `leaf a { type string; }`)).
			implement("m.yang", module("m", version, `include s;`)).
			unlisted("s.yang", submodule("s", version, `import t { prefix other; } deviation "/other:a" { deviate not-supported; }`)).
			retained(t, "s.yang:2")
		if got := tree(strict); got != "" {
			t.Errorf("%s: tree = %q", version, got)
		}
	}
}

// Without a type, a leaf means nothing. One in the same or in another module puts
// that right.
func TestDeviationLeavesNoType(t *testing.T) {
	const target = `leaf a { type string; } leaf-list b { type string; }`
	set := deviating("1", target, `deviation "/t:a" { deviate delete { type string; } } deviation "/t:b" { deviate delete { type string; } }`)
	schema, diags := set.compile(yang.PolicyTolerant)
	var errors []string
	for _, d := range diags {
		if d.Severity == yang.SeverityError {
			errors = append(errors, located(d))
		}
	}
	if want := []string{"d.yang syntax_error type 3:37", "d.yang syntax_error type 3:90"}; schema != nil || !slices.Equal(errors, want) {
		t.Errorf("errors = %q, want %q", errors, want)
	}

	newSet().
		implement("m.yang", module("m", "1", `leaf a { type string; }`)).
		implement("d.yang", module("d", "1", `import m { prefix t; } deviation "/t:a" { deviate delete { type string; } }`)).
		implement("e.yang", module("e", "1", `import m { prefix t; } typedef x { type int8; } deviation "/t:a" { deviate add { type x; } }`)).
		inEveryOrder(func(set *fileSet) {
			schema, diags := set.compile(yang.PolicyTolerant)
			if schema == nil {
				t.Fatalf("diagnostics = %+v", diags)
			}
			if got := levels(leafType(t, schema, "/m:a")); got != "e:x -" {
				t.Errorf("type = %q", got)
			}
		})
}

// The same type can have different prefixes in the two modules.
func TestDeletedTypeIsComparedByModule(t *testing.T) {
	const typedefs = `typedef p { type string; } typedef q { type string; } leaf a { type p; }`
	schema, diags := deviating("1", typedefs, `deviation "/t:a" { deviate delete { type t:p; } deviate add { type t:q; } }`).compile(yang.PolicyTolerant)
	if schema == nil || levels(leafType(t, schema, "/m:a")) != "m:q -" {
		t.Errorf("schema = %v, diagnostics = %+v", schema, diags)
	}
	if schema, _ := deviating("1", typedefs, `deviation "/t:a" { deviate delete { type t:q; } deviate add { type t:q; } }`).compile(yang.PolicyTolerant); schema != nil {
		t.Error("another type is deleted")
	}
}

// A deviation with an error causes no other findings.
func TestBrokenDeviations(t *testing.T) {
	const target = `leaf a { type string; units u; } list l { key k; leaf k { type string; } }`
	for name, tt := range map[string]struct {
		change string
		want   []string
	}{
		"lost delete":            {`deviation "/t:a" { deviate delete { units u x; } } deviation "/t:a" { deviate add { units v; } }`, []string{"units 3:45"}},
		"lost add":               {`deviation "/t:a" { deviate delete { units u; } } deviation "/t:a" { deviate ad { units v; } } deviation "/t:a" { deviate delete { units v; } }`, []string{"deviate 3:77"}},
		"misspelled deviation":   {`deviatoin "/t:a" { deviate delete { units u; } } deviation "/t:a" { deviate add { units v; } }`, []string{"deviatoin 3:1"}},
		"misspelled deviate":     {`deviation "/t:a" { deviat delete { units u; } } deviation "/t:a" { deviate add { units v; } }`, []string{"deviat 3:20"}},
		"path not known":         {`deviation "/t:a b" { deviate delete { units u; } } deviation "/t:a" { deviate add { units v; } }`, []string{"deviation 3:11"}},
		"undeclared prefix":      {`deviation "/x:a" { deviate delete { units u; } } deviation "/t:a" { deviate add { units v; } }`, []string{"deviation 3:11"}},
		"one of two properties":  {`deviation "/t:a" { deviate add { default x y; } } deviation "/t:a" { deviate replace { default z; } }`, []string{"default 3:44"}},
		"others are still found": {`deviation "/t:a" { deviate add { default x y; } } deviation "/t:a" { deviate add { units v; } }`, []string{"default 3:44", "units 3:84"}},
	} {
		t.Run(name, func(t *testing.T) {
			var want []string
			for _, position := range tt.want {
				want = append(want, "d.yang syntax_error "+position)
			}
			deviating("1.1", target, tt.change).invalid(t, want...)
		})
	}
	// Broken targets are not missing.
	deviating("1.1", `leaf a { type; } container b { uses absent; }`,
		`deviation "/t:a" { deviate add { units u; } } deviation "/t:b/t:x" { deviate not-supported; }`).
		invalid(t, "m.yang syntax_error type 2:10", "m.yang unknown_grouping uses 2:37")
}

// A deviation cannot turn a valid augment into one that adds mandatory nodes, but
// a node that is gone is not mandatory.
func TestDeviationsAndMandatoryAugments(t *testing.T) {
	base := func(augment, deviation string) *fileSet {
		return deviating("1.1", `container a;`, `augment "/t:a" { `+augment+` } deviation "/t:a/d:b" { `+deviation+` }`)
	}
	base(`leaf b { type string; }`, `deviate add { mandatory true; }`).valid(t)
	base(`leaf b { type string; mandatory true; }`, `deviate not-supported;`).compileStrict(t)
	base(`leaf b { type string; mandatory true; }`, `deviate replace { mandatory false; }`).
		check(t, yang.SeverityWarning, "d.yang augment_mandatory_cross_module augment 3:9")
}

func (s *fileSet) compileStrict(t *testing.T) *yang.Schema {
	t.Helper()
	schema, diags := s.compile(yang.PolicyStrict)
	if schema == nil || len(diags) > 0 {
		t.Fatalf("schema = %v, diagnostics = %+v", schema != nil, diags)
	}
	return schema
}

// The time for many deviations, also of one node, does not explode.
func TestManyDeviations(t *testing.T) {
	const count = 5000
	var target, deviations strings.Builder
	for i := range count {
		fmt.Fprintf(&target, "leaf a%d { type string; }\n", i)
		fmt.Fprintf(&deviations, "deviation \"/t:c/t:a%d\" { deviate not-supported; }\n", i)
		fmt.Fprintf(&deviations, "deviation \"/t:c\" { deviate add { must \"%d\"; } }\n", i)
		fmt.Fprintf(&deviations, "augment \"/t:x%d\" { leaf y { type string; } } deviation \"/t:x%d/d:y\" { deviate not-supported; }\n", i, i)
	}
	start := time.Now()
	schema, diags := deviating("1.1", "container c {\n"+target.String()+"}", deviations.String()).compile(yang.PolicyTolerant)
	if schema == nil || len(diags) != 2*count {
		t.Fatalf("schema = %v, %d diagnostics", schema != nil, len(diags))
	}
	deviating("1.1", "container c {\n"+target.String()+"}", deviations.String()).compile(yang.PolicyStrict)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("compilation took %v", elapsed)
	}
}
