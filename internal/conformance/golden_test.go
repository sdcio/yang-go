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

//go:build conformance

package conformance

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

var (
	update = flag.Bool("update", false, "write the golden files instead of comparing with them")
	dump   = flag.String("dump", "", "a directory to write the full list of nodes of each set to")
)

var severities = map[yang.Severity]string{yang.SeverityError: "error", yang.SeverityWarning: "warning", yang.SeverityInfo: "info"}

// TestGolden compiles each model set under both policies and compares the
// result with testdata/<set>.<policy>.golden. Strict errors fail the run for
// standard models; for vendor models they are only recorded.
func TestGolden(t *testing.T) {
	for _, m := range modelSets {
		t.Run(m.name, func(t *testing.T) {
			set := m.load(t)
			for _, policy := range policies {
				t.Run(policy.name, func(t *testing.T) {
					schema, diags := yang.Compile(set, options(policy.mode))
					if schema == nil && (m.strict || policy.mode == yang.PolicyTolerant) {
						t.Errorf("no schema\n%s", inventory(slices.DeleteFunc(slices.Clone(diags), func(d yang.Diagnostic) bool { return !isError(d) })))
					}
					name := m.name + "." + strings.ToLower(policy.name)
					compareGolden(t, name, result(t, name, set, schema, diags))
				})
			}
		})
	}
}

// result describes a compilation: the diagnostics of each module by severity
// and code, with the place of each error, and for each module the number of its
// nodes and a hash of the path, kind and builtin type of all of them.
func result(t *testing.T, name string, set yang.SchemaSet, schema *yang.Schema, diags []yang.Diagnostic) []byte {
	var out bytes.Buffer
	implemented := 0
	for _, m := range set.Modules {
		if m.Conformance == yang.ConformanceImplemented {
			implemented++
		}
	}
	fmt.Fprintf(&out, "modules: %d implemented, %d import-only\n\ndiagnostics:\n", implemented, len(set.Modules)-implemented)

	counts := map[string]int{}
	for _, d := range diags {
		line := fmt.Sprintf("%s %s %s", d.Location.Module, severities[d.Severity], d.Code)
		if isError(d) {
			line += fmt.Sprintf(" %s:%d", d.Location.File, d.Location.Line)
		}
		counts[line]++
	}
	for _, line := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(&out, "%s %d\n", line, counts[line])
	}
	if schema == nil {
		out.WriteString("\nno schema\n")
		return out.Bytes()
	}

	out.WriteString("\nnodes:\n")
	modules := map[string][]string{}
	for n := range nodes(schema.SchemaChildren()) {
		modules[n.Module().Name()] = append(modules[n.Module().Name()], describe(n))
	}
	var all strings.Builder
	for _, module := range slices.Sorted(maps.Keys(modules)) {
		lines := modules[module]
		slices.Sort(lines)
		text := strings.Join(lines, "\n") + "\n"
		hash := sha256.Sum256([]byte(text))
		fmt.Fprintf(&out, "%s %d %s\n", module, len(lines), hex.EncodeToString(hash[:8]))
		all.WriteString(text)
	}
	if *dump != "" {
		if err := os.WriteFile(filepath.Join(*dump, name+".nodes"), []byte(all.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

// describe gives the schema path, kind and builtin type of a node. All nodes
// have a schema path, but those in RPCs and notifications no data path.
func describe(n yang.Node) string {
	line := n.SchemaPath() + " " + kindNames[n.Kind()]
	if typed, ok := n.(interface{ Type() *yang.Type }); ok {
		line += " " + builtinNames[typed.Type().BuiltinKind()]
	}
	return line
}

var kindNames = map[yang.NodeKind]string{
	yang.KindContainer: "container", yang.KindList: "list", yang.KindLeaf: "leaf", yang.KindLeafList: "leaf-list",
	yang.KindChoice: "choice", yang.KindCase: "case", yang.KindAnyData: "anydata", yang.KindAnyXML: "anyxml",
	yang.KindRPC: "rpc", yang.KindAction: "action", yang.KindInput: "input", yang.KindOutput: "output",
	yang.KindNotification: "notification",
}

var builtinNames = map[yang.BuiltinKind]string{
	yang.BuiltinBinary:             "binary",
	yang.BuiltinBits:               "bits",
	yang.BuiltinBoolean:            "boolean",
	yang.BuiltinDecimal64:          "decimal64",
	yang.BuiltinEmpty:              "empty",
	yang.BuiltinEnumeration:        "enumeration",
	yang.BuiltinIdentityRef:        "identityref",
	yang.BuiltinInstanceIdentifier: "instance-identifier",
	yang.BuiltinInt8:               "int8",
	yang.BuiltinInt16:              "int16",
	yang.BuiltinInt32:              "int32",
	yang.BuiltinInt64:              "int64",
	yang.BuiltinLeafRef:            "leafref",
	yang.BuiltinString:             "string",
	yang.BuiltinUint8:              "uint8",
	yang.BuiltinUint16:             "uint16",
	yang.BuiltinUint32:             "uint32",
	yang.BuiltinUint64:             "uint64",
	yang.BuiltinUnion:              "union",
}

func compareGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	file := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(got, want) {
		return
	}
	var diff strings.Builder
	gone, added := lineSet(want), lineSet(got)
	for _, line := range slices.Sorted(maps.Keys(gone)) {
		if !added[line] {
			fmt.Fprintf(&diff, "- %s\n", line)
		}
	}
	for _, line := range slices.Sorted(maps.Keys(added)) {
		if !gone[line] {
			fmt.Fprintf(&diff, "+ %s\n", line)
		}
	}
	t.Errorf("differs from %s:\n%sSee docs/architecture.md §7 for how to look into this and update the file.", file, diff.String())
}

func lineSet(text []byte) map[string]bool {
	lines := map[string]bool{}
	for _, line := range strings.Split(string(text), "\n") {
		lines[line] = true
	}
	return lines
}
