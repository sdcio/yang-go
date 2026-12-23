# yang-go Public Go API Specification

Requires Go 1.23+ (`iter.Seq`). All compiled types are deeply immutable and safe for unlimited concurrent reads with zero locking once `Compile` returns.

## Package Layout

The repository root holds no Go files. Public packages live under `yang/`, everything else under `internal/`.

- `yang` — the public package, imported as `github.com/sdcio/yang-go/yang`: input schema set, compiler, `CompilePolicy`, diagnostics, `*Schema`, `*Module`, `Node` hierarchy, `*Type`, `*Identity`, `*Feature`, `*View`, `LeafrefPath`, `*Pattern`, `*ExtensionDef`/`*ExtensionInstance`.
- `yang/xpath` — immutable, namespace-bound XPath 1.0 AST for `when` and `must` expressions.
- `internal/xpath` — parser for the expressions of `when` and `must`.
- `internal/syntax` — YANG text to statements with exact positions, under the lexical rules of the version the file declares; nesting is limited to 1000 levels. It can also read only the header of a file, which tells modules from submodules.
- `internal/grammar` — the statements of YANG 1.0 and 1.1: substatements, cardinality, argument syntax and statement order.
- `internal/xsd2re2` — internal pure-Go XSD 1.0 to RE2 pattern translator (not exported in v1).
- `internal/conformance` — tests and benchmarks that compile external model sets, built only with the `conformance` tag.

---

## 1. Input Model & Compiler (`package yang`)

```go
package yang

import (
	"io/fs"
	"iter"
	"regexp"

	"github.com/sdcio/yang-go/yang/xpath"
)

type Conformance uint8

const (
	ConformanceImplemented Conformance = iota
	ConformanceImportOnly
)

type ModuleInput struct {
	Path        string      // path within FS
	Conformance Conformance // Implemented or ImportOnly
}

// SchemaSet is the complete input. Without SearchPaths and
// NeverImplemented only the listed modules are compiled; an import never adds one.
// Submodules need no entry: they are looked up in FS by file name, then by content.
// A listed one takes precedence over unlisted files, and its Conformance has no
// meaning.
type SchemaSet struct {
	FS      fs.FS
	Modules []ModuleInput

	// SearchPaths has directories within FS. A module that is imported and not
	// listed is looked up in them and the directories below, in the same way as a
	// submodule. This also holds for what it imports itself. An import without a
	// revision gets the newest one there; the order of the directories has no
	// meaning. What cannot be read counts as empty. Links to directories below a
	// search path are not followed, because they can lead in circles.
	// The modules found are import-only, except those whose nodes an implemented
	// module uses in an augment, a leafref path or a deviation. These are
	// implemented too, unless the set lists another revision.
	// Module.Conformance tells which.
	// With search paths, submodules are looked up only there and in the directories
	// of the listed files, and not in all of FS. One in the directory of its module
	// comes before newer ones elsewhere.
	SearchPaths []string

	// NeverImplemented has files within FS that are not part of the model, but that
	// an import or include may use if neither a listed file nor another one in
	// SearchPaths fits. They need not be in a search path. Such a module is always
	// import-only: what refers to its nodes is not applied, and neither are its own
	// deviations. An entry of Modules for one of these files has no effect.
	NeverImplemented []string
}

// DiscoverSchemaSet lists all modules in the .yang files of fsys, in lexical
// order of their paths, each with the given conformance. Submodules are not
// listed. A file that is neither is listed, so that Compile reports it.
// Every revision of a module is listed. With ConformanceImplemented, Compile
// reports all but the newest unless the caller changes their conformance.
// It fails if fsys is nil or a file or directory cannot be read.
func DiscoverSchemaSet(fsys fs.FS, defaultConformance Conformance) (SchemaSet, error)

type PolicyMode uint8

const (
	PolicyStrict PolicyMode = iota // library default
	PolicyTolerant                 // vendor-quirk preset
)

type RuleAction uint8

const (
	RuleDefault RuleAction = iota // as the mode says
	RuleForceError
	RuleForceWarning
	RuleForceInfo
)

// Overrides take precedence over Mode, and can raise or lower the severity of a
// code. A lowered error is recovered from in the same way as under
// PolicyTolerant. The codes listed as "Always Error" below cannot be lowered,
// because the structure of the schema would have to be guessed; an override of
// such a code has no effect and is not reported.
type CompilePolicy struct {
	Mode      PolicyMode
	Overrides map[DiagnosticCode]RuleAction
}

type CompileOptions struct {
	Policy    CompilePolicy
	RetainAST bool // default false; when false, Statement AST is dropped at freeze
}

// Compile compiles the SchemaSet into an immutable *Schema.
// Returns (nil, diags) if any Error-severity diagnostic remains after policy.
// One run reports the problems of all files. What cannot be read reliably is left
// out, and so are findings that can be a consequence of an error already
// reported. The order of diags depends only on the set and the policy.
// The FS is used by one goroutine at a time.
// The library never logs; callers inspect or log diags.
func Compile(set SchemaSet, opts CompileOptions) (*Schema, []Diagnostic)
```

