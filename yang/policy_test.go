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
	"io/fs"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

// codeFixtures has a set for each code, in which nothing else is reported.
var codeFixtures = map[yang.DiagnosticCode]*fileSet{
	yang.CodeDuplicateImplementedRevision: newSet().
		implement("n1.yang", revised("2020-01-01", "1.1")).
		implement("n2.yang", revised("2021-01-01", "1.1")),
	yang.CodeSubmoduleCircularInclude: newSet().
		implement("m.yang", module("m", "1", `include s;`)).
		unlisted("s.yang", submodule("s", "1", `include s;`)),
	yang.CodeOrphanSubmodule: newSet().
		implement("m.yang", module("m", "1.1", ``)).
		implement("s.yang", submodule("s", "1.1", ``)),
	yang.CodeTypedefInUnincludedSubmodule: newSet().
		implement("m.yang", module("m", "1", `include s; leaf a { type t; }`)).
		unlisted("s.yang", submodule("s", "1", `include u;`)).
		unlisted("u.yang", submodule("u", "1", `typedef t { type string; }`)),
	yang.CodeIncludeRevisionMismatch: newSet().
		implement("m.yang", module("m", "1.1", `include s { revision-date 2020-01-01; }`)).
		unlisted("s.yang", submodule("s", "1.1", `revision 2021-01-01;`)),
	yang.CodeDeviateDeleteMismatch: oneModule("1.1", `leaf a { type string; units u; } deviation "/m:a" { deviate delete { units v; } }`),
	yang.CodeIfFeatureWhitespace:   oneModule("1.1", `feature f; leaf a { if-feature "f "; type string; }`),
	yang.CodeDuplicateModuleNamespace: newSet().
		implement("m.yang", `module m { namespace "urn:same"; prefix m; }`).
		implement("n.yang", `module n { namespace "urn:same"; prefix n; }`),
	yang.CodeUnappliedAugment: oneModule("1.1", `grouping g { container a; } uses g { augment b { leaf c { type string; } } }`),
	yang.CodeAugmentMandatoryCrossModule: newSet().
		implement("b.yang", module("b", "1.1", `container c;`)).
		implement("m.yang", module("m", "1.1", `import b { prefix b; } augment "/b:c" { leaf a { type string; mandatory true; } }`)),
	yang.CodeUnappliedDeviation: newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; } deviation /n:c { deviate not-supported; }`)).
		neverImplement("n.yang", module("n", "1.1", `container c;`)),
	yang.CodePatternLenient:               oneModule("1.1", `leaf a { type string { pattern "["; } }`),
	yang.CodeEmptyList:                    oneModule("1.1", `list l { config false; }`),
	yang.CodeEmptyAugment:                 oneModule("1.1", `container c; augment "/m:c";`),
	yang.CodeEmptyInputOutput:             oneModule("1.1", `rpc r { input; }`),
	yang.CodeRefineWithoutBlock:           oneModule("1.1", `grouping g { container a; } uses g { refine a; }`),
	yang.CodeMisplacedDeviateSubstatement: oneModule("1.1", `leaf-list a { type string; default a; } deviation "/m:a" { deviate replace { default b; default c; } }`),
	yang.CodeUnknownExtension:             oneModule("1.1", `m:x;`),
	yang.CodeDeviateNotSupportedRetained:  oneModule("1.1", `container c; deviation "/m:c" { deviate not-supported; }`),
	yang.CodeFaultInUnusedGrouping:        oneModule("1.1", `grouping g { list l { key a; leaf b { type string; } } }`),
	yang.CodeDefaultWhitespace:            oneModule("1.1", `leaf a { type int8; default "1 "; }`),
	yang.CodeImportRevisionMismatch: newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix n; revision-date 2020-01-01; }`)).
		importOnly("n.yang", revised("2021-01-01", "1.1")),
	yang.CodeIfFeatureUndefined:           oneModule("1.1", `leaf a { if-feature f; type string; }`),
	yang.CodeXPathNonStandardFunction:     oneModule("1.1", `container c { must "f()"; }`),
	yang.CodeXPathFunctionArity:           oneModule("1.1", `container c { must "true(1)"; }`),
	yang.CodeXPathFunctionRequiresYang11:  oneModule("1", `container c { must "deref(.)"; }`),
	yang.CodeXPathUnprefixedAtRoot:        oneModule("1.1", `choice c { when "a"; }`),
	yang.CodeUnresolvedLeafref:            oneModule("1.1", `leaf a { type leafref { path "../b"; } }`),
	yang.CodeLeafrefToStateData:           oneModule("1.1", `leaf a { type string; config false; } leaf b { type leafref { path "../a"; } }`),
	yang.CodeRequireInstanceOnDerivedType: oneModule("1.1", `typedef t { type instance-identifier; } leaf a { type t { require-instance false; } }`),
	yang.CodeDefaultViolatesRestriction:   oneModule("1.1", `leaf a { type int8 { range "1..2"; } default 3; }`),
	yang.CodeLeafrefDerefInPath:           oneModule("1.1", `leaf a { type leafref { path "deref(../b)/../c"; } }`),
	yang.CodeYang10UnknownStringEscape:    oneModule("1", `description "\d";`),
	yang.CodeRangePlusSign:                oneModule("1.1", `leaf a { type int8 { range "+1"; } }`),
	yang.CodeByteOrderMark:                newSet().implement("m.yang", byteOrderMark+module("m", "1.1", ``)),
	yang.CodeCanonicalStatementOrder:      oneModule("1.1", `container c { description "d"; config true; }`),
	yang.CodeMinElementsAboveMax:          oneModule("1.1", `leaf-list a { type string; min-elements 2; max-elements 1; }`),
	yang.CodeKeyLeafHasDefault:            oneModule("1.1", `list l { key a; leaf a { type string; default x; } }`),
	yang.CodeRevisionStatementOrder:       oneModule("1.1", `revision 2020-01-01; revision 2021-01-01;`),

	yang.CodeSyntaxError:        oneModule("1.1", `leaf a;`),
	yang.CodeMissingImport:      oneModule("1.1", `import absent { prefix x; }`),
	yang.CodeUnreadableFile:     {files: fstest.MapFS{}, inputs: []yang.ModuleInput{{Path: "m.yang"}}},
	yang.CodeUnknownType:        oneModule("1.1", `leaf a { type t; }`),
	yang.CodeDuplicateChildName: oneModule("1.1", `container a; container a;`),
	yang.CodeUnknownChildName:   oneModule("1.1", `choice c { default a; case b; }`),
	yang.CodeUnknownGrouping:    oneModule("1.1", `uses g;`),
	yang.CodeUnknownIdentity:    oneModule("1.1", `identity a { base b; }`),
	yang.CodeIdentityCycle:      oneModule("1.1", `identity a { base a; }`),
	yang.CodeUnknownFeature: newSet().
		implement("m.yang", module("m", "1", `include s; leaf a { if-feature f; type string; }`)).
		unlisted("s.yang", submodule("s", "1", `include u;`)).
		unlisted("u.yang", submodule("u", "1", `feature f;`)),
	yang.CodeFeatureCycle:           oneModule("1.1", `feature f { if-feature f; }`),
	yang.CodeLeafrefCycle:           oneModule("1.1", `leaf a { type leafref { path "../a"; } }`),
	yang.CodeInvalidDefault:         oneModule("1.1", `leaf a { type int8; default x; }`),
	yang.CodeInvalidRequireInstance: oneModule("1.1", `leaf a { type string { require-instance true; } }`),
}

