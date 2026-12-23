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

package grammar

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sdcio/yang-go/internal/syntax"
)

// argument is the syntax of a statement argument.
type argument struct {
	name  string
	valid func(syntax.Version, string) bool
}

const (
	space   = `[ \t\r\n]`
	blank   = `[ \t]*`
	name    = `[A-Za-z_][A-Za-z0-9_.-]*`
	nameRef = `(?:` + name + `:)?` + name

	absoluteID   = `(?:/` + nameRef + `)+`
	descendantID = nameRef + `(?:` + absoluteID + `)?`

	natural = `(?:0|[1-9][0-9]*)`
	bound   = `(?:min|max|[+-]?` + natural + `(?:\.[0-9]+)?)`
	size    = `(?:min|max|` + natural + `)`

	keyPath      = `current` + blank + `\(` + blank + `\)` + blank + `/` + blank + `(?:\.\.` + blank + `/` + blank + `)+(?:` + nameRef + blank + `/` + blank + `)*` + nameRef
	predicates   = `(?:\[` + blank + nameRef + blank + `=` + blank + keyPath + blank + `\])*`
	absolutePath = `(?:/` + nameRef + predicates + `)+`
	relativePath = `(?:\.\./)+` + nameRef + `(?:` + predicates + absolutePath + `)?`

	uriCharacter = `(?:[A-Za-z0-9._~:/?#\[\]@!$&'()*+,;=-]|%[0-9A-Fa-f]{2})`
)

var (
	anyString   = &argument{"string", func(syntax.Version, string) bool { return true }}
	yangVersion = &argument{"YANG version", func(_ syntax.Version, s string) bool {
		_, ok := syntax.ParseVersion(s)
		return ok
	}}
	uri      = pattern("URI", `[A-Za-z][A-Za-z0-9+.-]*:`+uriCharacter+`*`)
	date     = pattern("date of the form YYYY-MM-DD", `[0-9]{4}-[0-9]{2}-[0-9]{2}`)
	enumName = &argument{"enum name", isEnumName}

	boolean   = keywords("true", "false")
	status    = keywords("current", "deprecated", "obsolete")
	orderedBy = keywords("system", "user")
	modifier  = keywords("invert-match")

	integer            = pattern("integer", `-?`+natural)
	nonNegativeInteger = pattern("non-negative integer", natural)
	maxElements        = pattern(`positive integer or "unbounded"`, `unbounded|[1-9][0-9]*`)
	fractionDigits     = pattern("number from 1 to 18", `[1-9]|1[0-8]`)
	rangeExpression    = pattern("range", intervals(bound))
	lengthExpression   = pattern("length", intervals(size))

	identifier       = &argument{"identifier", isIdentifier}
	identifierRef    = names("identifier with an optional prefix", nameRef)
	keyNames         = names("list of leaf names", nameRef+`(?:`+space+`+`+nameRef+`)*`)
	uniqueNodeIDs    = names("list of descendant schema node identifiers", descendantID+`(?:`+space+`+`+descendantID+`)*`)
	absoluteNodeID   = names("absolute schema node identifier", absoluteID)
	descendantNodeID = names("descendant schema node identifier", descendantID)
	schemaNodeID     = names("schema node identifier", absoluteID+`|`+descendantID)

	pathSyntax        = names("leafref path", absolutePath+`|`+relativePath)
	leafrefPath       = &argument{pathSyntax.name, isLeafrefPath}
	featureExpression = &argument{"feature expression", isFeatureExpression}
)

func pattern(name, expression string) *argument {
	re := regexp.MustCompile(`^(?:` + expression + `)$`)
	return &argument{name, func(_ syntax.Version, s string) bool { return re.MatchString(s) }}
}

// names is pattern for arguments made of identifiers, whose spelling is more
// restricted in YANG 1.0.
func names(name, expression string) *argument {
	arg := pattern(name, expression)
	matches := arg.valid
	arg.valid = func(v syntax.Version, s string) bool {
		return matches(v, s) && (v != syntax.Version1 || !reservedName.MatchString(s))
	}
	return arg
}

var reservedName = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_.-])xml`)

func keywords(words ...string) *argument {
	return &argument{strings.Join(words, " or "), func(_ syntax.Version, s string) bool {
		for _, word := range words {
			if s == word {
				return true
			}
		}
		return false
	}}
}

// intervals matches boundaries and boundary pairs separated by "|".
func intervals(boundary string) string {
	interval := boundary + `(?:` + space + `*\.\.` + space + `*` + boundary + `)?`
	return interval + `(?:` + space + `*\|` + space + `*` + interval + `)*`
}

func isIdentifier(v syntax.Version, s string) bool {
	return syntax.IsIdentifier(s) && (v != syntax.Version1 || len(s) < 3 || !strings.EqualFold(s[:3], "xml"))
}

func isEnumName(_ syntax.Version, s string) bool {
	first, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	return s != "" && !unicode.IsSpace(first) && !unicode.IsSpace(last)
}

// isLeafrefPath accepts any path that calls deref(), which many models use
// although the grammar has no place for it.
func isLeafrefPath(v syntax.Version, s string) bool {
	return strings.Contains(s, "deref(") || pathSyntax.valid(v, s)
}

// isFeatureExpression accepts one feature name in YANG 1.0 and a boolean
// expression over feature names in YANG 1.1.
//
// The operators are also valid feature names, so a word can have two meanings.
// Both are followed until the rest of the expression rules one out.
func isFeatureExpression(v syntax.Version, s string) bool {
	if v == syntax.Version1 {
		return identifierRef.valid(v, s)
	}
	if s == "" || isSpace(s[0]) || isSpace(s[len(s)-1]) {
		return false
	}
	open := 0
	operand, operator := true, false // what can come next
	spaceBefore := false
	for len(s) > 0 {
		token := featureToken.FindString(s)
		if token == "" {
			return false
		}
		s = s[len(token):]
		if isSpace(token[0]) {
			spaceBefore = true
			continue
		}
		switch token {
		case "(":
			open++
			operator = false
		case ")":
			open--
			operand, operator = false, operator && open >= 0
		default:
			spaceAfter := s != "" && isSpace(s[0])
			not := operand && token == "not" && spaceAfter
			infix := operator && (token == "and" || token == "or") && spaceBefore && spaceAfter
			operand, operator = not || infix, operand && identifierRef.valid(v, token)
		}
		if !operand && !operator {
			return false
		}
		spaceBefore = false
	}
	return operator && open == 0
}

// isPaddedFeatureExpression reports whether s is a feature expression only
// without the whitespace around it.
func isPaddedFeatureExpression(v syntax.Version, s string) bool {
	expression := strings.Trim(s, " \t\r\n")
	return expression != s && isFeatureExpression(v, expression)
}

// featureToken matches whitespace, a parenthesis or a word.
var featureToken = regexp.MustCompile(`^(?:(?:[ \t\n]|\r\n)+|[()]|[^ \t\r\n()]+)`)

func isSpace(c byte) bool { return strings.IndexByte(" \t\r\n", c) >= 0 }