---

## 2. Diagnostics

```go
type Severity uint8

const (
	SeverityInfo Severity = iota
	SeverityWarning
	SeverityError
)

type DiagnosticCode uint16

func (c DiagnosticCode) String() string // stable snake_case serialization

const (
	// Tolerant preset codes (Error in Strict, Warning in Tolerant)
	CodeDuplicateImplementedRevision DiagnosticCode = iota + 1 // the newest stays implemented, the others become import-only
	CodeUnresolvedLeafref  // a leafref path that leads to no leaf or leaf-list; the leaf has no target
	CodeLeafrefDerefInPath // a leafref path that calls deref(); it is not followed
	CodeLeafrefToStateData // a leafref in configuration that refers to state data; it keeps its target
	CodePatternLenient   // a pattern that is corrected, read with ^ and $ as anchors or, if nothing helps, not applied
	CodeUnappliedAugment // its nodes are left out
	CodeAugmentMandatoryCrossModule // its nodes are kept
	CodeXPathNonStandardFunction
	CodeXPathFunctionArity
	CodeSubmoduleCircularInclude // YANG 1.0 only; each submodule is still compiled once
	CodeOrphanSubmodule          // a submodule that its module does not include; it is skipped
	CodeTypedefInUnincludedSubmodule // YANG 1.0 only; the typedef is used
	CodeDuplicateModuleNamespace // import-only modules count too; all modules are compiled
	CodeDefaultViolatesRestriction // a default outside the range, length or pattern of its type; it is kept
	CodeEmptyList                    // a list without data nodes
	CodeEmptyAugment                 // an augment that adds no nodes
	CodeEmptyInputOutput             // an input or output without data nodes
	CodeRefineWithoutBlock           // YANG 1.1 only: a refine without braces
	CodeMisplacedDeviateSubstatement // a substatement of deviate that its kind of deviation does not take
	CodeIncludeRevisionMismatch      // an include of a submodule revision that the set does not have; another revision is used
	CodeIfFeatureWhitespace          // whitespace before or after an if-feature expression; it has no effect
	CodeDeviateDeleteMismatch        // a deviate delete of the only default or units of a node, with another argument; it is deleted
	CodeUnappliedDeviation           // a deviation of a node that does not exist; it has no effect; CodeUnknownChildName in Strict, unless its module is never implemented
	CodeUnknownExtension             // an extension that its module does not define or that a YANG 1.0 file cannot use; it is kept without a definition

	// Warning in Tolerant; never emitted in Strict
	CodeDeviateNotSupportedRetained // a node that is not supported and kept; an override changes only its severity
	CodeFaultInUnusedGrouping       // an error in a grouping from which nothing in the schema comes; Strict has the code of the error itself
	CodeDefaultWhitespace           // a default that is valid only without the whitespace around it, which is removed; CodeInvalidDefault in Strict
	CodeImportRevisionMismatch      // an import of a module revision that is not there; another revision is used; CodeMissingImport in Strict
	CodeIfFeatureUndefined          // an if-feature with a feature that is not defined; the feature is never enabled; CodeUnknownFeature in Strict

	// Always Warning
	CodeXPathFunctionRequiresYang11
	CodeYang10UnknownStringEscape // YANG 1.0 only; the backslash stands for itself
	CodeRangePlusSign             // a range boundary such as +5, which means the same as 5
	CodeByteOrderMark             // a file that starts with a byte order mark, which is skipped
	CodeMinElementsAboveMax       // a list or leaf-list that no number of entries satisfies
	CodeRequireInstanceOnDerivedType // a require-instance that restricts a typedef; it is applied

	// Always Info
	CodeCanonicalStatementOrder // at most one per source file, with the number of statements concerned
	CodeRevisionStatementOrder
	CodeKeyLeafHasDefault // a default written for a list key, where it has no effect
	CodeXPathUnprefixedAtRoot

	// Always Error (representative core codes); overrides cannot lower these
	CodeSyntaxError   // unreadable text, or a violation of a statement's rules without its own code, forbidden links included
	CodeMissingImport // an imported module or included submodule that the set does not have
	CodeUnknownType
	CodeUnknownGrouping
	CodeUnknownIdentity // a base that does not exist or that a YANG 1.0 file cannot use
	CodeDuplicateChildName
	CodeUnknownChildName // a key, unique path, default case, refine or, in Strict, deviation that names a node that does not exist
	CodeIdentityCycle    // an identity that is derived from itself
	CodeUnknownFeature   // an if-feature with a feature that a YANG 1.0 file cannot use or, in Strict, that is not defined
	CodeFeatureCycle     // a feature that depends on itself
	CodeLeafrefCycle     // a leafref that refers to itself, directly or through others
	CodeInvalidDefault         // a default that is no value of its type, whatever the restrictions
	CodeInvalidRequireInstance // a require-instance in a type that refers to no instance
	CodeUnreadableFile // a listed module file cannot be read
)

type Location struct {
	File      string
	Module    string // for a submodule the module it belongs to; empty when not known
	Line      int // 1-based
	Column    int // 1-based Unicode code points
	ByteStart int // -1 if unavailable
	ByteEnd   int // -1 if unavailable
}

type Diagnostic struct {
	Severity  Severity
	Code      DiagnosticCode
	Message   string
	Location  Location
	Statement string
	Path      string // schema path of the node that the finding is about; empty if it is about something else or a node of an unused grouping
	UsesChain []Location // uses statements that led to a finding inside a grouping, innermost first
	Related   []Location
}
```

