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

package yang_test

import (
	"slices"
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
	for name, mode := range policyModes {
		t.Run(name, func(t *testing.T) {
			schema, diags := compileText(t, mode, text)
			if schema == nil || len(diags) != 2 {
				t.Fatalf("Compile() = %v, %+v; want a schema and one diagnostic per unknown escape", schema, diags)
			}
			for i, column := range []int{16, 18} {
				d := diags[i]
				if d.Code != yang.CodeYang10UnknownStringEscape || d.Severity != yang.SeverityWarning || d.Statement != "description" {
					t.Errorf("diagnostic = %+v, want CodeYang10UnknownStringEscape as a warning", d)
				}
				if loc := d.Location; loc.Line != 4 || loc.Column != column || loc.ByteEnd-loc.ByteStart != 2 {
					t.Errorf("location = %+v, want two bytes at 4:%d", loc, column)
				}
			}
		})
	}
}

func TestUnknownEscapeKeepsBackslash(t *testing.T) {
	for name, mode := range policyModes {
		schema, diags := compileText(t, mode, header+" container c { description \"a\\.b\\ \n c\"; }\n}\n")
		if schema == nil {
			t.Fatalf("%s: Compile() returned no schema: %+v", name, diags)
		}
		if got, want := mustFind(t, schema, "/m:c").Description(), "a\\.b\\\nc"; got != want {
			t.Errorf("%s: Description() = %q, want %q", name, got, want)
		}
	}
}

func TestQuotesInUnquotedYang10String(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, header+" container c { description it's\"; }\n}\n")
	if got, want := mustFind(t, schema, "/m:c").Description(), `it's"`; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
}

const byteOrderMark = "\uFEFF"

func TestByteOrderMark(t *testing.T) {
	for _, version := range bothVersions {
		for modeName, mode := range policyModes {
			t.Run(version+"/"+modeName, func(t *testing.T) {
				schema, diags := compileText(t, mode, byteOrderMark+moduleText(version, `container c { leaf a { type string; } }`))
				if schema == nil || len(diags) != 1 {
					t.Fatalf("Compile() = %v, %+v; want a schema and one diagnostic", schema, diags)
				}
				if d := diags[0]; d.Code != yang.CodeByteOrderMark || d.Severity != yang.SeverityWarning {
					t.Errorf("diagnostic = %+v, want CodeByteOrderMark as a warning", d)
				}
				want := yang.Location{File: "test.yang", Module: "m", Line: 1, Column: 1, ByteStart: 0, ByteEnd: 3}
				if got := diags[0].Location; got != want {
					t.Errorf("location = %+v, want %+v", got, want)
				}
				if got := schema.Module("m").Name(); got != "m" {
					t.Errorf("the module is %q", got)
				}
				mustFind(t, schema, "/m:c/a")
			})
		}
	}
}

// The mark takes three bytes and no column.
func TestPositionsAfterByteOrderMark(t *testing.T) {
	for name, tt := range map[string]struct {
		text  string
		want  string
		token string
	}{
		"first line":    {`module m { namespace "urn:m"; prefix m; container é; }`, "syntax_error container 1:51", "é"},
		"later line":    {header + " leaf a { type strin; }\n}\n", "unknown_type type 4:16", "strin"},
		"first token":   {`; module m { }`, "syntax_error  1:1", ";"},
		"end of file":   {``, "syntax_error  1:1", ""},
		"invalid UTF-8": {"module m\xff { }", "syntax_error  1:9", "\xff"},
		"second mark":   {byteOrderMark + `module m { }`, "syntax_error  1:1", byteOrderMark + "module"},
	} {
		for modeName, mode := range policyModes {
			t.Run(name+"/"+modeName, func(t *testing.T) {
				text := byteOrderMark + tt.text
				schema, diags := compileText(t, mode, text)
				if schema != nil || len(diags) != 2 || finding(diags[0]) != "byte_order_mark  1:1" || finding(diags[1]) != tt.want {
					t.Fatalf("Compile() = %v, %+v; want one for the mark and %s", schema, diags, tt.want)
				}
				if loc := diags[1].Location; text[loc.ByteStart:loc.ByteEnd] != tt.token {
					t.Errorf("byte span covers %q, want %q", text[loc.ByteStart:loc.ByteEnd], tt.token)
				}
			})
		}
	}
}

func TestByteOrderMarkDoesNotIndent(t *testing.T) {
	text := `module m { namespace "urn:m"; prefix m; container c { description "a` + "\n" + strings.Repeat(" ", 68) + `b"; } }`
	for _, prefix := range []string{"", byteOrderMark} {
		schema, diags := compileText(t, yang.PolicyStrict, prefix+text)
		if schema == nil {
			t.Fatalf("diagnostics = %+v, want a schema", diags)
		}
		if got, want := mustFind(t, schema, "/m:c").Description(), "a\n b"; got != want {
			t.Errorf("Description() = %q, want %q", got, want)
		}
	}
}

// Elsewhere the mark is an ordinary character.
func TestByteOrderMarkInsideFile(t *testing.T) {
	for _, version := range bothVersions {
		for _, mode := range policyModes {
			schema := mustCompile(t, mode, moduleText(version, `container c { description "`+byteOrderMark+`a"; }`))
			if got := mustFind(t, schema, "/m:c").Description(); got != byteOrderMark+"a" {
				t.Errorf("Description() = %q, want the mark kept", got)
			}
			schema, diags := compileText(t, mode, moduleText(version, byteOrderMark+`container c;`))
			if schema != nil || len(diags) != 1 || finding(diags[0]) != "syntax_error module 2:1" {
				t.Errorf("before a keyword: diagnostics = %+v, want one SyntaxError at 2:1", diags)
			}
		}
	}
}

func TestByteOrderMarkInSubmodule(t *testing.T) {
	for _, path := range []string{"s.yang", "other-name.yang"} {
		set := newSet().
			implement("m.yang", module("m", "1.1", `include s;`)).
			unlisted(path, byteOrderMark+submodule("s", "1.1", `leaf a { type string; }`))
		discovered, err := yang.DiscoverSchemaSet(set.files, yang.ConformanceImplemented)
		if err != nil || !slices.Equal(discovered.Modules, set.inputs) {
			t.Errorf("%s: DiscoverSchemaSet() = %v, %v; want only m.yang", path, discovered.Modules, err)
		}
		for modeName, mode := range policyModes {
			schema, diags := set.compile(mode)
			if schema == nil || len(diags) != 1 || located(diags[0]) != path+" byte_order_mark  1:1" || diags[0].Location.Module != "m" {
				t.Fatalf("%s/%s: diagnostics = %+v, want one for the mark", path, modeName, diags)
			}
			mustFind(t, schema, "/m:a")
		}
	}
}
