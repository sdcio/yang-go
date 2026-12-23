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
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

const header = "module m {\n namespace \"urn:m\";\n prefix m;\n"

func TestErrorDiagnostics(t *testing.T) {
	tests := []struct {
		name         string
		text         string
		code         yang.DiagnosticCode
		line, column int
	}{
		{"empty file", "", yang.CodeSyntaxError, 1, 1},
		{"missing semicolon", header + " leaf a {\n  type string\n }\n}\n", yang.CodeSyntaxError, 6, 2},
		{"missing closing brace", header + " container a {\n }\n", yang.CodeSyntaxError, 6, 1},
		{"extra closing brace", header + "}\n}\n", yang.CodeSyntaxError, 5, 1},
		{"statement without keyword", header + " ;\n}\n", yang.CodeSyntaxError, 4, 2},
		{"unterminated string", header + " description \"open;\n}\n", yang.CodeSyntaxError, 4, 14},
		{"unterminated comment", header + "}\n  /* open\n", yang.CodeSyntaxError, 5, 3},
		{"unterminated comment after slash", header + "}\n/*/", yang.CodeSyntaxError, 5, 1},
		{"concatenation without string", header + " description \"a\" + b;\n}\n", yang.CodeSyntaxError, 4, 20},
		{"comment inside unquoted string", "module m {\n namespace http://m;\n prefix m;\n}\n", yang.CodeSyntaxError, 2, 17},
		{"columns count code points", header + " description \"é世🙂\" oops;\n}\n", yang.CodeSyntaxError, 4, 20},
		{"column after a combining mark", header + " description \"e\u0301\" oops;\n}\n", yang.CodeSyntaxError, 4, 19},
		{"tab is one column", header + "\t\t;\n}\n", yang.CodeSyntaxError, 4, 3},
		{"CRLF line endings", "module m {\r\n namespace \"urn:m\"; prefix m;\r\n ;\r\n}\r\n", yang.CodeSyntaxError, 3, 2},
		{"invalid UTF-8", header + " description \"é\xff\";\n}\n", yang.CodeSyntaxError, 4, 16},
		{"nesting too deep", header + strings.Repeat("container a{", 2_000), yang.CodeSyntaxError, 4, 11989},
		{"not a module", "container a;\n", yang.CodeSyntaxError, 1, 1},
		{"unknown statement", header + " contaner a;\n}\n", yang.CodeSyntaxError, 4, 2},
		{"invalid identifier", header + " container 1a;\n}\n", yang.CodeSyntaxError, 4, 12},
		{"missing argument", header + " container;\n}\n", yang.CodeSyntaxError, 4, 2},
		{"repeated statement", header + " prefix n;\n}\n", yang.CodeSyntaxError, 4, 2},
		{"missing namespace", "module m {\n prefix m;\n}\n", yang.CodeSyntaxError, 1, 1},
		{"leaf without type", header + " leaf a;\n}\n", yang.CodeSyntaxError, 4, 2},
		{"unknown YANG version", "module m {\n yang-version 2;\n namespace \"urn:m\";\n prefix m;\n}\n", yang.CodeSyntaxError, 2, 15},
		{"unknown type", header + " leaf a { type strin; }\n}\n", yang.CodeUnknownType, 4, 16},
		{"unknown grouping", header + " uses gg;\n}\n", yang.CodeUnknownGrouping, 4, 7},
		{"unknown refine target", header + " grouping g;\n uses g {\n  refine a { config true; }\n }\n}\n", yang.CodeUnknownChildName, 6, 10},
		{"unknown type in a leaf-list", header + " list a { config false; leaf-list b { type strin; } }\n}\n", yang.CodeUnknownType, 4, 44},
		{"unknown key leaf", header + " list l {\n  key \"a b\";\n  leaf a { type string; }\n }\n}\n", yang.CodeUnknownChildName, 5, 7},
		{"unknown unique leaf", header + " list l {\n  unique \"a c/b\";\n  config false;\n  leaf a { type string; }\n  container c;\n }\n}\n", yang.CodeUnknownChildName, 5, 10},
		{"unknown default case", header + " choice c {\n  default b;\n  case a;\n }\n}\n", yang.CodeUnknownChildName, 5, 11},
		{"duplicate child", header + " container a;\n leaf a { type string; }\n}\n", yang.CodeDuplicateChildName, 5, 2},
	}
	for _, tt := range tests {
		for modeName, mode := range policyModes {
			t.Run(tt.name+"/"+modeName, func(t *testing.T) {
				schema, diags := compileText(t, mode, tt.text)
				if schema != nil {
					t.Error("Compile() returned a schema")
				}
				if len(diags) != 1 {
					t.Fatalf("diagnostics = %+v, want exactly one", diags)
				}
				d := diags[0]
				if d.Code != tt.code || d.Severity != yang.SeverityError {
					t.Errorf("got %v with severity %v, want %v as an error", d.Code, d.Severity, tt.code)
				}
				if d.Location.File != "test.yang" || d.Location.Line != tt.line || d.Location.Column != tt.column {
					t.Errorf("location = %+v, want test.yang:%d:%d", d.Location, tt.line, tt.column)
				}
				if d.Message == "" {
					t.Error("message is empty")
				}
			})
		}
	}
}

