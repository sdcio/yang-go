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
	"fmt"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

const operations = `
rpc restart {
  status deprecated; description "about restart"; reference "RFC 1";
  typedef delay { type uint8; }
  grouping local { leaf when { type delay; } }
  input { uses local; container how { leaf force { type empty; } } choice c { leaf now { type empty; } } }
  output { leaf at { type string; } }
}
container box {
  leaf name { type string; }
  action open { input { leaf key { type string; } } }
  action close;
  notification opened { description "about opened"; leaf by { type string; } }
}
notification alarm { container source { leaf id { type string; } } choice c { leaf text { type string; } } }
list slot {
  key id; leaf id { type string; }
  action eject { output { leaf done { type boolean; } } }
  notification pulled;
}
rpc ping;
notification idle;
`

func TestOperationsAreListed(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", "include s;\n"+operations)).
		unlisted("s.yang", submodule("s", "1.1", `rpc from-submodule; notification sub-event;`)).
		importOnly("i.yang", module("i", "1.1", `rpc ignored { input { leaf a { type string; } } } notification ignored-too; container c { action a; }`)).
		mustCompile(t)
	m, i := schema.Module("m"), schema.Module("i")
	box, slot := mustFind(t, schema, "/m:box").(*yang.Container), mustFind(t, schema, "/m:slot").(*yang.List)
	for _, tt := range []struct{ what, got, want string }{
		{"RPCs", names(m.RPCs()), "restart ping from-submodule"},
		{"notifications", names(m.Notifications()), "alarm idle sub-event"},
		{"import-only", names(i.RPCs()) + names(i.Notifications()) + names(i.SchemaChildren()), ""},
		{"container actions", names(box.Actions()), "open close"},
		{"container notifications", names(box.Notifications()), "opened"},
		{"list actions", names(slot.Actions()), "eject"},
		{"list notifications", names(slot.Notifications()), "pulled"},
		{"module", names(m.SchemaChildren()), "restart box alarm slot ping idle from-submodule sub-event"},
		{"container", names(box.SchemaChildren()), "name open close opened"},
		{"module data", names(m.DataChildren()), "box slot"},
		{"schema data", names(schema.DataChildren()), "box slot"},
		{"container data", names(box.DataChildren()), "name"},
		{"list data", names(slot.DataChildren()), "id"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.what, tt.got, tt.want)
		}
	}
	for range m.RPCs() {
		break // the iterator must stop
	}
}

func TestOperationProperties(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", operations))
	rpc := mustFindSchema[*yang.RPC](t, schema, "/m:restart")
	if rpc.Kind() != yang.KindRPC || rpc.Parent() != nil || rpc.QualifiedName() != "m:restart" ||
		rpc.Status() != yang.StatusDeprecated || rpc.Description() != "about restart" || rpc.Reference() != "RFC 1" {
		t.Errorf("restart = %+v", rpc)
	}
	if got := names(rpc.Input().SchemaChildren()) + ", " + names(rpc.Input().DataChildren()); got != "when how c, when how now" {
		t.Errorf("children of the input = %s", got)
	}
	if got := leafTypeName(rpc.Input().DataChild("urn:m", "when")); got != "delay" {
		t.Errorf("type of when = %q, want the typedef of the RPC", got)
	}
	alarm := mustFindSchema[*yang.Notification](t, schema, "/m:alarm")
	if got := names(alarm.DataChildren()); alarm.Kind() != yang.KindNotification || got != "source text" {
		t.Errorf("alarm has the kind %v and the data nodes %q", alarm.Kind(), got)
	}
	box := mustFind(t, schema, "/m:box")
	action := mustFindSchema[*yang.Action](t, schema, "/m:box/open")
	if action.Kind() != yang.KindAction || action.Parent() != box || action.Output().Kind() != yang.KindOutput {
		t.Errorf("open = %+v", action)
	}
	if n := mustFindSchema[*yang.Notification](t, schema, "/m:box/opened"); n.Parent() != box || n.Description() != "about opened" {
		t.Errorf("opened = %+v", n)
	}
}

