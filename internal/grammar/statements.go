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

import "github.com/sdcio/yang-go/internal/syntax"

// cardinality states how often a substatement may occur.
type cardinality uint8

const (
	never cardinality = iota
	optional
	required
	many
)

// permits reports whether a substatement may occur after previous, the first one
// with the same keyword, or nil.
func (c cardinality) permits(previous *syntax.Statement) bool {
	return c == many || c != never && previous == nil
}

// substatement is one permitted substatement of a statement.
type substatement struct {
	keyword string
	rank    int // position in the canonical order; equal ranks may alternate
	counts  [2]cardinality
}

// count returns never if s is nil.
func (s *substatement) count(v syntax.Version) cardinality {
	if s == nil {
		return never
	}
	return s.counts[v]
}

// statement describes the argument and substatements of one YANG statement.
type statement struct {
	argument *argument // nil if the statement takes none
	subs     []substatement

	// oneOf lists keywords of which at least one must occur, or is empty.
	oneOf []string
	// emptyRule is the rule broken by a statement without any of oneOf.
	emptyRule syntax.Rule

	// tableSubs is the substatement table of the RFC where it permits more than
	// the grammar in subs. What only the table permits breaks tableRule.
	tableSubs []substatement
	tableRule syntax.Rule
}

func (s *statement) sub(keyword string) *substatement { return find(s.subs, keyword) }

func find(subs []substatement, keyword string) *substatement {
	for i := range subs {
		if subs[i].keyword == keyword {
			return &subs[i]
		}
	}
	return nil
}

// repeat gives every keyword the same cardinality in both versions, in
// canonical order.
func repeat(count cardinality, keywords ...string) []substatement {
	subs := make([]substatement, len(keywords))
	for i, keyword := range keywords {
		subs[i] = substatement{keyword, i, [2]cardinality{count, count}}
	}
	return subs
}

func opt(keywords ...string) []substatement   { return repeat(optional, keywords...) }
func one(keywords ...string) []substatement   { return repeat(required, keywords...) }
func multi(keywords ...string) []substatement { return repeat(many, keywords...) }

// in11 permits subs in YANG 1.1 only.
func in11(subs []substatement) []substatement {
	return in10(never, subs)
}

// in10 replaces the cardinality of subs in YANG 1.0.
func in10(count cardinality, subs []substatement) []substatement {
	for i := range subs {
		subs[i].counts[syntax.Version1] = count
	}
	return subs
}

// mixed lets the substatements of all parts alternate freely.
func mixed(parts ...[]substatement) []substatement {
	subs := order(parts...)
	for i := range subs {
		subs[i].rank = 0
	}
	return subs
}

// order concatenates parts in canonical order.
func order(parts ...[]substatement) []substatement {
	var subs []substatement
	next := 0
	for _, part := range parts {
		first := next
		for _, sub := range part {
			sub.rank += first
			next = max(next, sub.rank+1)
			subs = append(subs, sub)
		}
	}
	return subs
}

func dataDefinitions() []substatement {
	return mixed(
		multi("container", "leaf", "leaf-list", "list", "choice", "anyxml", "uses"),
		in11(multi("anydata")),
	)
}

// children returns what may define nodes and local definitions inside a node
// or grouping.
func children() []substatement {
	return order(definitions(), dataDefinitions(), in11(multi("action", "notification")))
}

func definitions() []substatement { return mixed(multi("typedef", "grouping")) }

func body() []substatement {
	return mixed(
		multi("extension", "feature", "identity", "typedef", "grouping", "augment", "rpc", "notification", "deviation"),
		dataDefinitions(),
	)
}

var (
	dataKeywords    = []string{"container", "leaf", "leaf-list", "list", "choice", "anydata", "anyxml", "uses"}
	augmentKeywords = append([]string{"case", "action", "notification"}, dataKeywords...)
)

// text describes a statement with an arbitrary string and no substatements.
var text = &statement{argument: anyString}

func plain(arg *argument) *statement { return &statement{argument: arg} }

func restriction(arg *argument) *statement {
	return &statement{argument: arg, subs: opt("error-message", "error-app-tag", "description", "reference")}
}

func operation() *statement {
	return &statement{argument: identifier, subs: order(
		multi("if-feature"), opt("status", "description", "reference"),
		definitions(), opt("input", "output"),
	)}
}