func TestDiagnosticByteSpan(t *testing.T) {
	text := header + " /* é */ leaf a { type strin; }\n}\n"
	_, diags := compileText(t, yang.PolicyStrict, text)
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v, want exactly one", diags)
	}
	loc := diags[0].Location
	if got := text[loc.ByteStart:loc.ByteEnd]; got != "strin" {
		t.Errorf("byte span covers %q, want %q", got, "strin")
	}
}

func TestUnreadableFile(t *testing.T) {
	inputs := []yang.ModuleInput{{Path: "absent.yang"}}
	for name, set := range map[string]yang.SchemaSet{
		"missing file":   {FS: fstest.MapFS{}, Modules: inputs},
		"no file system": {Modules: inputs},
	} {
		t.Run(name, func(t *testing.T) {
			schema, diags := yang.Compile(set, yang.CompileOptions{})
			if schema != nil || len(diags) != 1 {
				t.Fatalf("Compile() = %v, %+v; want nil and one diagnostic", schema, diags)
			}
			if d := diags[0]; d.Code != yang.CodeUnreadableFile || d.Location.File != "absent.yang" {
				t.Errorf("diagnostic = %+v, want CodeUnreadableFile for absent.yang", d)
			}
		})
	}
}

func TestImportOnlyModuleAddsNoNodes(t *testing.T) {
	schema, diags := yang.Compile(yang.SchemaSet{
		FS:      fstest.MapFS{"m.yang": {Data: []byte(header + " container a;\n}\n")}},
		Modules: []yang.ModuleInput{{Path: "m.yang", Conformance: yang.ConformanceImportOnly}},
	}, yang.CompileOptions{})
	if schema == nil {
		t.Fatalf("Compile() returned no schema: %+v", diags)
	}
	if schema.Module("m") == nil {
		t.Error("import-only module is missing from the schema")
	}
	if node, err := schema.FindDataPath("/m:a"); err == nil {
		t.Errorf("FindDataPath() = %v, want an error", node)
	}
	if got := names(schema.Module("m").DataChildren()) + names(schema.Module("m").SchemaChildren()); got != "" {
		t.Errorf("import-only module has children %q", got)
	}
}

func TestImportOnlyNodesAreCheckedSeparately(t *testing.T) {
	files := fstest.MapFS{
		"new.yang": {Data: []byte(header + " container a;\n}\n")},
		"old.yang": {Data: []byte(header + " container a;\n}\n")},
		"bad.yang": {Data: []byte(header + " container a;\n choice a;\n}\n")},
	}
	for other, valid := range map[string]bool{"old.yang": true, "bad.yang": false} {
		schema, diags := yang.Compile(yang.SchemaSet{FS: files, Modules: []yang.ModuleInput{
			{Path: other, Conformance: yang.ConformanceImportOnly},
			{Path: "new.yang"},
		}}, yang.CompileOptions{})
		if (schema != nil) != valid {
			t.Fatalf("%s: diagnostics = %+v, want valid = %v", other, diags, valid)
		}
		if valid {
			mustFind(t, schema, "/m:a")
		}
	}
}