---

## 3. Root `*Schema`, `*Module`, and `*View`

```go
type Schema struct { /* unexported immutable fields */ }

// Modules returns all modules in schema set order, import-only ones and every
// revision included. Those from search paths follow, by name and revision.
// Submodules are part of their module.
func (s *Schema) Modules() iter.Seq[*Module]

// Of several revisions, Module finds the implemented one, or else the newest.
// ModuleByNamespace does the same; if several modules share the namespace, it
// finds the first implemented one, or else the first.
func (s *Schema) Module(name string) *Module
func (s *Schema) ModuleByNamespace(ns string) *Module

// Top-level lookup across implemented modules.
func (s *Schema) DataChildren() iter.Seq[Node]
func (s *Schema) DataChild(namespace, local string) Node
func (s *Schema) DataChildrenByName(local string) []Node
func (s *Schema) SchemaChildren() iter.Seq[Node]
func (s *Schema) SchemaChild(namespace, local string) Node
func (s *Schema) SchemaChildrenByName(local string) []Node

// RFC 7951 module-qualified path lookup (/mod:a/b/other:c).
// Returns *AmbiguousPathError if an unprefixed root segment matches >1 module.
func (s *Schema) FindDataPath(path string) (Node, error)
func (s *Schema) FindSchemaPath(path string) (Node, error)

// Feature projection over the unfiltered schema. A feature is enabled if the set
// has it and its own if-feature conditions hold. A nil set has no features, while
// the schema itself hides nothing. The set is asked once per feature and not kept.
// A feature that is not defined, which Tolerant accepts, is not enabled.
func (s *Schema) View(enabled FeatureSet) *View

type AmbiguousPathError struct {
	Path       string
	Segment    string
	Candidates []Node
}

func (e *AmbiguousPathError) Error() string

type FeatureSet interface {
	Enabled(moduleName, featureName string) bool
}

type View struct { /* *Schema + evaluated condition bitset */ }

func (v *View) Schema() *Schema
func (v *View) IsEnabled(n Node) bool // false also if a node around n, such as a case, is not enabled
func (v *View) IsEnumEnabled(e *EnumValue) bool // includes the conditions in the types that e restricts
func (v *View) IsBitEnabled(b *BitValue) bool
func (v *View) IsIdentityEnabled(id *Identity) bool

// A nil parent means the top level of the schema. A parent that is not enabled has
// no children. The arguments of all methods must belong to the schema of the view.
func (v *View) DataChildren(parent BranchNode) iter.Seq[Node]
func (v *View) DataChild(parent BranchNode, namespace, local string) Node
func (v *View) DataChildrenByName(parent BranchNode, local string) []Node
func (v *View) FindDataPath(path string) (Node, error)

type Module struct { /* unexported immutable fields */ }

func (m *Module) Name() string
func (m *Module) Namespace() string
func (m *Module) Prefix() string
func (m *Module) YangVersion() string // "1" or "1.1"
func (m *Module) Revision() string // newest revision statement; empty if there is none
func (m *Module) Description() string // of the module itself, not of a submodule or revision; empty if there is none
func (m *Module) Conformance() Conformance

// ResolvePrefix uses the prefixes declared in the module's own file. Those of
// its submodules can differ and are not available. Nil if not declared.
func (m *Module) ResolvePrefix(prefix string) *Module

// A module's nodes come first, then those of each submodule. An import-only
// module has none.
func (m *Module) DataChildren() iter.Seq[Node]
func (m *Module) SchemaChildren() iter.Seq[Node]
func (m *Module) RPCs() iter.Seq[*RPC]
func (m *Module) Notifications() iter.Seq[*Notification]
func (m *Module) Typedefs() iter.Seq[*Typedef]
func (m *Module) Identities() iter.Seq[*Identity]
func (m *Module) Features() iter.Seq[*Feature]
func (m *Module) ExtensionDefs() iter.Seq[*ExtensionDef]
func (m *Module) Extensions() iter.Seq[*ExtensionInstance]

// Statements has the source of the module and then that of each submodule, as
// written. It is empty unless CompileOptions.RetainAST.
func (m *Module) Statements() iter.Seq[*RawStatement]
```

