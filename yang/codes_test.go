package yang_test

import (
	"go/importer"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// Every code has a name and a fixture that TestOverrideChangesSeverity compiles
// under both policies.
func TestEveryCodeHasFixture(t *testing.T) {
	pkg, err := importer.ForCompiler(token.NewFileSet(), "source", nil).Import("github.com/sdcio/yang-go/yang")
	if err != nil {
		t.Fatal(err)
	}
	codes := 0
	texts := map[string]yang.DiagnosticCode{}
	for _, name := range pkg.Scope().Names() {
		if constant, ok := pkg.Scope().Lookup(name).(*types.Const); !ok || !strings.HasPrefix(constant.Name(), "Code") {
			continue
		}
		codes++
	}
	// The codes are numbered from 1 without a gap.
	for code := yang.DiagnosticCode(1); int(code) <= codes; code++ {
		text := code.String()
		if strings.HasPrefix(text, "unknown_code") {
			t.Errorf("code %d has no name", code)
		}
		if other, taken := texts[text]; taken {
			t.Errorf("codes %d and %d are both called %s", other, code, text)
		}
		texts[text] = code
		if codeFixtures[code] == nil {
			t.Errorf("%s has no fixture", text)
		}
	}
	if len(codeFixtures) != codes {
		t.Errorf("%d fixtures for %d codes", len(codeFixtures), codes)
	}
}
