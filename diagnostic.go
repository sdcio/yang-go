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
	CodeSyntaxError DiagnosticCode = iota + 1
	CodeUnreadableFile
	CodeUnknownType
	CodeDuplicateChildName
)

func (c DiagnosticCode) String() string {
	switch c {
	case CodeSyntaxError:
		return "syntax_error"
	case CodeUnreadableFile:
		return "unreadable_file"
	case CodeUnknownType:
		return "unknown_type"
	case CodeDuplicateChildName:
		return "duplicate_child_name"
	}
	return "unknown_code_" + strconv.Itoa(int(c))
}

// Location is a position in a source file. Line and Column are zero when a
// finding concerns the file as a whole. The byte span covers the token that
// starts at Line and Column.
type Location struct {
	File      string
	Module    string // empty when the module name is not known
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
	Related   []Location // other positions that explain the finding
}

func errorAt(code DiagnosticCode, loc Location, statement, message string) Diagnostic {
	return Diagnostic{
		Severity:  SeverityError,
		Code:      code,
		Message:   message,
		Location:  loc,
		Statement: statement,
	}
}

func syntaxDiagnostic(err syntax.Error) Diagnostic {
	d := errorAt(CodeSyntaxError, Location(err.Pos), err.Keyword, err.Message)
	for _, pos := range err.Related {
		d.Related = append(d.Related, Location(pos))
	}
	return d
}