// fixedCodes are the codes whose errors leave no schema that is not a guess.
var fixedCodes = []yang.DiagnosticCode{
	yang.CodeSyntaxError, yang.CodeMissingImport, yang.CodeUnreadableFile,
	yang.CodeUnknownType, yang.CodeDuplicateChildName, yang.CodeUnknownChildName,
	yang.CodeUnknownGrouping, yang.CodeUnknownIdentity, yang.CodeIdentityCycle,
	yang.CodeUnknownFeature, yang.CodeFeatureCycle,
	yang.CodeLeafrefCycle, yang.CodeInvalidDefault, yang.CodeInvalidRequireInstance,
}

// tolerantCodes are the codes that Strict never reports, with the code that it has
// instead. See TestOverrideOfDeviateNotSupportedRetained for the one without.
var tolerantCodes = map[yang.DiagnosticCode]yang.DiagnosticCode{
	yang.CodeDeviateNotSupportedRetained: 0,
	yang.CodeFaultInUnusedGrouping:       yang.CodeUnknownChildName,
	yang.CodeDefaultWhitespace:           yang.CodeInvalidDefault,
	yang.CodeImportRevisionMismatch:      yang.CodeMissingImport,
	yang.CodeIfFeatureUndefined:          yang.CodeUnknownFeature,
}