func leafTypeName(n yang.Node) string {
	if leaf, ok := n.(*yang.Leaf); ok && leaf.Type().Typedef() != nil {
		return leaf.Type().Typedef().Name()
	}
	return ""
}

func TestInputAndOutputAlwaysExist(t *testing.T) {
	for _, version := range bothVersions {
		schema := oneModule(version, "rpc none;\nrpc in {\n  input { leaf a { type string; } } }\nrpc out {\n  output { leaf a { type string; } } }").mustCompile(t)
		for name, want := range map[string][2]int{"none": {2, 2}, "in": {4, 3}, "out": {5, 6}} {
			rpc := mustFindSchema[*yang.RPC](t, schema, "/m:"+name)
			in, out := rpc.Input(), rpc.Output()
			if in == nil || out == nil {
				t.Fatalf("%s: input = %v, output = %v", name, in, out)
			}
			if in.Name() != "input" || out.Name() != "output" || in.Kind() != yang.KindInput || out.Kind() != yang.KindOutput ||
				in.Parent() != yang.Node(rpc) || out.Parent() != yang.Node(rpc) || in.Module() != rpc.Module() {
				t.Errorf("%s: input = %+v, output = %+v", name, in, out)
			}
			if got := [2]int{in.Location().Line, out.Location().Line}; got != want {
				t.Errorf("%s: %s: input and output are on the lines %v, want %v", version, name, got, want)
			}
		}
	}
	for modeName, mode := range policyModes {
		schema := mustCompile(t, mode, moduleText("1.1", `container c { action a; } list l { key k; leaf k { type string; } action a { output { leaf b { type string; } } } }`))
		for path, want := range map[string]string{"/m:c/a": " / ", "/m:l/a": " / b"} {
			action := mustFindSchema[*yang.Action](t, schema, path)
			if got := names(action.Input().SchemaChildren()) + " / " + names(action.Output().SchemaChildren()); got != want {
				t.Errorf("%s: %s: children = %q, want %q", modeName, path, got, want)
			}
		}
	}
	// A tolerated empty one is still there.
	schema := oneModule("1", `rpc r { input; }`).check(t, yang.SeverityWarning, "m.yang empty_input_output input 2:9")
	if got := names(mustFindSchema[*yang.Input](t, schema, "/m:r/input").SchemaChildren()); got != "" {
		t.Errorf("children of the empty input = %q", got)
	}
}

func TestOperationsAreOutsideTheDataView(t *testing.T) {
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", operations))
	if got := schema.DataChildrenByName("restart"); got != nil || schema.DataChild("urn:m", "alarm") != nil {
		t.Errorf("the top-level Data View has %v", got)
	}
	if mustFind(t, schema, "/m:box").(*yang.Container).DataChild("urn:m", "open") != nil {
		t.Error("the Data View of box has an action")
	}
	inside := 0
	for _, n := range descendants(schema) {
		if found, err := schema.FindSchemaPath(n.SchemaPath()); found != n {
			t.Errorf("FindSchemaPath(%q) = %v, %v", n.SchemaPath(), found, err)
		}
		within := false
		for at := n; at != nil; at = at.Parent() {
			switch at.Kind() {
			case yang.KindRPC, yang.KindAction, yang.KindNotification:
				within = true
			}
		}
		if !within {
			continue
		}
		inside++
		if n.DataPath() != "" || n.Config() {
			t.Errorf("%s: DataPath() = %q, Config() = %v; want none and false", n.SchemaPath(), n.DataPath(), n.Config())
		}
		if found, err := schema.FindDataPath(n.SchemaPath()); err == nil {
			t.Errorf("FindDataPath(%q) = %v, want an error", n.SchemaPath(), found)
		}
	}
	if inside < 25 {
		t.Errorf("checked only %d nodes", inside)
	}
	for path, want := range map[string]string{
		"/m:restart/input/how":             "",
		"/m:restart/input/how/force":       "/m:restart/input/how",
		"/m:alarm/source":                  "",
		"/m:box/open":                      "/m:box",
		"/m:box/open/input/key":            "/m:box",
		"/m:alarm/c/text/text":             "",
		"/m:restart/input/c/now":           "",
		"/m:restart/output/at":             "",
		"/m:slot/eject/output/done":        "/m:slot",
		"/m:box/opened/by":                 "/m:box",
		"/m:restart/input/how/m:force":     "/m:restart/input/how",
		"/m:restart/m:input/m:how/m:force": "/m:restart/input/how",
	} {
		parent := mustFindSchema[yang.Node](t, schema, path).DataParent()
		if (parent == nil) != (want == "") || parent != nil && parent.SchemaPath() != want {
			t.Errorf("%s: DataParent() = %v, want %q", path, parent, want)
		}
	}
	for _, path := range []string{"/m:restart/when", "/m:restart/data", "/m:ping/input/a", "/m:box/open/key"} {
		if n, err := schema.FindSchemaPath(path); err == nil {
			t.Errorf("FindSchemaPath(%q) = %v, want an error", path, n)
		}
	}
}