---

## 4. Sealed `Node` Hierarchy

```go
type NodeKind uint8

const (
	KindContainer NodeKind = iota + 1
	KindList
	KindLeaf
	KindLeafList
	KindChoice
	KindCase
	KindAnyData
	KindAnyXML
	KindRPC
	KindAction
	KindInput
	KindOutput
	KindNotification
)

type Status uint8

const (
	StatusCurrent Status = iota
	StatusDeprecated
	StatusObsolete
)

// Node is a sealed interface implemented only by the concrete node types below.
type Node interface {
	sealedNode()
	Kind() NodeKind
	Name() string
	Namespace() string
	Module() *Module
	Parent() Node // schema parent; nil at top level
	DataParent() Node      // nearest ancestor that is a data node; nil if there is none
	QualifiedName() string // RFC 7951 "<module>:<local>"
	DataPath() string      // canonical RFC 7951 minimal-prefix data path; empty for nodes outside the Data View of the schema, such as those in an RPC
	SchemaPath() string    // canonical RFC 7951 minimal-prefix schema path
	Description() string
	Reference() string
	Status() Status // as declared by the node itself, not its ancestors
	Config() bool // false for state data, and for RPCs, actions, notifications and all nodes in them
	Location() Location
	IfFeatures() iter.Seq[*IfFeatureExpr] // its own, then those of the uses and augment statements that added the node itself
	When() iter.Seq[*WhenExpr] // its own, then those of the uses and augment statements that added the node itself, innermost first
	Must() iter.Seq[*MustExpr] // its own, then those that a refine adds
	Extensions() iter.Seq[*ExtensionInstance] // its own, as deviations leave them, and those that a refine adds; see also Provenance
	DeviatedNotSupported() bool // also for the nodes inside one that is not supported; always false under PolicyStrict
	Provenance() Provenance
	Statement() *RawStatement // as written, before refines and deviations; nil unless CompileOptions.RetainAST, and for a node that is not written, such as an implicit case
}

// Provenance records how a node entered the tree. Zero fields mean not applicable.
type Provenance struct {
	Grouping         string     // innermost grouping that defines the node; not set by an augment inside uses
	GroupingModule   *Module    // module defining that grouping
	UsesChain        []Location // uses sites, innermost first
	AugmentingModule *Module    // module with the top-level augment that added the node or a node around it; always the node's own module
	Deviations       []AppliedDeviation // of the node itself, in the order in which they were applied
	Extensions       []ProvenanceExtension // of the grouping, uses and augment statements that added the node itself, innermost first
}

// ProvenanceExtension is an extension written in a statement that added a node.
type ProvenanceExtension struct {
	Source   ExtensionSource
	Instance *ExtensionInstance
}

type ExtensionSource uint8

const (
	ExtensionFromGrouping ExtensionSource = iota + 1
	ExtensionFromUses
	ExtensionFromAugment
)

type AppliedDeviation struct {
	Module   *Module
	Location Location
}

// BranchNode is implemented by Container, List, Choice, Case, Input, Output, Notification.
type BranchNode interface {
	Node
	DataChildren() iter.Seq[Node]
	DataChild(namespace, local string) Node
	DataChildrenByName(local string) []Node
	SchemaChildren() iter.Seq[Node]
	SchemaChild(namespace, local string) Node
	SchemaChildrenByName(local string) []Node
}

// Concrete node types. Each has the interface methods asserted here, plus the
// kind-specific methods below.
var (
	_ BranchNode = (*Container)(nil)
	_ BranchNode = (*List)(nil)
	_ BranchNode = (*Choice)(nil)
	_ BranchNode = (*Case)(nil)
	_ BranchNode = (*Input)(nil)
	_ BranchNode = (*Output)(nil)
	_ BranchNode = (*Notification)(nil)
	_ Node = (*Leaf)(nil)
	_ Node = (*LeafList)(nil)
	_ Node = (*AnyData)(nil)
	_ Node = (*AnyXML)(nil)
	_ Node = (*RPC)(nil)
	_ Node = (*Action)(nil)
)

type Container struct { /* unexported immutable fields */ }

func (c *Container) Presence() (meaning string, ok bool)
func (c *Container) Actions() iter.Seq[*Action]
func (c *Container) Notifications() iter.Seq[*Notification]

type List struct { /* unexported immutable fields */ }

func (l *List) Keys() iter.Seq[*Leaf] // in key-statement order; empty when keyless
func (l *List) Keyless() bool
func (l *List) Uniques() iter.Seq[*Unique]
func (l *List) MinElements() uint64
func (l *List) MaxElements() (n uint64, bounded bool)
func (l *List) OrderedByUser() bool
func (l *List) Actions() iter.Seq[*Action]
func (l *List) Notifications() iter.Seq[*Notification]

type Leaf struct { /* unexported immutable fields */ }

func (l *Leaf) Type() *Type
func (l *Leaf) Mandatory() bool // as declared, also for a key leaf
func (l *Leaf) Default() (value string, ok bool) // includes a default inherited from the typedef unless mandatory or a key
func (l *Leaf) Units() string // includes units inherited from the typedef
func (l *Leaf) IsKey() bool
func (l *Leaf) ReferencedBy() iter.Seq[Node] // *Leaf or *LeafList

type LeafList struct { /* unexported immutable fields */ }

func (ll *LeafList) Type() *Type
func (ll *LeafList) Defaults() iter.Seq[string] // includes a default inherited from the typedef in YANG 1.1 when min-elements is 0
func (ll *LeafList) Units() string // includes units inherited from the typedef
func (ll *LeafList) MinElements() uint64
func (ll *LeafList) MaxElements() (n uint64, bounded bool)
func (ll *LeafList) OrderedByUser() bool
func (ll *LeafList) ReferencedBy() iter.Seq[Node] // *Leaf or *LeafList

type Choice struct { /* unexported immutable fields */ }

func (c *Choice) Mandatory() bool
func (c *Choice) DefaultCase() *Case // nil if none
func (c *Choice) Cases() iter.Seq[*Case]

type Case struct { /* unexported immutable fields */ }

func (c *Case) Implicit() bool // true for a shorthand case

type AnyData struct { /* unexported immutable fields */ }

func (ad *AnyData) Mandatory() bool

type AnyXML struct { /* unexported immutable fields */ }

func (axml *AnyXML) Mandatory() bool

type RPC struct { /* unexported immutable fields */ }

func (rpc *RPC) Input() *Input // never nil
func (rpc *RPC) Output() *Output // never nil

type Action struct { /* unexported immutable fields */ }

func (a *Action) Input() *Input // never nil
func (a *Action) Output() *Output // never nil

// An Input or Output that is not written has no children and the location of its
// RPC or Action.
type Input struct { /* unexported immutable fields */ }

type Output struct { /* unexported immutable fields */ }

// The Data View of an Input, Output or Notification has its own data nodes, which
// are not part of the Data View of the schema.
type Notification struct { /* unexported immutable fields */ }

// Unique is one unique statement on a list.
type Unique struct { /* unexported immutable fields */ }

func (u *Unique) Raw() string
func (u *Unique) Leaves() iter.Seq[*Leaf]
```

