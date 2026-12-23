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

package yang

import (
	"strconv"

	"github.com/sdcio/yang-go/internal/syntax"
)

// Severity ranks a Diagnostic. Only SeverityError prevents a schema.
type Severity uint8

const (
	SeverityInfo Severity = iota
	SeverityWarning
	SeverityError
)

// DiagnosticCode identifies the kind of finding. Its String form is stable;
// the numeric value may change between releases.
type DiagnosticCode uint16

const (
	// Errors under PolicyStrict, warnings under PolicyTolerant.
	CodeDuplicateImplementedRevision DiagnosticCode = iota + 1 // the newest revision is kept
	CodeSubmoduleCircularInclude                               // YANG 1.0 only; each submodule is still compiled once
	CodeUnappliedAugment                                       // an augment whose target does not exist; its nodes are left out
	CodeAugmentMandatoryCrossModule                            // an augment that adds mandatory nodes to another module; they are kept
	CodeOrphanSubmodule                                        // a submodule that its module does not include; it is skipped
	CodeTypedefInUnincludedSubmodule                           // YANG 1.0 only; the typedef is used
	CodePatternLenient                                         // a pattern that is corrected, read with ^ and $ as anchors or, if nothing helps, not applied
	CodeDuplicateModuleNamespace                               // all modules are compiled
	CodeEmptyList                                              // a list without data nodes
	CodeEmptyAugment                                           // an augment that adds no nodes
	CodeEmptyInputOutput                                       // an input or output without data nodes
	CodeRefineWithoutBlock                                     // YANG 1.1 only: a refine without braces
	CodeMisplacedDeviateSubstatement                           // a substatement of deviate that its kind of deviation does not take
	CodeUnknownExtension                                       // an extension that its module does not define or that a YANG 1.0 file cannot use; it has no definition
	CodeXPathNonStandardFunction                               // a function that neither XPath 1.0 nor YANG 1.1 has
	CodeXPathFunctionArity                                     // a function with the wrong number of arguments
	CodeUnresolvedLeafref                                      // a leafref path that leads to no leaf or leaf-list; the leaf has no target
	CodeLeafrefDerefInPath                                     // a leafref path that calls deref(); it is not followed
	CodeLeafrefToStateData                                     // a leafref in configuration that refers to state data; it keeps its target
	CodeIncludeRevisionMismatch                                // an include of a submodule revision that the set does not have; another revision is used
	CodeIfFeatureWhitespace                                    // whitespace before or after an if-feature expression; it has no effect
	CodeDeviateDeleteMismatch                                  // a deviate delete of the only default or units of a node, with another argument; it is deleted
	CodeUnappliedDeviation                                     // a deviation of a node that does not exist, under PolicyStrict only if its module is never implemented; it has no effect
	CodeDefaultViolatesRestriction                             // a default outside the range, length or pattern of its type; it is kept

	// Warnings under PolicyTolerant. PolicyStrict never reports them: it has another
	// code for the same fault, or none.
	CodeDeviateNotSupportedRetained // a node that is not supported and kept
	CodeFaultInUnusedGrouping       // an error in a grouping from which nothing in the schema comes
	CodeDefaultWhitespace           // a default that is valid only without the whitespace around it, which is removed
	CodeImportRevisionMismatch      // an import of a module revision that is not there; another revision is used
	CodeIfFeatureUndefined          // an if-feature with a feature that is not defined; the feature is never enabled

	// Always warnings.
	CodeXPathFunctionRequiresYang11  // a function of YANG 1.1 in a YANG 1.0 file
	CodeYang10UnknownStringEscape    // YANG 1.0 only; the backslash stands for itself
	CodeRangePlusSign                // a range boundary such as +5, which means the same as 5
	CodeByteOrderMark                // a file that starts with a byte order mark, which is skipped
	CodeMinElementsAboveMax          // a list or leaf-list that no number of entries satisfies
	CodeRequireInstanceOnDerivedType // a require-instance that restricts a typedef; it is applied

	// Always informational.
	CodeCanonicalStatementOrder
	CodeRevisionStatementOrder
	CodeKeyLeafHasDefault     // a default written for a list key, where it has no effect
	CodeXPathUnprefixedAtRoot // a name without a prefix where the context node is the root, which has no namespace

	// Always errors.
	CodeSyntaxError   // any violation of the YANG syntax or of a statement's rules without its own code
	CodeMissingImport // an imported module or included submodule that the set does not have
	CodeUnreadableFile
	CodeUnknownType
	CodeUnknownGrouping
	CodeUnknownIdentity // a base that does not exist or that a YANG 1.0 file cannot use
	CodeDuplicateChildName
	CodeUnknownChildName       // a key, unique path, default case, refine or, only under PolicyStrict, deviation that names a node that does not exist
	CodeIdentityCycle          // an identity that is derived from itself
	CodeUnknownFeature         // an if-feature with a feature that a YANG 1.0 file cannot use or, only under PolicyStrict, that is not defined
	CodeFeatureCycle           // a feature that depends on itself
	CodeLeafrefCycle           // a leafref that refers to itself, directly or through others
	CodeInvalidDefault         // a default that is no value of its type, whatever the restrictions
	CodeInvalidRequireInstance // a require-instance in a type that refers to no instance
)