func operationData() *statement {
	return &statement{
		subs:  order(in11(multi("must")), definitions(), dataDefinitions()),
		oneOf: dataKeywords, emptyRule: syntax.RuleEmptyInputOutput,
	}
}

func anyNode() *statement {
	return &statement{argument: identifier, subs: order(
		opt("when"), multi("if-feature", "must"),
		opt("config", "mandatory", "status", "description", "reference"),
	)}
}

func augment(target *argument) *statement {
	return &statement{
		argument: target,
		subs: order(
			opt("when"), multi("if-feature"), opt("status", "description", "reference"),
			mixed(dataDefinitions(), multi("case"), in11(multi("action", "notification"))),
		),
		oneOf: augmentKeywords, emptyRule: syntax.RuleEmptyAugment,
	}
}

// usesAugment and nestedAugment describe an augment inside a uses statement and
// inside an extension, where it may be of either form.
var (
	usesAugment   = augment(descendantNodeID)
	nestedAugment = augment(schemaNodeID)
)

// statements holds every YANG statement except deviate and the nested forms of
// augment, whose rules depend on more than the keyword.
var statements = map[string]*statement{
	"module": {argument: identifier, subs: order(
		opt("yang-version"), one("namespace", "prefix"),
		multi("import", "include"),
		opt("organization", "contact", "description", "reference"),
		multi("revision"),
		body(),
	)},
	"submodule": {argument: identifier, subs: order(
		opt("yang-version"), one("belongs-to"),
		multi("import", "include"),
		opt("organization", "contact", "description", "reference"),
		multi("revision"),
		body(),
	)},

	"yang-version": plain(yangVersion),
	"namespace":    plain(uri),
	"prefix":       plain(identifier),
	"belongs-to":   {argument: identifier, subs: one("prefix")},
	"import": {argument: identifier, subs: order(
		one("prefix"), opt("revision-date"), in11(opt("description", "reference")),
	)},
	"include": {argument: identifier, subs: order(
		opt("revision-date"), in11(opt("description", "reference")),
	)},
	"revision-date": plain(date),
	"revision":      {argument: date, subs: opt("description", "reference")},

	"organization": text,
	"contact":      text,
	"description":  text,
	"reference":    text,
	"status":       plain(status),

	"extension":   {argument: identifier, subs: opt("argument", "status", "description", "reference")},
	"argument":    {argument: identifier, subs: opt("yin-element")},
	"yin-element": plain(boolean),
	"feature": {argument: identifier, subs: order(
		multi("if-feature"), opt("status", "description", "reference"),
	)},
	"if-feature": plain(featureExpression),
	"identity": {argument: identifier, subs: order(
		in11(multi("if-feature")), in10(optional, multi("base")),
		opt("status", "description", "reference"),
	)},
	"base": plain(identifierRef),

	"typedef": {argument: identifier, subs: order(
		one("type"), opt("units", "default", "status", "description", "reference"),
	)},
	"type": {argument: identifierRef, subs: order(
		opt("fraction-digits", "range", "length"), multi("pattern", "enum", "bit"),
		opt("path", "require-instance"), in10(optional, multi("base")), multi("type"),
	)},
	"fraction-digits": plain(fractionDigits),
	"range":           restriction(rangeExpression),
	"length":          restriction(lengthExpression),
	"pattern": {argument: anyString, subs: order(
		in11(opt("modifier")), opt("error-message", "error-app-tag", "description", "reference"),
	)},
	"modifier": plain(modifier),
	"enum": {argument: enumName, subs: order(
		in11(multi("if-feature")), opt("value", "status", "description", "reference"),
	)},
	"value": plain(integer),
	"bit": {argument: identifier, subs: order(
		in11(multi("if-feature")), opt("position", "status", "description", "reference"),
	)},
	"position":         plain(nonNegativeInteger),
	"path":             plain(leafrefPath),
	"require-instance": plain(boolean),
	"units":            text,
	"default":          text,

	"container": {argument: identifier, subs: order(
		opt("when"), multi("if-feature", "must"),
		opt("presence", "config", "status", "description", "reference"),
		children(),
	)},
	"leaf": {argument: identifier, subs: order(
		opt("when"), multi("if-feature"), one("type"), opt("units"), multi("must"),
		opt("default", "config", "mandatory", "status", "description", "reference"),
	)},
	"leaf-list": {argument: identifier, subs: order(
		opt("when"), multi("if-feature"), one("type"), opt("units"), multi("must"), in11(multi("default")),
		opt("config", "min-elements", "max-elements", "ordered-by", "status", "description", "reference"),
	)},
	"list": {argument: identifier, oneOf: dataKeywords, emptyRule: syntax.RuleEmptyList, subs: order(
		opt("when"), multi("if-feature", "must"), opt("key"), multi("unique"),
		opt("config", "min-elements", "max-elements", "ordered-by", "status", "description", "reference"),
		children(),
	)},
	"choice": {argument: identifier, subs: order(
		opt("when"), multi("if-feature"),
		opt("default", "config", "mandatory", "status", "description", "reference"),
		mixed(multi("case", "container", "leaf", "leaf-list", "list", "anyxml"), in11(multi("choice", "anydata"))),
	)},
	"case": {argument: identifier, subs: order(
		opt("when"), multi("if-feature"), opt("status", "description", "reference"),
		dataDefinitions(),
	)},
	"anydata": anyNode(),
	"anyxml":  anyNode(),
	"grouping": {argument: identifier, subs: order(
		opt("status", "description", "reference"), children(),
	)},
	"uses": {argument: identifierRef, subs: order(
		opt("when"), multi("if-feature"), opt("status", "description", "reference"),
		multi("refine", "augment"),
	)},
	"refine": {argument: descendantNodeID, subs: order(
		in11(multi("if-feature")), multi("must"), opt("presence"), in10(optional, multi("default")),
		opt("config", "mandatory", "min-elements", "max-elements", "description", "reference"),
	)},
	"augment": augment(absoluteNodeID),

	"config":        plain(boolean),
	"mandatory":     plain(boolean),
	"presence":      text,
	"key":           plain(keyNames),
	"unique":        plain(uniqueNodeIDs),
	"min-elements":  plain(nonNegativeInteger),
	"max-elements":  plain(maxElements),
	"ordered-by":    plain(orderedBy),
	"when":          {argument: anyString, subs: opt("description", "reference")},
	"must":          restriction(anyString),
	"error-message": text,
	"error-app-tag": text,

	"rpc":    operation(),
	"action": operation(),
	"input":  operationData(),
	"output": operationData(),
	"notification": {argument: identifier, subs: order(
		multi("if-feature"), in11(multi("must")), opt("status", "description", "reference"),
		definitions(), dataDefinitions(),
	)},

	"deviation": {argument: absoluteNodeID, oneOf: []string{"deviate"}, subs: order(
		opt("description", "reference"), multi("deviate"),
	)},
}

