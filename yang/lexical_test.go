package yang_test

import (
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

const header11 = "module m {\n yang-version 1.1;\n namespace \"urn:m\";\n prefix m;\n"

// descriptionOf compiles a container whose description is written as arg and
// returns the resulting string. The argument starts in column 17.
func descriptionOf(t *testing.T, version, arg string) string {
	t.Helper()
	text := "module m {\n yang-version " + version + ";\n namespace \"urn:m\";\n prefix m;\n container c {\n" +
		"    description " + arg + ";\n }\n}\n"
	return mustFind(t, mustCompile(t, yang.PolicyStrict, text), "/m:c").Description()
}

func TestStringArguments(t *testing.T) {
	const indent = "                 " // up to and including the opening quote
	for _, tt := range []struct{ name, arg, want string }{
		{"unquoted", `a:b/c\n*+`, `a:b/c\n*+`},
		{"double-quoted", `"a b"`, "a b"},
		{"single-quoted", `'a "b" \n'`, `a "b" \n`},
		{"empty", `""`, ""},
		{"escapes", `"a\n\tb\"c\\d"`, "a\n\tb\"c\\d"},
		{"comment markers in quotes", `"/* a */ // b"`, "/* a */ // b"},
		{"concatenated", `"a" + 'b' + "c"`, "abc"},
		{"concatenated without spaces", `"a"+'b'`, "ab"},
		{"concatenated across comments", "\"a\" // why\n + /* and */\n 'b'", "ab"},

		{"indentation stripped", "\"a\n" + indent + "b\"", "a\nb"},
		{"deeper indentation kept", "\"a\n" + indent + "  b\"", "a\n  b"},
		{"shallow indentation stripped", "\"a\n  b\"", "a\nb"},
		{"tab counts as eight columns", "\"a\n\t\t b\"", "a\nb"},
		{"tab beyond the quote becomes spaces", "\"a\n\t\t\tb\"", "a\n       b"},
		{"tab after the indentation kept", "\"a\n" + indent + "\tb\"", "a\n\tb"},
		{"trailing whitespace stripped", "\"a \t \n" + indent + "b \"", "a\nb "},
		{"blank lines kept", "\"a\n\n" + indent + "    \n" + indent + "b\"", "a\n\n\nb"},
		{"CRLF kept", "\"a \r\n" + indent + "b\"", "a\r\nb"},
		{"trimming precedes escapes", "\"a\\t\n" + indent + "b\\n  c\"", "a\t\nb\n  c"},
		{"trimming uses each string's own quote", "\"a\"\n + \"b\n    c\"", "ab\nc"},
		{"single quotes keep whitespace", "'a \n   b'", "a \n   b"},
	} {
		for _, version := range []string{"1", "1.1"} {
			t.Run(tt.name+"/"+version, func(t *testing.T) {
				if got := descriptionOf(t, version, tt.arg); got != tt.want {
					t.Errorf("Description() = %q, want %q", got, tt.want)
				}
			})
		}
	}
}

func TestTabsBeforeTheOpeningQuote(t *testing.T) {
	text := header + "\tcontainer c {\n\t\tdescription \"a\n\t\t             b\n\t\t\t\tc\";\n\t}\n}\n"
	got := mustFind(t, mustCompile(t, yang.PolicyStrict, text), "/m:c").Description()
	if want := "a\nb\n   c"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
}

func TestLexicalRulesPerVersion(t *testing.T) {
	const both = "both"
	tests := []struct {
		name         string
		body         string
		rejectedBy   string // "1.1" or both
		line, column int
	}{
		{"unknown escape", ` description "a\qb";`, "1.1", 5, 16},
		{"escape before a line break", " description \"a\\\n\";", "1.1", 5, 16},
		{"double quote inside unquoted string", ` description a"b;`, "1.1", 5, 15},
		{"single quote inside unquoted string", ` description it's;`, "1.1", 5, 16},
		{"control character", " description \"a\x01\";", "1.1", 5, 16},
		{"control character in a comment", " // \x01", "1.1", 5, 5},
		{"noncharacter", " description \"\uFDD0\";", "1.1", 5, 15},
		{"plane-final noncharacter", " description \"\U0001FFFE\";", "1.1", 5, 15},
		{"bare carriage return between tokens", " description\r\"a\";", "1.1", 5, 13},
		{"bare carriage return in a comment", " // a\rb", "1.1", 5, 6},
		{"quote directly after a keyword", ` description"a";`, both, 5, 13},
		{"text directly after a string", ` description "a"b;`, both, 5, 17},
		{"concatenated unquoted string", ` description a + b;`, both, 5, 16},
		{"single quote inside single-quoted string", ` description 'a\'b';`, both, 5, 18},
	}
	for _, tt := range tests {
		for version, rejected := range map[string]bool{"1": tt.rejectedBy == both, "1.1": true} {
			for modeName, mode := range policyModes {
				t.Run(tt.name+"/"+version+"/"+modeName, func(t *testing.T) {
					text := strings.Replace(header11, "1.1", version, 1) + tt.body + "\n}\n"
					schema, diags := compileText(t, mode, text)
					if !rejected {
						for _, d := range diags {
							if d.Code != yang.CodeYang10UnknownStringEscape {
								t.Errorf("unexpected diagnostic %+v", d)
							}
						}
						return
					}
					if schema != nil || len(diags) != 1 {
						t.Fatalf("Compile() = %v, %+v; want one error", schema, diags)
					}
					d := diags[0]
					if d.Code != yang.CodeSyntaxError || d.Severity != yang.SeverityError ||
						d.Location.Line != tt.line || d.Location.Column != tt.column {
						t.Errorf("diagnostic = %+v, want a SyntaxError at %d:%d", d, tt.line, tt.column)
					}
				})
			}
		}
	}
}

func TestCommentsSeparateTokens(t *testing.T) {
	for _, body := range []string{
		"container/* a */c/* b */{ leaf/**/a//c\n{ type string/* d */; } }",
		"container c { leaf a { type string; }// a\n}// b\n/* c */",
		"container c/* a *//* b */ // c\n { leaf a { type string; } }",
	} {
		for _, version := range []string{"1", "1.1"} {
			schema := mustCompile(t, yang.PolicyStrict, moduleText(version, body))
			mustFind(t, schema, "/m:c/a")
		}
	}
}

// An unquoted string that a comment marker cuts short is reported at the marker.
func TestCommentMarkerInUnquotedString(t *testing.T) {
	for body, want := range map[string]string{
		"description http://example.com;":            "syntax_error description 2:18",
		"description a/* b */c;":                     "syntax_error description 2:14",
		"description a*/b;":                          "syntax_error description 2:14",
		"description a/* b;":                         "syntax_error  2:14",
		"container c { description \"a\"/* b */c; }": "syntax_error description 2:37",
	} {
		for _, version := range []string{"1", "1.1"} {
			_, diags := compileText(t, yang.PolicyStrict, moduleText(version, body))
			if len(diags) != 1 || finding(diags[0]) != want {
				t.Errorf("%s: diagnostics = %+v, want %s", body, diags, want)
			}
		}
	}
}

func TestLegalCharacters(t *testing.T) {
	for _, body := range []string{
		" description \"tab\t, bare\rreturn, \u007f, \uFFFD and \U0010FFFD\";\r\n",
		" description 'line\r\nbreak'; /* block\r\ncomment */ // line\r\n",
		" /* it's \"quoted\" /* // */ description '/* no comment */ // none';\n",
	} {
		mustCompile(t, yang.PolicyStrict, header11+body+"}\n")
	}
}

// The version applies to the whole file, including text before the statement.
func TestVersionStatementAfterItsEffect(t *testing.T) {
	text := "module m {\n namespace \"urn:m\";\n prefix m;\n /* \x01 */\n yang-version 1.1;\n}\n"
	_, diags := compileText(t, yang.PolicyStrict, text)
	if len(diags) == 0 || diags[0].Code != yang.CodeSyntaxError || diags[0].Location.Line != 4 {
		t.Errorf("diagnostics = %+v, want a SyntaxError on line 4", diags)
	}
}

func TestYang10UnknownStringEscape(t *testing.T) {
	text := header + " description \"a\\q\\. b\\\\ c\\n\";\n container c;\n}\n"
	for name, want := range map[string]struct {
		severity yang.Severity
		schema   bool
	}{
		"Strict":   {yang.SeverityError, false},
		"Tolerant": {yang.SeverityWarning, true},
	} {
		t.Run(name, func(t *testing.T) {
			schema, diags := compileText(t, policyModes[name], text)
			if (schema != nil) != want.schema {
				t.Errorf("schema = %v, want one: %v", schema, want.schema)
			}
			if len(diags) != 2 {
				t.Fatalf("diagnostics = %+v, want one per unknown escape", diags)
			}
			for i, column := range []int{16, 18} {
				d := diags[i]
				if d.Code != yang.CodeYang10UnknownStringEscape || d.Severity != want.severity || d.Statement != "description" {
					t.Errorf("diagnostic = %+v, want CodeYang10UnknownStringEscape with severity %v", d, want.severity)
				}
				if loc := d.Location; loc.Line != 4 || loc.Column != column || loc.ByteEnd-loc.ByteStart != 2 {
					t.Errorf("location = %+v, want two bytes at 4:%d", loc, column)
				}
			}
		})
	}
}

func TestUnknownEscapeKeepsBackslash(t *testing.T) {
	schema, _ := compileText(t, yang.PolicyTolerant, header+" container c { description \"a\\.b\\ \n c\"; }\n}\n")
	if schema == nil {
		t.Fatal("Compile() returned no schema")
	}
	if got, want := mustFind(t, schema, "/m:c").Description(), "a\\.b\\\nc"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
}

func TestQuotesInUnquotedYang10String(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, header+" container c { description it's\"; }\n}\n")
	if got, want := mustFind(t, schema, "/m:c").Description(), `it's"`; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
}
