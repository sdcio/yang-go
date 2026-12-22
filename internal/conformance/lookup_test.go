//go:build conformance

package conformance

import (
	"iter"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// allFeatures is a feature set that forces a view to evaluate every condition.
type allFeatures struct{}

func (allFeatures) Enabled(string, string) bool { return true }

// BenchmarkSRLinuxRead measures reading the schema. Each operation does what its
// name says for all nodes of the Data View. nodes/op is their number.
func BenchmarkSRLinuxRead(b *testing.B) {
	schema := mustCompile(b, srlinux.load(b), srlinux.options(yang.PolicyTolerant))
	view := schema.View(allFeatures{})

	type child struct {
		parent yang.BranchNode // nil at the top level
		node   yang.Node
	}
	var data []child
	var paths []string
	childrenOf := func(parent yang.BranchNode) iter.Seq[yang.Node] {
		if parent == nil {
			return schema.DataChildren()
		}
		return parent.DataChildren()
	}
	var collect func(parent yang.BranchNode)
	collect = func(parent yang.BranchNode) {
		for n := range childrenOf(parent) {
			data = append(data, child{parent, n})
			paths = append(paths, n.DataPath())
			if branch, ok := n.(yang.BranchNode); ok {
				collect(branch)
			}
		}
	}
	collect(nil)

	run := func(name string, read func()) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				read()
			}
			b.ReportMetric(float64(len(data)), "nodes/op")
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(data)), "ns/node")
		})
	}
	run("FindDataPath", func() {
		for i, path := range paths {
			if n, err := schema.FindDataPath(path); err != nil || n != data[i].node {
				b.Fatalf("%s finds %v, %v", path, n, err)
			}
		}
	})
	run("DataChild", func() {
		for _, c := range data {
			var found yang.Node
			if c.parent == nil {
				found = schema.DataChild(c.node.Namespace(), c.node.Name())
			} else {
				found = c.parent.DataChild(c.node.Namespace(), c.node.Name())
			}
			if found != c.node {
				b.Fatalf("%s finds %v", c.node.DataPath(), found)
			}
		}
	})
	walk := func(children func(yang.BranchNode) iter.Seq[yang.Node]) func() {
		var visit func(parent yang.BranchNode)
		visit = func(parent yang.BranchNode) {
			for n := range children(parent) {
				if branch, ok := n.(yang.BranchNode); ok {
					visit(branch)
				}
			}
		}
		return func() { visit(nil) }
	}
	run("DataChildren", walk(childrenOf))
	run("ViewDataChildren", walk(view.DataChildren)) // some nodes are only there without a feature
	b.Run("NewView", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			schema.View(allFeatures{})
		}
	})
}