// deviations holds the rules of the deviate statement by its argument.
var deviations = map[string]*statement{
	"not-supported": deviate(nil),
	"add": deviate(order(
		opt("units"), multi("must", "unique"), in10(optional, multi("default")),
		opt("config", "mandatory", "min-elements", "max-elements"),
	)),
	"delete": deviate(order(
		opt("units"), multi("must", "unique"), in10(optional, multi("default")),
	)),
	"replace": deviate(opt(
		"type", "units", "default", "config", "mandatory", "min-elements", "max-elements",
	)),
}

// deviate adds the substatement table that all kinds of deviation share.
func deviate(subs []substatement) *statement {
	return &statement{argument: anyString, subs: subs, tableRule: syntax.RuleDeviate, tableSubs: order(
		opt("config", "mandatory", "max-elements", "min-elements", "type", "units"),
		multi("must", "unique"), in10(optional, multi("default")),
	)}
}

// typeFamilies groups the substatements of type. One type statement uses
// substatements of a single family.
var typeFamilies = map[string]string{
	"fraction-digits":  "number",
	"range":            "number",
	"length":           "string",
	"pattern":          "string",
	"enum":             "enumeration",
	"bit":              "bits",
	"path":             "reference",
	"require-instance": "reference",
	"base":             "identityref",
	"type":             "union",
}

// headerSections numbers the parts of a module that must follow one another.
// Statements that are not listed form the last part.
var headerSections = map[string]int{
	"yang-version": 1, "namespace": 1, "prefix": 1, "belongs-to": 1,
	"import": 2, "include": 2,
	"organization": 3, "contact": 3, "description": 3, "reference": 3,
	"revision": 4,
}

const bodySection = 5
