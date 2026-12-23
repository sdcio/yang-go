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
	"testing/fstest"

	"github.com/sdcio/yang-go/yang"
)

func ExampleCompile() {
	// Any fs.FS works, such as os.DirFS("models").
	models := fstest.MapFS{"example.yang": {Data: []byte(`
module example {
  yang-version 1.1;
  namespace "urn:example";
  prefix ex;
  container system {
    leaf hostname { type string { length "1..64"; } }
  }
}`)}}

	set, err := yang.DiscoverSchemaSet(models, yang.ConformanceImplemented)
	if err != nil {
		fmt.Println(err)
		return
	}
	schema, diags := yang.Compile(set, yang.CompileOptions{
		Policy: yang.CompilePolicy{Mode: yang.PolicyTolerant},
	})
	for _, d := range diags {
		fmt.Printf("%s:%d: %s: %s\n", d.Location.File, d.Location.Line, d.Code, d.Message)
	}
	if schema == nil {
		return // at least one diagnostic is an error
	}

	node, err := schema.FindDataPath("/example:system/hostname")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(node.Name(), node.Config())
	// Output: hostname true
}
