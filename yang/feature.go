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
	"iter"
	"slices"
)

// Feature is an optional part of a module, which a device supports or not. It is
// immutable. If a schema has several revisions of a module, each has its own
// features.
type Feature struct {
	name        string
	module      *Module
	ifFeatures  []*IfFeatureExpr
	status      Status
	description string
	reference   string
	location    Location
	index       int // in the features of all modules
	extensions  []*ExtensionInstance
}

func (f *Feature) Name() string { return f.name }

func (f *Feature) Module() *Module { return f.module }

// IfFeatures returns the conditions under which the feature can be enabled. All of
// them have to hold.
func (f *Feature) IfFeatures() iter.Seq[*IfFeatureExpr] { return slices.Values(f.ifFeatures) }

func (f *Feature) Description() string { return f.description }
func (f *Feature) Reference() string   { return f.reference }
func (f *Feature) Status() Status      { return f.status }
func (f *Feature) Location() Location  { return f.location }

// Extensions returns the extensions written directly in the feature.
func (f *Feature) Extensions() iter.Seq[*ExtensionInstance] { return slices.Values(f.extensions) }

// IfFeatureExpr is the condition of an if-feature statement. Its fields must not be
// changed, because equal conditions of a schema share it.
type IfFeatureExpr struct {
	Raw  string // as written
	Expr FeatureExpr

	index   int   // in the conditions of the schema
	program []int // Expr in postfix order: indexes of features, and the operators below
}

const (
	opNot = -1 - iota
	opAnd
	opOr
	opUndefined // the index of a feature that is not defined, which is always off
)

// FeatureExpr is a FeatureRef, FeatureNot, FeatureAnd or FeatureOr. The operators
// not, and, or bind in this order, the first most tightly, and those of the same
// kind are grouped from the left.
type FeatureExpr interface{ sealedFeatureExpr() }

// FeatureRef is true if the feature is enabled. Under PolicyTolerant the module can
// lack the feature, which is then never enabled.
type FeatureRef struct {
	Module string // name of the module that the prefix stands for
	Name   string
}

type FeatureNot struct{ Operand FeatureExpr }
type FeatureAnd struct{ Left, Right FeatureExpr }
type FeatureOr struct{ Left, Right FeatureExpr }

func (FeatureRef) sealedFeatureExpr() {}
func (FeatureNot) sealedFeatureExpr() {}
func (FeatureAnd) sealedFeatureExpr() {}
func (FeatureOr) sealedFeatureExpr()  {}