---

## 5. Types, Identities, Leafrefs, Patterns, Expressions, and Extensions

```go
type BuiltinKind uint8

const (
	BuiltinBinary BuiltinKind = iota + 1
	BuiltinBits
	BuiltinBoolean
	BuiltinDecimal64
	BuiltinEmpty
	BuiltinEnumeration
	BuiltinIdentityRef
	BuiltinInstanceIdentifier
	BuiltinInt8
	BuiltinInt16
	BuiltinInt32
	BuiltinInt64
	BuiltinLeafRef
	BuiltinString
	BuiltinUint8
	BuiltinUint16
	BuiltinUint32
	BuiltinUint64
	BuiltinUnion
)

type Type struct { /* interned, immutable per-level type */ }

func (t *Type) BuiltinKind() BuiltinKind
func (t *Type) Typedef() *Typedef     // nil if directly written builtin
func (t *Type) DerivedFrom() *Type    // next level up; nil at builtin root
func (t *Type) Effective() *Type      // precomputed merged restrictions of all levels; for a leafref the Effective Type of its target
func (t *Type) Ranges() iter.Seq[Range]  // empty if unrestricted
func (t *Type) Lengths() iter.Seq[Range] // empty if unrestricted
func (t *Type) Patterns() iter.Seq[*Pattern] // in an Effective Type those of all levels
func (t *Type) Enums() iter.Seq[*EnumValue]
func (t *Type) Bits() iter.Seq[*BitValue]
func (t *Type) FractionDigits() uint8
func (t *Type) UnionMembers() iter.Seq[*Type]
func (t *Type) IdentityBases() iter.Seq[*Identity] // at the level that names identityref and in Effective
func (t *Type) Identities() iter.Seq[*Identity] // the valid values, at every level: all identities derived from every base, by module name, revision and name; computed by each call
func (t *Type) LeafrefPath() *LeafrefPath // at every level of a leafref type; nil for other types
func (t *Type) RequireInstance() bool
func (t *Type) Extensions() iter.Seq[*ExtensionInstance] // written at this level; in Effective those of the level that names the builtin type

type Typedef struct { /* unexported immutable fields */ }

func (td *Typedef) Name() string
func (td *Typedef) Module() *Module
func (td *Typedef) Type() *Type
func (td *Typedef) Default() (value string, ok bool) // includes a default inherited from its base typedef
func (td *Typedef) Units() string // includes units inherited from its base typedef
func (td *Typedef) Description() string
func (td *Typedef) Reference() string
func (td *Typedef) Status() Status
func (td *Typedef) Location() Location
func (td *Typedef) Extensions() iter.Seq[*ExtensionInstance]

type Feature struct { /* unexported immutable fields */ }

func (f *Feature) Name() string
func (f *Feature) Module() *Module
func (f *Feature) IfFeatures() iter.Seq[*IfFeatureExpr]
func (f *Feature) Description() string
func (f *Feature) Reference() string
func (f *Feature) Status() Status
func (f *Feature) Location() Location
func (f *Feature) Extensions() iter.Seq[*ExtensionInstance]

// Number is an exact integer or decimal64 bound: (-1 if Negative) * Value / 10^FractionDigits.
type Number struct {
	Negative       bool
	Value          uint64
	FractionDigits uint8 // 0 for integers and lengths
}

// Range is one inclusive interval; "min" and "max" are resolved to concrete bounds.
type Range struct {
	Min, Max Number
}

type EnumValue struct { /* unexported immutable fields */ }

func (e *EnumValue) Name() string
func (e *EnumValue) Value() int32
func (e *EnumValue) IfFeatures() iter.Seq[*IfFeatureExpr] // written at this level
func (e *EnumValue) Description() string
func (e *EnumValue) Reference() string
func (e *EnumValue) Status() Status

type BitValue struct { /* unexported immutable fields */ }

func (b *BitValue) Name() string
func (b *BitValue) Position() uint32
func (b *BitValue) IfFeatures() iter.Seq[*IfFeatureExpr] // written at this level
func (b *BitValue) Description() string
func (b *BitValue) Reference() string
func (b *BitValue) Status() Status

type Identity struct { /* unexported immutable fields */ }

func (id *Identity) Name() string
func (id *Identity) Module() *Module
func (id *Identity) Bases() iter.Seq[*Identity]

// IsDerivedFrom is transitive and false when id == base.
func (id *Identity) IsDerivedFrom(base *Identity) bool

// IsDerivedFromOrSelf is true when id == base or IsDerivedFrom(base).
func (id *Identity) IsDerivedFromOrSelf(base *Identity) bool
func (id *Identity) Description() string
func (id *Identity) Reference() string
func (id *Identity) Status() Status
func (id *Identity) Location() Location
func (id *Identity) IfFeatures() iter.Seq[*IfFeatureExpr]
func (id *Identity) Extensions() iter.Seq[*ExtensionInstance]

// LeafrefPath has a Target, and Namespaces for names without a prefix, only in the
// type of a node, not in that of a Typedef.
type LeafrefPath struct {
	Raw      string
	Absolute bool
	Steps    []LeafrefStep
	Target   Node // *Leaf or *LeafList; nil if unresolved, which is reported
}

type LeafrefStep struct {
	Parent     bool // true for ".."
	Namespace  string
	Prefix     string
	Local      string
	Predicates []LeafrefPredicate
}

type LeafrefPredicate struct {
	KeyNamespace string
	KeyLocal     string
	CurrentPath  []LeafrefStep
}

type Pattern struct {
	Raw          string         // as written
	RE2          string         // anchored translation; empty if not Active
	Regexp       *regexp.Regexp // RE2 compiled; nil if not Active
	InvertMatch  bool
	Active       bool // false if Raw cannot be used (CodePatternLenient)
	ErrorMessage string
	ErrorAppTag  string
}

// MatchString honours InvertMatch. It returns true if the pattern is not Active.
func (p *Pattern) MatchString(s string) bool

// Nodes share WhenExpr and MustExpr values, which must not be changed.
type WhenExpr struct {
	Raw  string
	Expr xpath.Expr
}

type MustExpr struct {
	Raw          string
	Expr         xpath.Expr
	ErrorMessage string
	ErrorAppTag  string
	Extensions   []*ExtensionInstance
}

// IfFeatureExpr is shared by equal conditions, so its fields must not be changed.
type IfFeatureExpr struct {
	Raw  string
	Expr FeatureExpr // FeatureRef, FeatureNot, FeatureAnd, FeatureOr
}

// FeatureExpr is a closed interface over the if-feature boolean AST.
type FeatureExpr interface{ sealedFeatureExpr() }

type FeatureRef struct {
	Module string // resolved module name; under Tolerant the module can lack the feature
	Name   string
}
type FeatureNot struct{ Operand FeatureExpr }
type FeatureAnd struct{ Left, Right FeatureExpr }
type FeatureOr struct{ Left, Right FeatureExpr }

// RawStatement is a parsed statement as written, without semantic resolution.
type RawStatement struct {
	Prefix        string // empty for a core YANG statement
	Keyword       string
	Argument      string
	HasArgument   bool
	Substatements []RawStatement
	Location      Location
}

type ExtensionDef struct {
	Name        string
	Module      *Module
	Argument    string // empty if no argument substatement
	YinElement  bool
	Description string
	Reference   string
	Status      Status
	Location    Location
}

type ExtensionInstance struct {
	Name          string        // as written, with its prefix
	Def           *ExtensionDef // nil for a tolerated CodeUnknownExtension
	Argument      string
	HasArgument   bool
	Substatements []RawStatement
	Location      Location
}
```