func TestGroupingsInOperations(t *testing.T) {
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import g { prefix g; }
rpc r { input { uses g:g { refine a { default 5; mandatory false; } augment c { leaf added { type string; } } } } output { uses g:g; } }
notification n { uses g:g; }
container box { uses g:operations { refine act/input/a { description "refined"; } augment event { leaf more { type string; } } augment act/output { leaf out { type string; } } } }
uses g:event;`)).
		importOnly("g.yang", module("g", "1.1", `typedef t { type uint8; }
grouping g { leaf a { type t; } container c; }
grouping operations { uses event; action act { input { uses g; } } }
grouping event { notification event { leaf id { type t; } } }`)).
		mustCompile(t)
	const want = "/m:r /m:r/input /m:r/input/a /m:r/input/c /m:r/input/c/added /m:r/output /m:r/output/a /m:r/output/c " +
		"/m:n /m:n/a /m:n/c /m:box /m:box/event /m:box/event/id /m:box/event/more /m:box/act /m:box/act/input /m:box/act/input/a /m:box/act/input/c /m:box/act/output /m:box/act/output/out " +
		"/m:event /m:event/id"
	if got := tree(schema); got != want {
		t.Errorf("tree = %s\nwant %s", got, want)
	}
	if value, _ := mustFindSchema[*yang.Leaf](t, schema, "/m:r/input/a").Default(); value != "5" {
		t.Errorf("refined default = %q", value)
	}
	a := mustFindSchema[*yang.Leaf](t, schema, "/m:box/act/input/a")
	if p := a.Provenance(); p.Grouping != "g" || lines(p.UsesChain) != "g.yang:4 m.yang:5" || a.Description() != "refined" {
		t.Errorf("a = %+v, provenance %+v", a, p)
	}
	if p := mustFindSchema[*yang.Action](t, schema, "/m:box/act").Output().Provenance(); p.Grouping != "operations" {
		t.Errorf("provenance of the output that is not written = %+v", p)
	}
	if got := names(schema.Module("m").Notifications()); got != "n event" {
		t.Errorf("notifications = %q", got)
	}
}

func TestAugmentsOfOperations(t *testing.T) {
	newSet().
		implement("base.yang", module("base", "1.1", `rpc r { input { choice c { case x; } } }
notification n;
container box { action act; notification event; }`)).
		implement("m.yang", module("m", "1.1", `import base { prefix b; }
augment "/b:box/m:new/m:input" { leaf late { type string; } }
augment "/b:r/b:input" { container in { leaf a { type string; } } }
augment "/b:r/b:input/m:in" { leaf b { type string; mandatory true; } }
augment "/b:r/b:input/b:c" { leaf y { type string; } }
augment "/b:r/b:output" { leaf out { type string; mandatory true; } }
augment "/b:n" { leaf a { type string; mandatory true; } }
augment "/b:box/b:act/b:output" { leaf a { type string; } }
augment "/b:box/b:event" { leaf a { type string; } }
augment "/b:box" { action new; notification news; }`)).
		inEveryOrder(func(set *fileSet) {
			schema := set.mustCompile(t)
			want := sortedFields("/base:r /base:r/input /base:r/input/c /base:r/input/c/x /base:r/input/c/m:y /base:r/input/c/m:y/y " +
				"/base:r/input/m:in /base:r/input/m:in/a /base:r/input/m:in/b /base:r/output /base:r/output/m:out /base:n /base:n/m:a " +
				"/base:box /base:box/act /base:box/act/input /base:box/act/output /base:box/act/output/m:a /base:box/event /base:box/event/m:a " +
				"/base:box/m:new /base:box/m:new/input /base:box/m:new/input/late /base:box/m:new/output /base:box/m:news")
			if got := sortedFields(tree(schema)); strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("tree = %s\nwant %s", got, want)
			}
			if p := mustFindSchema[*yang.Input](t, schema, "/base:box/m:new/input").Provenance(); p.AugmentingModule != schema.Module("m") {
				t.Errorf("provenance of the input of an added action = %+v", p)
			}
		})
	for _, version := range bothVersions {
		oneModule(version, `rpc r; augment "/m:r/m:input" { leaf a { type string; } } augment "/m:r/m:output" { leaf a { type string; } }`).mustCompile(t)
	}
	// YANG 1.0 forbids all mandatory nodes, not only configuration.
	newSet().implement("base.yang", module("base", "1", `rpc r;`)).
		implement("m.yang", module("m", "1", "import base { prefix b; }\naugment \"/b:r/b:input\" { leaf a { type string; mandatory true; } }")).
		check(t, yang.SeverityWarning, "m.yang augment_mandatory_cross_module augment 3:9")
	for body, column := range map[string]int{
		`rpc r; augment "/m:r/m:inptu" { leaf a { type string; } }`:                             16,
		`rpc r; augment "/m:r/m:a" { leaf a { type string; } }`:                                 16,
		`rpc r; augment "/m:r/m:input/m:gone" { leaf a { type string; } }`:                      16,
		`notification n; augment "/m:n/m:gone" { leaf a { type string; } }`:                     25,
		`rpc r { input { leaf b x; } } augment "/m:r/m:output/m:b" { leaf a { type string; } }`: 39,
	} {
		_, diags := oneModule("1", body).compile(yang.PolicyStrict)
		if len(diags) == 0 || finding(diags[len(diags)-1]) != fmt.Sprintf("unapplied_augment augment 2:%d", column) {
			t.Errorf("%s: diagnostics = %+v, want a missing target", body, diags)
		}
	}
}

func TestInvalidOperationContent(t *testing.T) {
	const keyed = `list l { key k; leaf k { type string; } `
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"augment of an rpc":             {`rpc r; augment "/m:r" { leaf a { type string; } }`, []string{"syntax_error augment 16"}},
		"action in an input":            {`rpc r; augment "/m:r/m:input" { action a; }`, []string{"syntax_error action 33"}},
		"action in a case":              {`choice h { case x; } augment "/m:h/m:x" { action a; }`, []string{"syntax_error action 43"}},
		"notification in a case":        {`choice h { case x; } augment "/m:h/m:x" { notification n; }`, []string{"syntax_error notification 43"}},
		"action in a notification":      {`notification n; augment "/m:n" { action a; }`, []string{"syntax_error action 34"}},
		"notification in a choice":      {`choice h { case x; } augment "/m:h" { notification n; }`, []string{"syntax_error notification 39"}},
		"below a container in an input": {`rpc r { input { container c; } } augment "/m:r/m:input/m:c" { action a; }`, []string{"syntax_error action 63 -> 1"}},
		"in an augment inside a uses": {`grouping g { choice h { case x; } } uses g { augment h/x { notification n; } }`,
			[]string{"syntax_error notification 60"}},

		"written in an input":        {`rpc r { input { container c { action a; } } }`, []string{"syntax_error action 31 -> 1"}},
		"written in an action":       {`container b { action r { output { container c { notification a; } } } }`, []string{"syntax_error notification 49 -> 15"}},
		"written in a notification":  {`notification n { container c { notification a; } }`, []string{"syntax_error notification 32 -> 1"}},
		"grouping at the top level":  {`grouping g { action a; } uses g;`, []string{"syntax_error action 14"}},
		"grouping in a case":         {`grouping g { action a; notification n; } choice h { case x { uses g; } }`, []string{"syntax_error action 14 -> 53", "syntax_error notification 24 -> 53"}},
		"grouping in an rpc":         {`grouping g { container c { action a; } } rpc r { input { uses g; } output { uses g; } }`, []string{"syntax_error action 28 -> 42", "syntax_error action 28 -> 42"}},
		"grouping in a notification": {`grouping g { container c { notification a; } } notification n { uses g; }`, []string{"syntax_error notification 28 -> 48"}},
		"unused grouping":            {`grouping g { list l { leaf k { type string; } container c { action a; } } }`, []string{"syntax_error action 61 -> 14"}},
		"fault within one grouping":  {`grouping g { list l { config false; leaf k { type string; } action a; } } container b { uses g; } container c { uses g; }`, []string{"syntax_error action 61 -> 14"}},

		"action in a list without key":        {`list l { config false; leaf k { type string; } action a; }`, []string{"syntax_error action 48 -> 1"}},
		"notification below one":              {`list l { config false; leaf k { type string; } container c { notification a; } }`, []string{"syntax_error notification 62 -> 1"}},
		"below a list inside one without key": {`list o { config false; ` + keyed + `action a; } }`, []string{"syntax_error action 64 -> 1"}},
		"augment of a list without key":       {`list l { config false; leaf k { type string; } } augment "/m:l" { action a; }`, []string{"syntax_error action 67 -> 1"}},

		"name of an rpc in use":        {`container a; rpc a;`, []string{"duplicate_child_name rpc 14 -> 1"}},
		"two rpcs":                     {`rpc a; rpc a;`, []string{"duplicate_child_name rpc 8 -> 1"}},
		"rpc and notification":         {`rpc a; notification a;`, []string{"duplicate_child_name notification 8 -> 1"}},
		"action and leaf":              {`container c { leaf a { type string; } action a; }`, []string{"duplicate_child_name action 39 -> 15"}},
		"in different cases":           {`rpc r { input { choice c { case a { leaf x { type string; } } case b { leaf x { type string; } } } } }`, []string{"duplicate_child_name leaf 72 -> 37"}},
		"choice and leaf in it":        {`rpc r { output { choice a { leaf a { type string; } } } }`, []string{"duplicate_child_name leaf 29 -> 18"}},
		"augment repeats a name":       {`rpc r { input { leaf a { type string; } } } augment "/m:r/m:input" { leaf a { type string; } }`, []string{"duplicate_child_name leaf 70 -> 17"}},
		"unknown key":                  {`rpc r { input { list l { key k; leaf a { type string; } } } }`, []string{"unknown_child_name key 30"}},
		"unknown default case":         {`notification n { choice c { default x; case a; } }`, []string{"unknown_child_name default 37"}},
		"unknown type":                 {`rpc r { output { leaf a { type t; } } }`, []string{"unknown_type type 32"}},
		"unknown grouping":             {`rpc r { input { uses g; } } container c { action a { output { uses g; } } } notification n { uses g; }`, []string{"unknown_grouping uses 22", "unknown_grouping uses 68", "unknown_grouping uses 99"}},
		"grouping of the input only":   {`rpc r { input { grouping g; uses g; } output { uses g; } }`, []string{"unknown_grouping uses 53"}},
		"unknown node in refine":       {`grouping g { leaf a { type string; } } rpc r { input { uses g { refine b { default 1; } } } }`, []string{"unknown_child_name refine 72"}},
		"unknown node in uses augment": {`grouping g { container c { action a; } } container b { uses g { refine c/a/input/x { description "d"; } } }`, []string{"unknown_child_name refine 72"}},

		"action at every valid place":            {keyed + `container c { action a; } action a; } choice h { case x { container c { action a; } } } container d { choice i { container e { notification a; } } } grouping unused { action a; }`, nil},
		"same names in input, output and around": {`container a; rpc r { input { leaf r { type string; } leaf a { type string; } } output { leaf a { type string; } leaf input { type string; } } }`, nil},
		"unused grouping of a grouping":          {`grouping g { action a; } grouping h { uses g; }`, nil},
	} {
		t.Run(name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

// Each use of a grouping at a wrong place is a fault of its own.
func TestMisplacedActionUsesChain(t *testing.T) {
	newSet().implement("m.yang", module("m", "1.1", `grouping g { container c {
action a; } }
grouping h {
uses g; }
rpc r { input {
uses h; } }
container fine {
uses h; }
notification n {
uses g; }`)).checkChains(t, "m.yang:3 syntax_error [m.yang:5 m.yang:7] <- m.yang:6", "m.yang:3 syntax_error [m.yang:11] <- m.yang:10")
}

func TestConfigIsIgnoredInOperations(t *testing.T) {
	for _, version := range bothVersions {
		oneModule(version, `rpc r { input { container c { config false; leaf a { type string; config true; } } } output { leaf a { type string; config true; } } }
