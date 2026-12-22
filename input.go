package yang

import "io/fs"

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
// are compiled; other files in FS are ignored.
type SchemaSet struct {
	FS      fs.FS
	Modules []ModuleInput
}

// PolicyMode selects how deviations from the YANG RFCs are treated.
type PolicyMode uint8

const (
	PolicyStrict   PolicyMode = iota // follow the RFCs
	PolicyTolerant                   // accept known vendor quirks with a warning
)

// CompilePolicy governs which findings prevent a schema.
type CompilePolicy struct {
	Mode PolicyMode
}

// CompileOptions configures Compile. The zero value is strict.
type CompileOptions struct {
	Policy CompilePolicy
}