func (c DiagnosticCode) String() string {
	switch c {
	case CodeDuplicateImplementedRevision:
		return "duplicate_implemented_revision"
	case CodeSubmoduleCircularInclude:
		return "submodule_circular_include"
	case CodeUnappliedAugment:
		return "unapplied_augment"
	case CodeAugmentMandatoryCrossModule:
		return "augment_mandatory_cross_module"
	case CodeOrphanSubmodule:
		return "orphan_submodule"
	case CodeTypedefInUnincludedSubmodule:
		return "typedef_in_unincluded_submodule"
	case CodePatternLenient:
		return "pattern_lenient"
	case CodeDuplicateModuleNamespace:
		return "duplicate_module_namespace"
	case CodeIncludeRevisionMismatch:
		return "include_revision_mismatch"
	case CodeUnappliedDeviation:
		return "unapplied_deviation"
	case CodeDeviateDeleteMismatch:
		return "deviate_delete_mismatch"
	case CodeIfFeatureWhitespace:
		return "if_feature_whitespace"
	case CodeMissingImport:
		return "missing_import"
	case CodeYang10UnknownStringEscape:
		return "yang10_unknown_string_escape"
	case CodeEmptyList:
		return "empty_list"
	case CodeEmptyAugment:
		return "empty_augment"
	case CodeEmptyInputOutput:
		return "empty_input_output"
	case CodeRefineWithoutBlock:
		return "refine_without_block"
	case CodeMisplacedDeviateSubstatement:
		return "misplaced_deviate_substatement"
	case CodeUnknownExtension:
		return "unknown_extension"
	case CodeDeviateNotSupportedRetained:
		return "deviate_not_supported_retained"
	case CodeFaultInUnusedGrouping:
		return "fault_in_unused_grouping"
	case CodeDefaultWhitespace:
		return "default_whitespace"
	case CodeImportRevisionMismatch:
		return "import_revision_mismatch"
	case CodeIfFeatureUndefined:
		return "if_feature_undefined"
	case CodeXPathNonStandardFunction:
		return "xpath_non_standard_function"
	case CodeXPathFunctionArity:
		return "xpath_function_arity"
	case CodeXPathFunctionRequiresYang11:
		return "xpath_function_requires_yang11"
	case CodeXPathUnprefixedAtRoot:
		return "xpath_unprefixed_at_root"
	case CodeRangePlusSign:
		return "range_plus_sign"
	case CodeByteOrderMark:
		return "byte_order_mark"
	case CodeCanonicalStatementOrder:
		return "canonical_statement_order"
	case CodeRevisionStatementOrder:
		return "revision_statement_order"
	case CodeSyntaxError:
		return "syntax_error"
	case CodeUnreadableFile:
		return "unreadable_file"
	case CodeUnknownType:
		return "unknown_type"
	case CodeUnknownGrouping:
		return "unknown_grouping"
	case CodeUnknownIdentity:
		return "unknown_identity"
	case CodeDuplicateChildName:
		return "duplicate_child_name"
	case CodeUnknownChildName:
		return "unknown_child_name"
	case CodeIdentityCycle:
		return "identity_cycle"
	case CodeUnknownFeature:
		return "unknown_feature"
	case CodeFeatureCycle:
		return "feature_cycle"
	case CodeUnresolvedLeafref:
		return "unresolved_leafref"
	case CodeLeafrefDerefInPath:
		return "leafref_deref_in_path"
	case CodeLeafrefCycle:
		return "leafref_cycle"
	case CodeLeafrefToStateData:
		return "leafref_to_state_data"
	case CodeRequireInstanceOnDerivedType:
		return "require_instance_on_derived_type"
	case CodeDefaultViolatesRestriction:
		return "default_violates_restriction"
	case CodeMinElementsAboveMax:
		return "min_elements_above_max"
	case CodeKeyLeafHasDefault:
		return "key_leaf_has_default"
	case CodeInvalidDefault:
		return "invalid_default"
	case CodeInvalidRequireInstance:
		return "invalid_require_instance"
	}
	return "unknown_code_" + strconv.Itoa(int(c))
}

