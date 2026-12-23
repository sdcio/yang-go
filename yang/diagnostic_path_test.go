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
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// A finding about a node has its schema path, which leads to the node if there is
// a schema.
func TestDiagnosticPath(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		code yang.DiagnosticCode
		path string
	}{
		"duplicate name":     {`container c { leaf a { type string; } leaf a { type string; } }`, yang.CodeDuplicateChildName, "/m:c/a"},
		"missing key leaf":   {`container c { list l { key k; leaf a { type string; } } }`, yang.CodeUnknownChildName, "/m:c/l"},
		"config below state": {`container c { config false; container d { config true; } }`, yang.CodeSyntaxError, "/m:c/d"},
		"list without key":   {`list l { leaf a { type string; } }`, yang.CodeSyntaxError, "/m:l"},
		"key with default":   {`list l { key k; leaf k { type string; default a; } }`, yang.CodeKeyLeafHasDefault, "/m:l/k"},
		"wrong default":      {`grouping g { leaf a { type int8; default x; } } container c { uses g; }`, yang.CodeInvalidDefault, "/m:c/a"},
		"narrowed default":   {`typedef t { type int8; default 5; } leaf a { type t { range "1..2"; } }`, yang.CodeDefaultViolatesRestriction, "/m:a"},
		"leafref":            {`choice c { leaf a { type leafref { path "../b"; } } }`, yang.CodeUnresolvedLeafref, "/m:c/a/a"},
		"leafref cycle":      {`leaf a { type leafref { path "../a"; } }`, yang.CodeLeafrefCycle, "/m:a"},
		"leafref to state":   {`leaf a { type leafref { path "../b"; } } leaf b { type string; config false; }`, yang.CodeLeafrefToStateData, "/m:a"},
		"element limits":     {`leaf-list a { type string; min-elements 3; max-elements 2; }`, yang.CodeMinElementsAboveMax, "/m:a"},
		"deviation":          {`leaf a { type string; } deviation /m:a { deviate delete { units u; } }`, yang.CodeSyntaxError, "/m:a"},
		"not supported":      {`leaf a { type string; } deviation /m:a { deviate not-supported; }`, yang.CodeDeviateNotSupportedRetained, "/m:a"},
		"action":             {`list l { config false; leaf b { type string; } action a; }`, yang.CodeSyntaxError, "/m:l"},
		"typedef":            {`typedef t { type int8; default x; }`, yang.CodeInvalidDefault, ""},
		"unused grouping":    {`grouping g { leaf a { type int8; default x; } }`, yang.CodeFaultInUnusedGrouping, ""},
		"syntax":             {`leaf a { type string } leaf b { type string; }`, yang.CodeSyntaxError, ""},
	} {
		schema, diags := oneModule("1.1", tt.body).compile(yang.PolicyTolerant)
		if len(diags) != 1 || diags[0].Code != tt.code || diags[0].Path != tt.path {
			t.Errorf("%s: diagnostics = %+v, want %v with path %q", name, diags, tt.code, tt.path)
		}
		if schema != nil && tt.path != "" {
			if _, err := schema.FindSchemaPath(tt.path); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}