---

## 6. XPath AST (`package xpath`)

```go
package xpath

type QName struct {
	Namespace string // empty for a function or variable without a prefix, and for *
	Prefix    string // empty when unprefixed
	Local     string // * in a test for any name
}

// Expr is a closed interface for immutable XPath 1.0 AST nodes. The pointers to
// the types below implement it.
type Expr interface{ sealedExpr() }

type BinaryExpr struct { Op string; Left, Right Expr }
type UnaryExpr  struct { Op string; Operand Expr }
type FuncCall   struct { Name QName; Args []Expr }
type Literal    struct { Value string }
type Number     struct { Value float64 }
type VarRef     struct { Name QName }

// PathExpr starts at the nodes of Start if that is not nil, as in
// current()/../a, at the root if Absolute, and else at the context node.
type PathExpr struct { Start Expr; Absolute bool; Steps []Step }

// Step has no abbreviations: // becomes the step descendant-or-self::node().
type Step struct {
	Axis       string
	Test       NodeTest
	Name       QName  // for TestName only
	Target     string // of TestProcessingInstruction, or empty
	Predicates []Predicate
}

type NodeTest uint8

const (
	TestName NodeTest = iota // a, p:a, * or p:*
	TestNode                 // node()
	TestText
	TestComment
	TestProcessingInstruction
)

type Predicate struct { Expr Expr }

// FilterExpr has predicates on an expression that is not a path or that is in
// parentheses, as in (a | b)[1].
type FilterExpr struct { Expr Expr; Predicates []Predicate }
```