var ruleActions = map[yang.RuleAction]yang.Severity{
	yang.RuleForceError:   yang.SeverityError,
	yang.RuleForceWarning: yang.SeverityWarning,
	yang.RuleForceInfo:    yang.SeverityInfo,
}

func oneModule(version, body string) *fileSet {
	return newSet().implement("m.yang", module("m", version, body))
}

func (s *fileSet) compileWith(policy yang.CompilePolicy) (*yang.Schema, []yang.Diagnostic) {
	return yang.Compile(s.schemaSet(), yang.CompileOptions{Policy: policy})
}

func TestOverrideChangesSeverity(t *testing.T) {
	for code, set := range codeFixtures {
		for modeName, mode := range policyModes {
			if _, ok := tolerantCodes[code]; ok && mode == yang.PolicyStrict {
				continue // see TestOverrideOfTolerantCodes
			}
			for action, want := range ruleActions {
				if slices.Contains(fixedCodes, code) {
					want = yang.SeverityError
				}
				schema, diags := set.compileWith(yang.CompilePolicy{Mode: mode, Overrides: map[yang.DiagnosticCode]yang.RuleAction{code: action}})
				if len(diags) != 1 || diags[0].Code != code || diags[0].Severity != want {
					t.Errorf("%v/%s: action %v gives %+v, want severity %v", code, modeName, action, diags, want)
				}
				if (schema != nil) != (want != yang.SeverityError) {
					t.Errorf("%v/%s: action %v gives schema = %v", code, modeName, action, schema != nil)
				}
			}
		}
	}
}

// An override of a code that only Tolerant has does not make Strict weaker.
func TestOverrideOfTolerantCodes(t *testing.T) {
	for code, instead := range tolerantCodes {
		for action := range ruleActions {
			schema, diags := codeFixtures[code].compileWith(yang.CompilePolicy{Overrides: map[yang.DiagnosticCode]yang.RuleAction{code: action}})
			if instead != 0 && (schema != nil || len(diags) != 1 || diags[0].Code != instead || diags[0].Severity != yang.SeverityError) {
				t.Errorf("%v: action %v gives %+v, want the error %v", code, action, diags, instead)
			}
		}
	}
}

// Only the mode decides whether a node that is not supported stays.
func TestOverrideOfDeviateNotSupportedRetained(t *testing.T) {
	const code = yang.CodeDeviateNotSupportedRetained
	for action := range ruleActions {
		schema, diags := codeFixtures[code].compileWith(yang.CompilePolicy{Overrides: map[yang.DiagnosticCode]yang.RuleAction{code: action}})
		if schema == nil || len(diags) != 0 || tree(schema) != "" {
			t.Errorf("action %v: schema = %v, diagnostics = %+v, want an empty schema", action, schema, diags)
		}
	}
}

func TestOverrideConcernsOneCode(t *testing.T) {
	set := oneModule("1.1", `list l { config false; } rpc r { input; } container c { description "d"; config true; }`)
	severities := func(policy yang.CompilePolicy) map[yang.DiagnosticCode]yang.Severity {
		_, diags := set.compileWith(policy)
		got := map[yang.DiagnosticCode]yang.Severity{}
		for _, d := range diags {
			got[d.Code] = d.Severity
		}
		return got
	}
	for modeName, mode := range policyModes {
		want := severities(yang.CompilePolicy{Mode: mode})
		if len(want) != 3 {
			t.Fatalf("%s: codes = %v, want three", modeName, want)
		}
		for _, action := range []yang.RuleAction{yang.RuleDefault, 99} {
			got := severities(yang.CompilePolicy{Mode: mode, Overrides: map[yang.DiagnosticCode]yang.RuleAction{yang.CodeEmptyList: action}})
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: action %v gives %v, want the defaults %v", modeName, action, got, want)
			}
		}
		want[yang.CodeEmptyList] = yang.SeverityInfo
		got := severities(yang.CompilePolicy{Mode: mode, Overrides: map[yang.DiagnosticCode]yang.RuleAction{yang.CodeEmptyList: yang.RuleForceInfo}})
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: severities = %v, want %v", modeName, got, want)
		}
	}
}

// Lowering a code under Strict has the effect that Tolerant has.
func TestLoweredErrorIsRecoveredFrom(t *testing.T) {
	set := oneModule("1.1", `list l { config false; } container after;`)
	schema, _ := set.compileWith(yang.CompilePolicy{Overrides: map[yang.DiagnosticCode]yang.RuleAction{yang.CodeEmptyList: yang.RuleForceWarning}})
	if schema == nil {
		t.Fatal("Compile() returned no schema")
	}
	if got := names(schema.DataChildren()); got != "l after" {
		t.Errorf("top level = %q, want l and after", got)
	}
}

