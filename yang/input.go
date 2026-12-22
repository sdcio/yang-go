package yang

import (
	"io/fs"

	"github.com/sdcio/yang-go/internal/syntax"
)

// Conformance states whether a module contributes nodes to the schema.
type Conformance uint8

const (
	ConformanceImplemented Conformance = iota
	ConformanceImportOnly              // supplies definitions but no nodes
)

// ModuleInput selects one module file of a SchemaSet.
type ModuleInput struct {
	Path        string // path within SchemaSet.FS
	Conformance Conformance
}

// SchemaSet is the complete input of one compilation. Only the listed modules
// are compiled, and an import never adds one that is not listed.
//
// The submodules of a listed module need no entry: they are looked up in FS by
// their file names, and if that fails by the content of the other .yang files.
// Listing one gives it precedence over unlisted files; its Conformance has no
// meaning, because it has that of its module.
type SchemaSet struct {
	FS      fs.FS
	Modules []ModuleInput
}

// DiscoverSchemaSet returns the set of all modules in the .yang files of fsys,
// in lexical order of their paths, each with the given conformance. Submodules
// are not listed. A file that is neither is listed, so that Compile reports it.
//
// Every revision of a module is listed. With ConformanceImplemented, Compile
// reports all but the newest unless the caller changes their conformance.
func DiscoverSchemaSet(fsys fs.FS, defaultConformance Conformance) (SchemaSet, error) {
	set := SchemaSet{FS: fsys}
	paths, err := yangFiles(fsys, func(err error) error { return err })
	if err != nil {
		return SchemaSet{}, err
	}
	for _, path := range paths {
		src, err := readFile(fsys, path)
		if err != nil {
			return SchemaSet{}, err
		}
		if keyword, _ := syntax.Header(src); keyword != "submodule" {
			set.Modules = append(set.Modules, ModuleInput{Path: path, Conformance: defaultConformance})
		}
	}
	return set, nil
}

// PolicyMode selects how deviations from the YANG RFCs are treated.
type PolicyMode uint8

const (
	PolicyStrict   PolicyMode = iota // RFC rules
	PolicyTolerant                   // preset for vendor models; known quirks are warnings
)

// CompilePolicy governs which findings prevent a schema.
type CompilePolicy struct {
	Mode PolicyMode
}

// CompileOptions configures Compile. The zero value is strict.
type CompileOptions struct {
	Policy CompilePolicy
}