func TestDiagnosticCodeStrings(t *testing.T) {
	for code, want := range map[yang.DiagnosticCode]string{
		yang.CodeDuplicateImplementedRevision: "duplicate_implemented_revision",
		yang.CodeSubmoduleCircularInclude:     "submodule_circular_include",
		yang.CodeOrphanSubmodule:              "orphan_submodule",
		yang.CodeDuplicateModuleNamespace:     "duplicate_module_namespace",
		yang.CodePatternLenient:               "pattern_lenient",
		yang.CodeTypedefInUnincludedSubmodule: "typedef_in_unincluded_submodule",
		yang.CodeMissingImport:                "missing_import",
		yang.CodeYang10UnknownStringEscape:    "yang10_unknown_string_escape",
		yang.CodeEmptyList:                    "empty_list",
		yang.CodeEmptyAugment:                 "empty_augment",
		yang.CodeEmptyInputOutput:             "empty_input_output",
		yang.CodeIncludeRevisionMismatch:      "include_revision_mismatch",
		yang.CodeDeviateDeleteMismatch:        "deviate_delete_mismatch",
		yang.CodeIfFeatureWhitespace:          "if_feature_whitespace",
		yang.CodeRefineWithoutBlock:           "refine_without_block",
		yang.CodeMisplacedDeviateSubstatement: "misplaced_deviate_substatement",
		yang.CodeDeviateNotSupportedRetained:  "deviate_not_supported_retained",
		yang.CodeFaultInUnusedGrouping:        "fault_in_unused_grouping",
		yang.CodeDefaultWhitespace:            "default_whitespace",
		yang.CodeImportRevisionMismatch:       "import_revision_mismatch",
		yang.CodeXPathNonStandardFunction:     "xpath_non_standard_function",
		yang.CodeXPathFunctionArity:           "xpath_function_arity",
		yang.CodeXPathFunctionRequiresYang11:  "xpath_function_requires_yang11",
		yang.CodeXPathUnprefixedAtRoot:        "xpath_unprefixed_at_root",
		yang.CodeRangePlusSign:                "range_plus_sign",
		yang.CodeByteOrderMark:                "byte_order_mark",
		yang.CodeCanonicalStatementOrder:      "canonical_statement_order",
		yang.CodeRevisionStatementOrder:       "revision_statement_order",
		yang.CodeSyntaxError:                  "syntax_error",
		yang.CodeUnreadableFile:               "unreadable_file",
		yang.CodeUnknownType:                  "unknown_type",
		yang.CodeUnknownGrouping:              "unknown_grouping",
		yang.CodeUnappliedAugment:             "unapplied_augment",
		yang.CodeAugmentMandatoryCrossModule:  "augment_mandatory_cross_module",
		yang.CodeDuplicateChildName:           "duplicate_child_name",
		yang.CodeUnknownChildName:             "unknown_child_name",
		yang.CodeUnknownIdentity:              "unknown_identity",
		yang.CodeIdentityCycle:                "identity_cycle",
	} {
		if got := code.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

func TestRelatedLocations(t *testing.T) {
	for name, tt := range map[string]struct {
		text         string
		line, column int
	}{
		"repeated statement": {header + " prefix n;\n}\n", 3, 2},
		"duplicate child":    {header + " container a;\n container a;\n}\n", 4, 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := compileText(t, yang.PolicyStrict, tt.text)
			if len(diags) != 1 || len(diags[0].Related) != 1 {
				t.Fatalf("diagnostics = %+v, want one with one related location", diags)
			}
			if got := diags[0].Related[0]; got.Line != tt.line || got.Column != tt.column {
				t.Errorf("related location = %+v, want %d:%d", got, tt.line, tt.column)
			}
		})
	}
}