// A lowered TypedefInUnincludedSubmodule leaves a leaf with the type.
func TestLoweredTypedefInUnincludedSubmodule(t *testing.T) {
	const code = yang.CodeTypedefInUnincludedSubmodule
	for _, action := range []yang.RuleAction{yang.RuleForceWarning, yang.RuleForceInfo} {
		schema, diags := codeFixtures[code].compileWith(yang.CompilePolicy{Overrides: map[yang.DiagnosticCode]yang.RuleAction{code: action}})
		if schema == nil {
			t.Fatalf("Compile() returned no schema: %+v", diags)
		}
		if got := levels(leafType(t, schema, "/a")); got != "m:t -" {
			t.Errorf("type levels = %q, want the typedef and its builtin type", got)
		}
	}
}

// Without its orphan submodule, a module lacks the types defined there. That is
// a consequence of the orphan only if the orphan is an error.
func TestTypeOfOrphanSubmodule(t *testing.T) {
	const orphan = yang.CodeOrphanSubmodule
	set := newSet().
		implement("m.yang", module("m", "1.1", `include s; leaf a { type t; }`)).
		unlisted("s.yang", submodule("s", "1.1", `include u;`)).
		unlisted("u.yang", submodule("u", "1.1", `typedef t { type string; }`))
	for action, want := range map[yang.RuleAction][]yang.DiagnosticCode{
		yang.RuleForceError:   {orphan},
		yang.RuleForceWarning: {orphan, yang.CodeUnknownType},
		yang.RuleForceInfo:    {orphan, yang.CodeUnknownType},
	} {
		for modeName, mode := range policyModes {
			schema, diags := set.compileWith(yang.CompilePolicy{Mode: mode, Overrides: map[yang.DiagnosticCode]yang.RuleAction{orphan: action}})
			var got []yang.DiagnosticCode
			for _, d := range diags {
				got = append(got, d.Code)
			}
			if schema != nil || !slices.Equal(got, want) {
				t.Errorf("%s: action %v gives %v, want %v and no schema", modeName, action, got, want)
			}
		}
	}
}

// A code that is an error does not hide the problems of its file.
func TestRaisedCodeHidesNothing(t *testing.T) {
	set := oneModule("1.1", `container c { description "d"; config true; } leaf a { type t; }`)
	_, diags := set.compileWith(yang.CompilePolicy{Overrides: map[yang.DiagnosticCode]yang.RuleAction{yang.CodeCanonicalStatementOrder: yang.RuleForceError}})
	if len(diags) != 2 || diags[0].Severity != yang.SeverityError || diags[1].Code != yang.CodeUnknownType {
		t.Errorf("diagnostics = %+v, want the order as an error and the unknown type", diags)
	}
}

// serialFS is only safe for use by one goroutine at a time, which the race
// detector checks.
type serialFS struct {
	fstest.MapFS
	uses *int
}

func (s serialFS) Open(name string) (fs.File, error) {
	*s.uses++
	return s.MapFS.Open(name)
}

func (s serialFS) ReadFile(name string) ([]byte, error) {
	*s.uses++
	return s.MapFS.ReadFile(name)
}

func TestDiagnosticOrderIsStable(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(8))
	set := newSet()
	var want []string
	for i := range 60 {
		name := "n" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		// The first files take the longest to parse.
		body := `leaf a { type string } leaf b; include s;`
		for range 60 - i {
			body += ` container c { config maybe; }`
		}
		set.implement(name+".yang", module(name, "1.1", body))
		want = append(want, name+".yang")
	}
	set.unlisted("x/s.yang", `submodule s {`).unlisted("y/s.yang", `submodule s { leaf; }`)

	var first []yang.Diagnostic
	for run := range 20 {
		_, diags := yang.Compile(yang.SchemaSet{FS: serialFS{set.files, new(int)}, Modules: set.inputs}, yang.CompileOptions{})
		if run == 0 {
			first = diags
			var files []string
			for _, d := range diags {
				if d.Location.File[0] == 'n' {
					files = append(files, d.Location.File)
				}
			}
			if got := slices.Compact(files)[:len(want)]; !slices.Equal(got, want) {
				t.Fatalf("files = %q, want the order of the set", got)
			}
		} else if !reflect.DeepEqual(diags, first) {
			t.Fatalf("run %d gives other diagnostics or another order", run)
		}
	}
}
