//go:build conformance

package conformance

import (
	"flag"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

var pyang = flag.String("pyang", "", "a Python interpreter that has pyang, to compare the standard models with it")

// TestPyang compares the path, kind and builtin type of every node of the
// standard models with what pyang finds. It needs the flag -pyang.
func TestPyang(t *testing.T) {
	if *pyang == "" {
		t.Skip("no -pyang")
	}
	for _, m := range modelSets {
		if !m.strict {
			continue
		}
		t.Run(m.name, func(t *testing.T) {
			set := m.load(t)
			var ours []string
			for n := range nodes(mustCompile(t, set, m.options(yang.PolicyStrict)).SchemaChildren()) {
				ours = append(ours, describe(n))
			}

			var input, faults strings.Builder
			for _, module := range set.Modules {
				conformance := "import-only"
				if module.Conformance == yang.ConformanceImplemented {
					conformance = "implemented"
				}
				fmt.Fprintf(&input, "%s %s\n", conformance, filepath.Join(modelsDir, module.Path))
			}
			cmd := exec.Command(*pyang, "pyang_nodes.py")
			cmd.Stdin, cmd.Stderr = strings.NewReader(input.String()), &faults
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%v\n%s", err, faults.String())
			}
			t.Logf("errors of pyang:\n%s", faults.String())

			theirs := strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' })
			gone, added := difference(theirs, ours), difference(ours, theirs)
			t.Logf("%d nodes, %d of pyang", len(ours), len(theirs))
			for _, line := range gone {
				t.Errorf("only pyang: %s", line)
			}
			for _, line := range added {
				t.Errorf("only yang-go: %s", line)
			}
		})
	}
}

// difference returns the lines of a that b does not have, sorted.
func difference(a, b []string) []string {
	have := map[string]bool{}
	for _, line := range b {
		have[line] = true
	}
	only := slices.DeleteFunc(slices.Clone(a), func(line string) bool { return have[line] })
	slices.Sort(only)
	return only
}