func (c DiagnosticCode) severity(mode PolicyMode) Severity {
	switch c {
	case CodeDuplicateImplementedRevision, CodeSubmoduleCircularInclude, CodeUnappliedAugment, CodeAugmentMandatoryCrossModule, CodeOrphanSubmodule,
		CodeTypedefInUnincludedSubmodule, CodePatternLenient, CodeDuplicateModuleNamespace, CodeEmptyList, CodeEmptyAugment, CodeEmptyInputOutput,
		CodeRefineWithoutBlock, CodeMisplacedDeviateSubstatement, CodeUnknownExtension, CodeXPathNonStandardFunction, CodeXPathFunctionArity,
		CodeUnresolvedLeafref, CodeLeafrefDerefInPath, CodeLeafrefToStateData, CodeDefaultViolatesRestriction,
		CodeIncludeRevisionMismatch, CodeIfFeatureWhitespace, CodeDeviateDeleteMismatch, CodeUnappliedDeviation:
		if mode == PolicyTolerant {
			return SeverityWarning
		}
	case CodeDeviateNotSupportedRetained, CodeFaultInUnusedGrouping, CodeDefaultWhitespace, CodeImportRevisionMismatch,
		CodeIfFeatureUndefined:
		return SeverityWarning
	case CodeXPathFunctionRequiresYang11, CodeYang10UnknownStringEscape, CodeRangePlusSign, CodeByteOrderMark,
		CodeMinElementsAboveMax, CodeRequireInstanceOnDerivedType:
		return SeverityWarning
	case CodeCanonicalStatementOrder, CodeRevisionStatementOrder, CodeKeyLeafHasDefault, CodeXPathUnprefixedAtRoot:
		return SeverityInfo
	}
	return SeverityError
}

// severity applies the overrides, except to a code that not even PolicyTolerant
// accepts: there is no recovery from it.
func (p CompilePolicy) severity(code DiagnosticCode) Severity {
	if code.severity(PolicyTolerant) != SeverityError {
		switch p.Overrides[code] {
		case RuleForceError:
			return SeverityError
		case RuleForceWarning:
			return SeverityWarning
		case RuleForceInfo:
			return SeverityInfo
		}
	}
	return code.severity(p.Mode)
}

// Location is a position in a source file. Line and Column are zero when a
// finding concerns the file as a whole. The byte span covers the token that
// starts at Line and Column.
type Location struct {
	File      string
	Module    string // for a submodule the module it belongs to; empty when not known
	Line      int    // 1-based
	Column    int    // 1-based Unicode code points
	ByteStart int    // -1 if unavailable
	ByteEnd   int    // exclusive; -1 if unavailable
}

// Diagnostic is one structured finding of a compilation.
type Diagnostic struct {
	Severity  Severity
	Code      DiagnosticCode
	Message   string
	Location  Location
	Statement string     // keyword of the statement concerned, if known
	Path      string     // schema path of the node that the finding is about; empty if it is not about a node
	UsesChain []Location // uses statements that led to a finding inside a grouping, innermost first
	Related   []Location // other positions that explain the finding
}

// diagnosticAt returns a diagnostic whose severity is set when it is reported.
func diagnosticAt(code DiagnosticCode, loc Location, statement, message string) Diagnostic {
	return Diagnostic{
		Code:      code,
		Message:   message,
		Location:  loc,
		Statement: statement,
	}
}

// about names n, which can be nil, as the node that d is about. The nodes of an
// unused grouping have no path.
func (c *compiler) about(n Node, d Diagnostic) Diagnostic {
	if n != nil && !c.unused {
		d.Path = n.SchemaPath()
	}
	return d
}

var ruleCodes = map[syntax.Rule]DiagnosticCode{
	syntax.RuleGrammar:          CodeSyntaxError,
	syntax.RuleEscape:           CodeYang10UnknownStringEscape,
	syntax.RuleCanonicalOrder:   CodeCanonicalStatementOrder,
	syntax.RuleRevisionOrder:    CodeRevisionStatementOrder,
	syntax.RuleEmptyList:        CodeEmptyList,
	syntax.RuleEmptyAugment:     CodeEmptyAugment,
	syntax.RuleEmptyInputOutput: CodeEmptyInputOutput,
	syntax.RuleRefineBlock:      CodeRefineWithoutBlock,
	syntax.RuleDeviate:          CodeMisplacedDeviateSubstatement,
	syntax.RulePlusSign:         CodeRangePlusSign,
	syntax.RuleByteOrderMark:    CodeByteOrderMark,
	syntax.RuleFeatureSpace:     CodeIfFeatureWhitespace,
}

func findingDiagnostic(f syntax.Finding) Diagnostic {
	d := diagnosticAt(ruleCodes[f.Rule], Location(f.Pos), f.Keyword, f.Message)
	for _, pos := range f.Related {
		d.Related = append(d.Related, Location(pos))
	}
	return d
}