notification n { container c { config false; container d { config true; } } }`).mustCompile(t)
	}
	schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", `container state { config false;
action a { input { leaf x { type string; config true; } } } notification n { leaf x { type string; config true; } } }
container settings { leaf y { type string; } action a { output { leaf x { type string; config true; } } } }`))
	for path, want := range map[string]bool{"/m:settings/a": false, "/m:settings/a/output/x": false, "/m:settings/y": true, "/m:state/a/input/x": false} {
		if got := mustFindSchema[yang.Node](t, schema, path).Config(); got != want {
			t.Errorf("%s: Config() = %v, want %v", path, got, want)
		}
	}
	checkFindings(t, `container c { config false; leaf b { type string; config true; } action a; }`, "syntax_error config 58")
}

// What an error leaves open about an operation does not make other statements
// wrong.
func TestBrokenOperationsCauseNoFurtherErrors(t *testing.T) {
	const augment = ` augment "/m:r/m:input/m:c" { leaf z { type string; } }`
	for name, tt := range map[string]struct{ body, want string }{
		"rpc":                 {`rpc r x;` + augment, "rpc 2:7"},
		"misspelled rpc":      {`rcp r { input { container c; } }` + augment, "rcp 2:1"},
		"input with argument": {`rpc r { input x { container c; } }` + augment, "input 2:15"},
		"misspelled input":    {`rpc r { inptu { container c; } }` + augment, "inptu 2:9"},
		"second input":        {`rpc r { input { leaf a { type string; } } input { container c; } }` + augment, "input 2:43"},
		"node in the input":   {`rpc r { input { container c x; } }` + augment, "container 2:29"},
		"uses in the input":   {`rpc r { input { uses; } }` + augment, "uses 2:17"},
		"notification":        {`notification n { container c x; } augment "/m:n/m:c" { leaf a { type string; } }`, "container 2:30"},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, "syntax_error "+tt.want) })
	}
	in11 := []string{"1.1"}
	checkRecovery(t, in11, `list l { key; leaf k { type string; } action a; }`, "syntax_error key 2:10")
	checkRecovery(t, in11, `container c { action a x; } augment "/m:c/m:a/m:input" { leaf z { type string; } }`, "syntax_error action 2:24")
	checkRecovery(t, in11, `grouping g { action a { output { container c x; } } } container b { uses g { augment a/output/c { leaf z { type string; } } } }`, "syntax_error container 2:46")
	checkRecovery(t, in11, `choice h { case x { action a; } } augment "/m:h/m:x/m:a/m:input" { leaf z { type string; } }`, "syntax_error action 2:21")
	checkRecovery(t, in11, `grouping g { action a; } uses g; augment "/m:a/m:input" { leaf z { type string; } }`, "syntax_error action 2:14")
	checkRecovery(t, in11, `choice h { case x; } augment "/m:h/m:x" { action a; } augment "/m:h/m:x/m:a/m:input" { leaf z { type string; } }`, "syntax_error action 2:43")
	// An empty input can be one whose nodes were forgotten, unless it is accepted.
	oneModule("1", `rpc r { input; }`+augment).checkStrict(t, "m.yang empty_input_output input 2:9")
}

func (s *fileSet) checkStrict(t *testing.T, want string) {
	t.Helper()
	if _, diags := s.compile(yang.PolicyStrict); len(diags) != 1 || located(diags[0]) != want {
		t.Errorf("diagnostics = %+v, want %q", diags, want)
	}
}
