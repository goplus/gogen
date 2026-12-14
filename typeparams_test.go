//go:build !genjs

/*
 Copyright 2022 The XGo Authors (xgo.dev)
 Licensed under the Apache License, Version 2.0 (the "License");
 you may not use this file except in compliance with the License.
 You may obtain a copy of the License at
     http://www.apache.org/licenses/LICENSE-2.0
 Unless required by applicable law or agreed to in writing, software
 distributed under the License is distributed on an "AS IS" BASIS,
 WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 See the License for the specific language governing permissions and
 limitations under the License.
*/

package gogen_test

import (
	"bytes"
	"go/ast"
	"go/token"
	"go/types"
	"log"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/goplus/gogen"
	"github.com/goplus/gogen/internal/goxdbg"
)

// TestAliasTypeAsRecv covers toRecvType handling a receiver whose type is a
// types.Alias, for both value and pointer receivers.
func TestAliasTypeAsRecv(t *testing.T) {
	pkg := newGoxTest().NewPackage("", "main")
	baseT := pkg.NewType("Base").InitType(pkg, types.NewStruct(
		[]*types.Var{types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false)}, nil))
	aliasT := aliasType(pkg, "Alias", baseT)
	recv := types.NewParam(token.NoPos, pkg.Types, "b", aliasT)
	pkg.NewFunc(recv, "Foo", nil, nil, false).BodyStart(pkg).End()
	precv := types.NewParam(token.NoPos, pkg.Types, "p", types.NewPointer(aliasT))
	pkg.NewFunc(precv, "Bar", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

type Base struct {
	x int
}
type Alias = Base

func (b Alias) Foo() {
}
func (p *Alias) Bar() {
}
`)
}

func TestMethodToFunc(t *testing.T) {
	const src = `package hello

type Itf interface {
	X()
}

type Base struct {
}

func (p Base) F() {}

func (p *Base) PtrF() {}

type Foo struct {
	Itf
	Base
	Val byte
}

func (a Foo) Bar() int {
	return 0
}

func (a *Foo) PtrBar() string {
	return ""
}

var _ = (Foo).Bar
var _ = (*Foo).PtrBar
var _ = (Foo).F
var _ = (*Foo).PtrF
var _ = (Foo).X
var _ = (*Foo).X
var _ = (Itf).X
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("hello", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("hello")
	objFoo := pkgRef.Ref("Foo")
	objItf := pkgRef.Ref("Itf")
	typ := objFoo.Type()
	typItf := objItf.Type()
	_, err = pkg.MethodToFunc(typ, "Val")
	if err == nil || err.Error() != "-:  undefined (type hello.Foo has no method Val)" {
		t.Fatal("MethodToFunc failed:", err)
	}
	checkMethodToFunc(t, pkg, typ, "Bar", "(hello.Foo).Bar")
	checkMethodToFunc(t, pkg, types.NewPointer(typ), "PtrBar", "(*hello.Foo).PtrBar")
	checkMethodToFunc(t, pkg, typ, "PtrBar", "(*hello.Foo).PtrBar")
	checkMethodToFunc(t, pkg, typ, "F", "(hello.Foo).F")
	checkMethodToFunc(t, pkg, types.NewPointer(typ), "PtrF", "(*hello.Foo).PtrF")
	checkMethodToFunc(t, pkg, typ, "PtrF", "(*hello.Foo).PtrF")
	checkMethodToFunc(t, pkg, typItf, "X", "(hello.Itf).X")
	checkMethodToFunc(t, pkg, typ, "X", "(hello.Foo).X")
	checkMethodToFunc(t, pkg, types.NewPointer(typ), "X", "(*hello.Foo).X")
}

func checkMethodToFunc(t *testing.T, pkg *gogen.Package, typ types.Type, name, code string) {
	t.Helper()
	ret, err := pkg.MethodToFunc(typ, name)
	if err != nil {
		t.Fatal("MethodToFunc failed:", err)
	}
	if _, isPtr := typ.(*types.Pointer); isPtr {
		if recv := ret.Type.(*types.Signature).Params().At(0); !types.Identical(recv.Type(), typ) {
			t.Fatalf("MethodToFunc: ResultType: %v, Expected: %v\n", recv.Type(), typ)
		}
	}
	if v := goxdbg.Format(pkg.Fset, ret.Val); v != code {
		t.Fatalf("MethodToFunc:\nResult:\n%s\nExpected:\n%s\n", v, code)
	}
}

func TestTypeAsParamsFunc(t *testing.T) {
	const src = `package foo

const XGoPackage = true

type basetype interface {
	int | string
}

func XGox_Bar[T basetype](name string) {
}

func XGox_Row__0[T basetype](name string) {
}

func XGox_Row__1[Array any](v int) {
}

type Table struct {
}

func XGot_Table_XGox_Col__0[T basetype](p *Table, name string) {
}

func XGot_Table_XGox_Col__1[Array any](p *Table, v int) {
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "test")
	foo := pkg.Import("foo")
	objTable := foo.Ref("Table")
	typ := objTable.Type().(*types.Named)
	tyInt := types.Typ[types.Int]

	cb := pkg.NewFunc(nil, "Example", nil, nil, false).BodyStart(pkg).
		NewVar(types.NewPointer(typ), "tbl")
	_, err = cb.VarVal("tbl").Member("col", 0, gogen.MemberFlagMethodAlias)
	if err != nil {
		t.Fatal("tbl.Member(col):", err)
	}
	cb.Typ(tyInt).Val("bar").Call(2).EndStmt().
		Val(foo.Ref("Bar")).Typ(tyInt).Val("1").Call(2).EndStmt().
		Val(foo.Ref("Row")).Typ(tyInt).Val(1, source("1")).Call(2).EndStmt().
		End()

	domTest(t, pkg, `package test

import "foo"

func Example() {
	var tbl *foo.Table
	foo.XGot_Table_XGox_Col__0[int](tbl, "bar")
	foo.XGox_Bar[int]("1")
	foo.XGox_Row__1[int](1)
}
`)
}

// TestTypeAsParamsInferableTail tests that when an XGox_ function has both
// non-inferable and inferable TypeParams, passing only the non-inferable type
// arguments (as leading TypeType args) causes the rest to be inferred from
// the value arguments rather than causing an error.
func TestTypeAsParamsInferableTail(t *testing.T) {
	const src = `package conv

const XGoPackage = true

// XGox_As has one non-inferable TypeParam (T, only in return position)
// and no inferable TypeParams.
func XGox_As[T any](src any) (T, error) {
	panic("not implemented")
}

// XGox_Convert has one non-inferable TypeParam (To, only in return position)
// and one inferable TypeParam (From, appears in the parameter list).
func XGox_Convert[To any, From any](src From) To {
	panic("not implemented")
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("conv", "conv.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	conv := pkg.Import("conv")

	tyInt := types.Typ[types.Int]
	tyString := types.Typ[types.String]
	tyAny := types.NewInterfaceType(nil, nil).Complete()

	// conv.As(int, rawValue) => conv.XGox_As[int](rawValue)
	// One explicit TypeType arg (int), no inferable TypeParams.
	rawVal := pkg.NewParam(token.NoPos, "rawValue", tyAny, false)
	pkg.NewFunc(nil, "Example1", types.NewTuple(rawVal), nil, false).BodyStart(pkg).
		Val(conv.Ref("As")).Typ(tyInt).VarVal("rawValue").Call(2).EndStmt().
		End()

	// conv.Convert(int, someStr) => conv.XGox_Convert[int, string](someStr)
	// One explicit TypeType arg (int = To), From is inferred from the string arg.
	strVal := pkg.NewParam(token.NoPos, "someStr", tyString, false)
	pkg.NewFunc(nil, "Example2", types.NewTuple(strVal), nil, false).BodyStart(pkg).
		Val(conv.Ref("Convert")).Typ(tyInt).VarVal("someStr").Call(2).EndStmt().
		End()

	domTest(t, pkg, `package main

import "conv"

func Example1(rawValue interface{}) {
	conv.XGox_As[int](rawValue)
}
func Example2(someStr string) {
	conv.XGox_Convert[int, string](someStr)
}
`)
}

func TestCheckXGoPkg(t *testing.T) {
	const src = `package foo

import "io"

const XGoPackage = "io"

type basetype interface {
	int | string
}

func XGox_Bar[T basetype](name string) {
}

func XGox_Row__0[T basetype](name string) {
}

func XGox_Row__1[Array any](v int) {
}

type EmbIntf interface {
	io.Reader
	Close()
}

type Table struct {
	EmbIntf
	N int
	b string
}

func XGot_Table_XGox_Col__0[T basetype](p *Table, name string) {
}

func XGot_Table_XGox_Col__1[Array any](p *Table, v int) {
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "test")
	foo := pkg.Import("foo")
	objTable := foo.Ref("Table")
	typ := objTable.Type().(*types.Named)
	tyInt := types.Typ[types.Int]

	typSlice := types.NewSlice(types.NewPointer(typ))
	typMap := types.NewMap(types.Typ[types.String], typSlice)

	args := types.NewTuple(types.NewParam(0, pkg.Types, "tbls", typMap))
	cb := pkg.NewFunc(nil, "Example", args, nil, false).BodyStart(pkg)
	_, err = cb.VarVal("tbls").Val("Hi").Index(1, 0).Val(0).Index(1, 0).Member("col", 0, gogen.MemberFlagMethodAlias)
	if err != nil {
		t.Fatal("tbl.Member(col):", err)
	}
	cb.Typ(tyInt).Val("bar").Call(2).EndStmt().
		Val(foo.Ref("Bar")).Typ(tyInt).Val("1").Call(2).EndStmt().
		Val(foo.Ref("Row")).Typ(tyInt).Val(1, source("1")).Call(2).EndStmt().
		End()

	typChan := types.NewChan(types.SendRecv, typSlice)
	typArray := types.NewArray(typChan, 2)
	args = types.NewTuple(types.NewParam(0, pkg.Types, "", typArray))
	pkg.NewFunc(nil, "Create", args, nil, false).BodyStart(pkg).End()

	domTest(t, pkg, `package test

import "foo"

const XGoPackage = "foo"

func Example(tbls map[string][]*foo.Table) {
	foo.XGot_Table_XGox_Col__0[int](tbls["Hi"][0], "bar")
	foo.XGox_Bar[int]("1")
	foo.XGox_Row__1[int](1)
}
func Create([2]chan []*foo.Table) {
}
`)
}

func TestOverloadNamed(t *testing.T) {
	const src = `package foo

const XGoPackage = true

type M = map[string]any

type basetype interface {
	string | int | bool | float64
}

type Var__0[T basetype] struct {
	val T
}

type Var__1[T map[string]any] struct {
	val T
}

func XGox_Var_Cast__0[T basetype]() *Var__0[T] {
	return new(Var__0[T])
}

func XGox_Var_Cast__1[T map[string]any]() *Var__1[T] {
	return new(Var__1[T])
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	scope := pkgRef.Types.Scope()
	log.Println("==> Lookup", scope.Lookup("Var__0"))
	objVar := pkgRef.Ref("Var")
	typ := objVar.Type()
	on, ok := gogen.CheckOverloadNamed(typ)
	if !ok {
		t.Fatal("TestOverloadNamed: not TyOverloadNamed?")
	}
	if on.Types[0].TypeParams() == nil {
		t.Fatal("TestOverloadNamed: not generic")
	}

	tyInt := types.Typ[types.Int]
	tyM := pkgRef.Ref("M").Type()
	ty1 := pkg.Instantiate(typ, []types.Type{tyInt})
	ty2 := pkg.Instantiate(typ, []types.Type{tyM})
	pkg.NewTypeDefs().NewType("t1", nil).InitType(pkg, ty1)
	pkg.NewTypeDefs().NewType("t2", nil).InitType(pkg, ty2)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(objVar).Typ(tyInt).Call(1).EndStmt().
		Val(objVar).Typ(tyM).Call(1).EndStmt().
		End()

	domTest(t, pkg, `package main

import "foo"

type t1 foo.Var__0[int]
type t2 foo.Var__1[foo.M]

func main() {
	foo.XGox_Var_Cast__0[int]()
	foo.XGox_Var_Cast__1[foo.M]()
}
`)

	func() {
		defer func() {
			if e := recover(); e == nil {
				t.Fatal("TestOverloadNamed failed: no error?")
			}
		}()
		ty3 := pkg.Instantiate(on, []types.Type{gogen.TyByte})
		pkg.NewTypeDefs().NewType("t3", nil).InitType(pkg, ty3)
	}()
	func() {
		defer func() {
			if e := recover(); e != nil && e.(error).Error() != "-: 1 (type untyped int) is not a type" {
				t.Fatal("TestOverloadNamed failed:", e)
			}
		}()
		pkg.NewFunc(nil, "bar", nil, nil, false).BodyStart(pkg).
			Val(objVar).Val(1, source("1")).Call(1).EndStmt().
			End()
	}()
}

func TestInstantiate(t *testing.T) {
	const src = `package foo

type Data[T any] struct {
	v T
}

type sliceOf[E any] interface {
	~[]E
}

type Slice[S sliceOf[T], T any] struct {
	Data S
}

func (p *Slice[S, T]) Append(t ...T) S {
	p.Data = append(p.Data, t...)
	return p.Data
}

type (
	DataInt = Data[int]
	SliceInt = Slice[[]int,int]
)
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tyData := pkgRef.Ref("Data").Type()
	tyInt := types.Typ[types.Int]
	tyInvalid := types.Typ[types.Invalid]
	tySlice := pkgRef.Ref("Slice").Type()
	if ret := pkg.Instantiate(tyData, []types.Type{tyInt}); ret == tyInvalid {
		t.Fatal("TestInstantiate failed: pkg.Instantiate")
	}
	func() {
		defer func() {
			if e := recover(); e.(error).Error() != "-: int is not a generic type" {
				t.Fatal("TestInstantiate failed:", e)
			}
		}()
		pkg.Instantiate(tyInt, nil)
	}()
	func() {
		defer func() {
			if e := recover(); e == nil {
				t.Fatal("TestInstantiate failed: no error?")
			}
		}()
		pkg.Instantiate(tySlice, []types.Type{tyInt})
	}()
}

func TestTypeParamsType(t *testing.T) {
	const src = `package foo

type Data[T any] struct {
	v T
}

type sliceOf[E any] interface {
	~[]E
}

type Slice[S sliceOf[T], T any] struct {
	Data S
}

func (p *Slice[S, T]) Append(t ...T) S {
	p.Data = append(p.Data, t...)
	return p.Data
}

type (
	DataInt = Data[int]
	SliceInt = Slice[[]int,int]
)
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tySlice := pkgRef.Ref("Slice").Type()
	tySliceInt := pkgRef.Ref("SliceInt").Type()
	tyData := pkgRef.Ref("Data").Type()
	tyDataInt := pkgRef.Ref("DataInt").Type()
	tyInt := types.Typ[types.Int]
	tyIntSlice := types.NewSlice(tyInt)

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(types.NewPointer(tyDataInt), "data").Typ(tyData).Typ(tyInt).Index(1, 0).Star().Val(nil).Call(1).EndInit(1).
		NewVarStart(types.NewPointer(tySliceInt), "slice").Typ(tySlice).Typ(tyIntSlice).Typ(tyInt).Index(2, 0).Star().Val(nil).Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

import "foo"

func main() {
	var data *foo.DataInt = (*foo.Data[int])(nil)
	var slice *foo.SliceInt = (*foo.Slice[[]int, int])(nil)
}
`)
}

func TestAliasTypeEx(t *testing.T) {
	pkg := newMainPackage()
	tparam := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T", nil), types.Universe.Lookup("any").Type())
	// type Box[T any] int
	box := pkg.NewTypeDefs().NewType("Box", []*gogen.TypeParam{tparam}).InitType(pkg, types.Typ[types.Int])
	// type BoxAlias[T any] = Box[T]
	aliasParam := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T", nil), types.Universe.Lookup("any").Type())
	boxT := pkg.Instantiate(box, []types.Type{aliasParam})
	alias := aliasTypeEx(pkg, "BoxAlias", boxT, []*gogen.TypeParam{aliasParam})
	if alias.TypeParams().Len() != 1 {
		t.Fatal("AliasTypeEx: type params not set")
	}
	// type IntAlias = int (no type params)
	aliasTypeEx(pkg, "IntAlias", types.Typ[types.Int], nil)
	domTest(t, pkg, `package main

type Box[T any] int
type BoxAlias[T any] = Box[T]
type IntAlias = int
`)
}

// TestSelfReferentialTypeParams covers a generic type whose definition refers
// back to itself with type arguments (a CRTP-style embedding). Because NewType
// binds the type parameters before the underlying type is built, the self
// reference `Node[T]` can be instantiated while constructing the struct body.
func TestSelfReferentialTypeParams(t *testing.T) {
	pkg := newMainPackage()
	tparam := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T", nil), types.Universe.Lookup("any").Type())
	decl := pkg.NewTypeDefs().NewType("Node", []*gogen.TypeParam{tparam})
	named := decl.Type()
	// The named type already carries its type parameter, so Node[T] instantiates.
	self := pkg.Instantiate(named, []types.Type{tparam})
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "next", types.NewPointer(self), false),
		types.NewField(token.NoPos, pkg.Types, "val", tparam, false),
	}
	decl.InitType(pkg, types.NewStruct(fields, nil))
	domTest(t, pkg, `package main

type Node[T any] struct {
	next *Node[T]
	val  T
}
`)
}

func TestTypeParamsFunc(t *testing.T) {
	const src = `package foo

type Number interface {
	~int | float64
}

func Sum[T Number](vec []T) T {
	var sum T
	for _, elt := range vec {
		sum = sum + elt
	}
	return sum
}

func At[T interface{ ~[]E }, E any](x T, i int) E {
	return x[i]
}

func Loader[T1 any, T2 any](p1 T1, p2 T2) T1 {
	return p1
}

func Add[T1 any, T2 ~int](v1 T1, v2 ...T2) (sum T2) {
	println(v1)
	for _, v := range v2 {
		sum += v
	}
	return sum
}

type Int []int
var MyInts = Int{1,2,3,4}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnSum := pkgRef.Ref("Sum")
	fnAt := pkgRef.Ref("At")
	fnLoader := pkgRef.Ref("Loader")
	fnAdd := pkgRef.Ref("Add")
	myInts := pkgRef.Ref("MyInts")
	tyInt := types.Typ[types.Int]
	tyString := types.Typ[types.String]
	tyIntSlice := types.NewSlice(tyInt)
	tyIntPointer := types.NewPointer(tyInt)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		VarRef(nil).Val(fnAt).Typ(tyIntSlice).Index(1, 0).Assign(1, 1).
		VarRef(nil).Val(fnSum).Typ(tyInt).Index(1, 0).Assign(1, 1).
		VarRef(nil).Val(fnLoader).Typ(tyInt).Typ(tyInt).Index(2, 0).Assign(1, 1).
		VarRef(nil).Val(fnAdd).Typ(tyString).Typ(tyInt).Index(2, 0).Assign(1, 1).
		NewVarStart(tyInt, "s1").Val(fnSum).Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).Call(1).EndInit(1).
		NewVarStart(tyInt, "s2").Val(fnSum).Typ(tyInt).Index(1, 0).Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).Call(1).EndInit(1).
		NewVarStart(tyInt, "v1").Val(fnAt).Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).Val(1).Call(2).EndInit(1).
		NewVarStart(tyInt, "v2").Val(fnAt).Typ(tyIntSlice).Index(1, 0).Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).Val(1).Call(2).EndInit(1).
		NewVarStart(tyInt, "v3").Val(fnAt).Typ(tyIntSlice).Typ(tyInt).Index(2, 0).Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).Val(1).Call(2).EndInit(1).
		NewVarStart(tyInt, "n1").Val(fnAdd).Val("hello").Val(1).Val(2).Val(3).Call(4).EndInit(1).
		NewVarStart(tyInt, "n2").Val(fnAdd).Typ(tyString).Index(1, 0).Val("hello").Val(1).Val(2).Val(3).Call(4).EndInit(1).
		NewVarStart(tyInt, "n3").Val(fnAdd).Typ(tyString).Typ(tyInt).Index(2, 0).Val("hello").Val(1).Val(2).Val(3).Call(4).EndInit(1).
		NewVarStart(tyInt, "n4").Val(fnAdd).Val("hello").Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).CallWith(2, 0, gogen.InstrFlagEllipsis).EndInit(1).
		NewVarStart(tyInt, "n5").Val(fnAdd).Val("hello").Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).CallWith(2, 0, gogen.InstrFlagEllipsis).EndInit(1).
		NewVarStart(tyInt, "n6").Val(fnAdd).Typ(tyString).Index(1, 0).Val("hello").Val(myInts).CallWith(2, 0, gogen.InstrFlagEllipsis).EndInit(1).
		NewVarStart(tyInt, "n7").Val(fnAdd).Typ(tyString).Typ(tyInt).Index(2, 0).Val("hello").Val(1).Val(2).Val(3).SliceLit(tyIntSlice, 3).CallWith(2, 0, gogen.InstrFlagEllipsis).EndInit(1).
		NewVarStart(tyIntPointer, "p1").Val(fnLoader).Typ(tyIntPointer).Index(1, 0).Val(nil).Val(1).Call(2).EndInit(1).
		NewVarStart(tyIntPointer, "p2").Val(fnLoader).Typ(tyIntPointer).Typ(tyInt).Index(2, 0).Val(nil).Val(1).Call(2).EndInit(1).
		End()
	domTest(t, pkg, `package main

import "foo"

func main() {
	_ = foo.At[[]int]
	_ = foo.Sum[int]
	_ = foo.Loader[int, int]
	_ = foo.Add[string, int]
	var s1 int = foo.Sum([]int{1, 2, 3})
	var s2 int = foo.Sum[int]([]int{1, 2, 3})
	var v1 int = foo.At([]int{1, 2, 3}, 1)
	var v2 int = foo.At[[]int]([]int{1, 2, 3}, 1)
	var v3 int = foo.At[[]int, int]([]int{1, 2, 3}, 1)
	var n1 int = foo.Add("hello", 1, 2, 3)
	var n2 int = foo.Add[string]("hello", 1, 2, 3)
	var n3 int = foo.Add[string, int]("hello", 1, 2, 3)
	var n4 int = foo.Add("hello", []int{1, 2, 3}...)
	var n5 int = foo.Add("hello", []int{1, 2, 3}...)
	var n6 int = foo.Add[string]("hello", foo.MyInts...)
	var n7 int = foo.Add[string, int]("hello", []int{1, 2, 3}...)
	var p1 *int = foo.Loader[*int](nil, 1)
	var p2 *int = foo.Loader[*int, int](nil, 1)
}
`)
}

func TestTypeParamsErrorInstantiate(t *testing.T) {
	const src = `package foo

type Number interface {
	~int | float64
}

func Sum[T Number](vec []T) T {
	var sum T
	for _, elt := range vec {
		sum = sum + elt
	}
	return sum
}

var	SumInt = Sum[int]
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}

	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnSum := pkgRef.Ref("Sum")
	tyUint := types.Typ[types.Uint]

	var msg string
	switch runtime.Version()[:6] {
	case "go1.18":
		msg = `./foo.gop:5:40: uint does not implement foo.Number`
	case "go1.19":
		msg = `./foo.gop:5:40: uint does not implement foo.Number (uint missing in ~int | float64)`
	default:
		msg = `./foo.gop:5:40: uint does not satisfy foo.Number (uint missing in ~int | float64)`
	}
	codeErrorTestEx(t, pkg, msg, func(pkg *gogen.Package) {
		pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
			DefineVarStart(0, "sum").Val(fnSum).Typ(tyUint).Index(1, 0, source(`foo.Sum[uint]`, 5, 40)).EndInit(1).
			End()
	})
}

func TestTypeParamsErrorMatch(t *testing.T) {
	const src = `package foo

func At[T interface{ ~[]E }, E any](x T, i int) E {
	return x[i]
}

var	AtInt = At[[]int]
`

	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}

	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnAt := pkgRef.Ref("At")
	tyAtInt := pkgRef.Ref("AtInt").Type()
	tyInt := types.Typ[types.Int]

	var msg string
	switch runtime.Version()[:6] {
	case "go1.18", "go1.19":
		msg = `./foo.gop:5:40: T does not match ~[]E`
	case "go1.20":
		msg = `./foo.gop:5:40: int does not match ~[]E`
	default:
		msg = `./foo.gop:5:40: T (type int) does not satisfy interface{~[]E}`
	}
	codeErrorTestEx(t, pkg, msg, func(pkg *gogen.Package) {
		pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
			NewVarStart(tyAtInt, "at").Val(fnAt).Typ(tyInt).Index(1, 0, source(`foo.At[int]`, 5, 40)).EndInit(1).
			End()
	})
}

func isLeastGo(minor int64) bool {
	ver, err := strconv.ParseInt(runtime.Version()[4:6], 10, 0)
	return err == nil && ver >= minor
}

func TestTypeParamsErrInferFunc(t *testing.T) {
	const src = `package foo

func Loader[T1 any, T2 any](p1 T1, p2 T2) T1 {
	return p1
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnLoader := pkgRef.Ref("Loader")
	tyInt := types.Typ[types.Int]
	var msg string
	if isLeastGo(24) {
		msg = `./foo.gop:5:40: cannot infer T2 (declared at foo.go:3:21)`
	} else {
		msg = `./foo.gop:5:40: cannot infer T2 (foo.go:3:21)`
	}
	codeErrorTestEx(t, pkg, msg,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "v1").Val(fnLoader).Typ(tyInt).Index(1, 0, source(`v1 := foo.Loader[int]`, 5, 40)).EndInit(1).
				End()
		})
}

func TestTypeParamsErrArgumentsParameters1(t *testing.T) {
	const src = `package foo

type Data[T1 any, T2 any] struct {
	v1 T1
	v2 T2
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tyData := pkgRef.Ref("Data").Type()
	tyInt := types.Typ[types.Int]
	msg := `./foo.gop:5:40: got 1 type arguments but foo.Data[T1, T2 any] has 2 type parameters`
	if isLeastGo(27) {
		msg = `./foo.gop:5:40: cannot instantiate foo.Data[T1, T2 any]: got 1 type arguments but have 2 type parameters`
	}
	codeErrorTestEx(t, pkg, msg,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "v1").Typ(tyData).Typ(tyInt).Index(1, 0, source(`foo.Data[int]`, 5, 40)).Star().Val(nil).Call(1).EndInit(1).
				End()
		})
}

func TestTypeParamsErrArgumentsParameters2(t *testing.T) {
	const src = `package foo

type Data[T1 any, T2 any] struct {
	v1 T1
	v2 T2
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tyData := pkgRef.Ref("Data").Type()
	tyInt := types.Typ[types.Int]
	msg := `./foo.gop:5:40: got 3 type arguments but foo.Data[T1, T2 any] has 2 type parameters`
	if isLeastGo(27) {
		msg = `./foo.gop:5:40: cannot instantiate foo.Data[T1, T2 any]: got 3 type arguments but have 2 type parameters`
	}
	codeErrorTestEx(t, pkg, msg,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "v1").Typ(tyData).Typ(tyInt).Typ(tyInt).Typ(tyInt).Index(3, 0, source(`foo.Data[int,int,int]`, 5, 40)).Star().Val(nil).Call(1).EndInit(1).
				End()
		})
}

func TestTypeParamsErrArgumentsParameters3(t *testing.T) {
	const src = `package foo

func Test[T1 any, T2 any](t1 T1, t2 T2) {
	println(t1,t2)
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnTest := pkgRef.Ref("Test")
	tyInt := types.Typ[types.Int]
	msg := `./foo.gop:5:40: got 3 type arguments but func[T1, T2 any](t1 T1, t2 T2) has 2 type parameters`
	if isLeastGo(27) {
		msg = `./foo.gop:5:40: cannot instantiate func[T1, T2 any](t1 T1, t2 T2): got 3 type arguments but have 2 type parameters`
	}
	codeErrorTestEx(t, pkg, msg,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnTest).Typ(tyInt).Typ(tyInt).Typ(tyInt).Index(3, 0, source(`foo.Test[int,int,int]`, 5, 40)).Val(1).Val(1).Call(2).EndStmt().
				End()
		})
}

func TestTypeParamsErrCallArguments1(t *testing.T) {
	const src = `package foo

func Test[T1 any, T2 any](t1 T1, t2 T2) {
	println(t1,t2)
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnTest := pkgRef.Ref("Test")
	codeErrorTestEx(t, pkg, `./foo.gop:5:40: not enough arguments in call to foo.Test
	have (untyped int)
	want (T1, T2)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnTest).Val(1).CallWith(1, 0, 0, source("foo.Test(1)", 5, 40)).EndStmt().
				End()
		})
}

func TestTypeParamsErrCallArguments2(t *testing.T) {
	const src = `package foo

func Test[T1 any, T2 any](t1 T1, t2 T2) {
	println(t1,t2)
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnTest := pkgRef.Ref("Test")

	codeErrorTestEx(t, pkg, `./foo.gop:5:40: too many arguments in call to foo.Test
	have (untyped int, untyped int, untyped int)
	want (T1, T2)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnTest).Val(1).Val(2).Val(3).CallWith(3, 0, 0, source("foo.Test(1,2,3)", 5, 40)).EndStmt().
				End()
		})
}

func TestTypeParamsErrCallArguments3(t *testing.T) {
	const src = `package foo

func Test[T1 any, T2 any]() {
	var t1 T1
	var t2 T2
	println(t1,t2)
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnTest := pkgRef.Ref("Test")
	codeErrorTestEx(t, pkg, `./foo.gop:5:40: too many arguments in call to foo.Test
	have (untyped int, untyped int)
	want ()`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnTest).Val(1).Val(2).CallWith(2, 0, 0, source("foo.Test(1,2)", 5, 40)).EndStmt().
				End()
		})
}

func TestGenericCallMultipleValues(t *testing.T) {
	const src = `package fixture

type Item struct{ Value int }

func Pair() (int, int) { return 1, 2 }
func NamedPair() (struct{ Value int }, Item) { return Item{}, Item{} }
func First[T any](a, b T) T { return a }
func FirstVariadic[T any](values ...T) T { return values[0] }
func Tail[T, U any](first T, rest ...U) U { return rest[0] }

var WantInt = First(Pair())
var WantNamed = FirstVariadic(NamedPair())
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		callee  string
		arg     string
		want    string
		partial bool
	}{
		{name: "Fixed", callee: "First", arg: "Pair", want: "WantInt"},
		{name: "Variadic", callee: "FirstVariadic", arg: "Pair", want: "WantInt"},
		{name: "VariadicNamedTail", callee: "FirstVariadic", arg: "NamedPair", want: "WantNamed"},
		{name: "PartiallyInstantiated", callee: "Tail", arg: "Pair", want: "WantInt", partial: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkg := gt.NewPackage("", "main")
			fixture := pkg.Import("fixture")
			cb := pkg.CB().Val(fixture.Ref(tt.callee))
			callee := "fixture." + tt.callee
			if tt.partial {
				cb.Typ(types.Typ[types.Int]).Index(1, 0)
				callee += "[int]"
			}
			arg := "fixture." + tt.arg + "()"
			cb.Val(fixture.Ref(tt.arg)).Call(0)
			if err := cb.CallWithEx(1, 0, 0); err != nil {
				t.Fatal(err)
			}
			result := cb.Get(-1)
			wantType := fixture.Ref(tt.want).Type()
			if !types.Identical(result.Type, wantType) {
				t.Fatalf("result type = %v, want %v", result.Type, wantType)
			}
			wantCall := callee + "(" + arg + ")"
			if call := types.ExprString(result.Val); call != wantCall {
				t.Fatalf("call = %s, want %s", call, wantCall)
			}
		})
	}
}

func TestGenericCallVariadicInference(t *testing.T) {
	const src = `package fixture

func Collect[T any](values ...T) T { return values[0] }
func Head[T any](first T, rest ...T) T { return first }

var WantRune = Collect(1, 'a')
var WantInt = Head(1)
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, callee string
		args         []any
		want         string
	}{
		{"MixedConstants", "Collect", []any{1, 'a'}, "WantRune"},
		{"EmptyTail", "Head", []any{1}, "WantInt"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkg := gt.NewPackage("", "main")
			fixture := pkg.Import("fixture")
			cb := pkg.CB().Val(fixture.Ref(tt.callee))
			for _, arg := range tt.args {
				cb.Val(arg)
			}
			if err := cb.CallWithEx(len(tt.args), 0, 0); err != nil {
				t.Fatal(err)
			}
			got := cb.Get(-1).Type
			if want := fixture.Ref(tt.want).Type(); !types.Identical(got, want) {
				t.Fatalf("result type = %v, want %v", got, want)
			}
		})
	}
}

func TestGenericFunctionArgument(t *testing.T) {
	const src = `package fixture

type Callback struct{ F func(int) int }
func Callback_Init(f func(int) int) Callback { return Callback{f} }
func Use(c Callback) {}
func UseAny(v any) {}
func UseVariadic(f func(int, ...int) int) {}
func Id[T any](x T) T { return x }
func Head[T any](x T, rest ...T) T { return x }
func Wrong[T any](x T) string { return "" }
func WithSlice[T any](x T, rest []T) T { return x }
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, callee, arg, want string
	}{
		{"Initializer", "Use", "Id", "fixture.Use(fixture.Callback_Init(fixture.Id[int]))"},
		{"Variadic", "UseVariadic", "Head", "fixture.UseVariadic(fixture.Head[int])"},
		{"WrongResult", "Use", "Wrong", ""},
		{"WrongArity", "Use", "Head", ""},
		{"NonVariadic", "UseVariadic", "WithSlice", ""},
		{"NoTargetSignature", "UseAny", "Id", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkg := gt.NewPackage("", "main")
			fixture := pkg.Import("fixture")
			cb := pkg.CB().Val(fixture.Ref(tt.callee)).Val(fixture.Ref(tt.arg))
			err := cb.CallWithEx(1, 0, 0)
			if tt.want == "" {
				if _, ok := err.(*gogen.MatchError); !ok {
					t.Fatalf("call error = %v, want a type mismatch", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := types.ExprString(cb.Get(-1).Val); got != tt.want {
				t.Fatalf("call = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestGenericCallConstraintErrorRange(t *testing.T) {
	const src = `package fixture

func Pair() (int, int) { return 1, 2 }
func UseString[A ~string, B any](a A, b B) {}
func UseStringOrBool[A ~string | ~bool, B any](a A, b B) {}
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"UseString", "UseStringOrBool"} {
		t.Run(name, func(t *testing.T) {
			pkg := gt.NewPackage("", "main")
			fixture := pkg.Import("fixture")
			callee := source("fixture."+name+"[int]", 2, 2)
			arg := source("fixture.Pair()", 2, 34)
			cb := pkg.CB().Val(fixture.Ref(name)).Typ(types.Typ[types.Int]).Index(1, 0, callee).
				Val(fixture.Ref("Pair")).CallWith(0, 0, 0, arg)
			defer func() {
				err := recover()
				codeErr, ok := err.(*gogen.CodeError)
				if !ok || !strings.Contains(codeErr.Msg, "does not satisfy") {
					t.Fatalf("call error = %v, want a constraint error", err)
				}
				if codeErr.Pos != callee.Pos() || codeErr.End != callee.End() {
					t.Fatalf("error range = %v:%v, want %v:%v", codeErr.Pos, codeErr.End, callee.Pos(), callee.End())
				}
			}()
			cb.CallWith(1, 0, 0, source("fixture."+name+"[int](fixture.Pair())", 2, 2))
		})
	}
}

func TestGenericCallInvalidArgument(t *testing.T) {
	const src = `package fixture

func Pair() (int, int) { return 1, 2 }
func Empty() {}
func Use[T any](values ...T) {}
func UseFixed[T any](value T) {}
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		arg   string
		count int
		flags gogen.InstrFlags
		want  string
	}{
		{name: "TupleWithAnotherArgument", arg: "Pair", count: 2, want: "multiple values"},
		{name: "TupleWithEllipsis", arg: "Pair", count: 1, flags: gogen.InstrFlagEllipsis, want: "multiple values"},
		{name: "NoValue", arg: "Empty", count: 1, want: "no value"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkg := gt.NewPackage("", "main")
			fixture := pkg.Import("fixture")
			cb := pkg.CB().Val(fixture.Ref("Use"))
			if tt.count == 2 {
				cb.Val(1)
			}
			arg := source("fixture."+tt.arg+"()", 2, 14)
			cb.Val(fixture.Ref(tt.arg)).CallWith(0, 0, 0, arg)
			err := cb.CallWithEx(tt.count, 0, tt.flags, source("fixture.Use", 2, 2))
			codeErr, ok := err.(*gogen.CodeError)
			if !ok || !strings.Contains(codeErr.Msg, tt.want) {
				t.Fatalf("call error = %v, want %q", err, tt.want)
			}
			if codeErr.Pos != arg.Pos() || codeErr.End != arg.End() {
				t.Fatalf("error range = %v:%v, want %v:%v", codeErr.Pos, codeErr.End, arg.Pos(), arg.End())
			}
		})
	}
	t.Run("EllipsisForFixed", func(t *testing.T) {
		pkg := gt.NewPackage("", "main")
		fixture := pkg.Import("fixture")
		slice := types.NewVar(token.NoPos, nil, "values", types.NewSlice(types.Typ[types.Int]))
		call := source("fixture.UseFixed", 2, 2)
		err := pkg.CB().Val(fixture.Ref("UseFixed")).Val(slice).CallWithEx(1, 0, gogen.InstrFlagEllipsis, call)
		codeErr, ok := err.(*gogen.CodeError)
		if !ok || !strings.Contains(codeErr.Msg, "cannot use ... in call to non-variadic") {
			t.Fatalf("call error = %v, want an ellipsis error", err)
		}
		if codeErr.Pos != call.Pos() || codeErr.End != call.End() {
			t.Fatalf("error range = %v:%v, want %v:%v", codeErr.Pos, codeErr.End, call.Pos(), call.End())
		}
	})
}

func TestGenericCallReflectType(t *testing.T) {
	const src = `package fixture

import "reflect"

func TypesOf[T any](first reflect.Type, value T, rest ...reflect.Type) T { return value }
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name string
		rest string
	}{
		{name: "EmptyTail"},
		{name: "TypeExpressionInTail", rest: ", reflect.TypeFor[string]()"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkg := gt.NewPackage("", "main")
			fn := pkg.Import("fixture").Ref("TypesOf")
			cb := pkg.CB().Val(fn).Typ(types.Typ[types.Int]).Val(1)
			n := 2
			if tt.rest != "" {
				cb.Typ(types.Typ[types.String])
				n++
			}
			if err := cb.CallWithEx(n, 0, 0); err != nil {
				t.Fatal(err)
			}
			result := cb.Get(-1)
			if !types.Identical(result.Type, types.Typ[types.Int]) {
				t.Fatalf("result type = %v, want int", result.Type)
			}
			want := "fixture.TypesOf(reflect.TypeFor[int](), 1" + tt.rest + ")"
			if call := types.ExprString(result.Val); call != want {
				t.Fatalf("call = %s, want %s", call, want)
			}
		})
	}
}

func TestGenericCallInferredReflectType(t *testing.T) {
	const src = `package fixture

import "reflect"

func Both[T any](first, second T) T { return first }
func Variadic[T any](first T, rest ...T) T { return first }
func Tail[T any](rest ...T) T { return rest[0] }
func TypeValue() reflect.Type { return reflect.TypeFor[string]() }
`
	gt := newGoxTest()
	if _, err := gt.LoadGoPackage("fixture", "fixture.go", src); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		callee    string
		typeFirst bool
		wantArgs  string
	}{
		{"Both", true, "reflect.TypeFor[int](), fixture.TypeValue()"},
		{"Variadic", false, "fixture.TypeValue(), reflect.TypeFor[int]()"},
		{"Tail", true, "reflect.TypeFor[int](), fixture.TypeValue()"},
	} {
		t.Run(tt.callee, func(t *testing.T) {
			pkg := gt.NewPackageEx("", "main", &gogen.Config{
				Fset:            gt.fset,
				Importer:        gt.imp,
				CanImplicitCast: func(*gogen.Package, types.Type, types.Type, *gogen.Element) bool { return false },
			})
			fixture := pkg.Import("fixture")
			cb := pkg.CB().Val(fixture.Ref(tt.callee))
			intType := types.Typ[types.Int]
			if tt.typeFirst {
				cb.Typ(intType).Val(fixture.Ref("TypeValue")).Call(0)
			} else {
				cb.Val(fixture.Ref("TypeValue")).Call(0).Typ(intType)
			}
			if err := cb.CallWithEx(2, 0, 0); err != nil {
				t.Fatal(err)
			}
			result := cb.Get(-1)
			reflectType := pkg.Import("reflect").Ref("Type").Type()
			if !types.Identical(result.Type, reflectType) {
				t.Fatalf("result type = %v, want %v", result.Type, reflectType)
			}
			want := "fixture." + tt.callee + "(" + tt.wantArgs + ")"
			if call := types.ExprString(result.Val); call != want {
				t.Fatalf("call = %s, want %s", call, want)
			}
		})
	}

	t.Run("NonReflectTarget", func(t *testing.T) {
		pkg := gt.NewPackage("", "main")
		arg := source("int", 2, 19)
		cb := pkg.CB().Val(pkg.Import("fixture").Ref("Both")).Val(1).Typ(types.Typ[types.Int], arg)
		err := cb.CallWithEx(2, 0, 0, source("fixture.Both", 2, 2))
		codeErr, ok := err.(*gogen.CodeError)
		if !ok || codeErr.Msg != "type int is not an expression" {
			t.Fatalf("call error = %v, want a type expression error", err)
		}
		if codeErr.Pos != arg.Pos() || codeErr.End != arg.End() {
			t.Fatalf("error range = %v:%v, want %v:%v", codeErr.Pos, codeErr.End, arg.Pos(), arg.End())
		}
	})
}

func TestTypeParamsErrCallVariadicArguments1(t *testing.T) {
	const src = `package foo

func Add[T1 any, T2 ~int](v1 T1, v2 ...T2) (sum T2) {
	println(v1)
	for _, v := range v2 {
		sum += v
	}
	return sum
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnAdd := pkgRef.Ref("Add")

	codeErrorTestEx(t, pkg, `./foo.gop:5:40: not enough arguments in call to foo.Add
	have ()
	want (T1, ...T2)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnAdd).CallWith(0, 0, 0, source("foo.Add()", 5, 40)).EndStmt().
				End()
		})
}

func TestTypeParamsErrCallVariadicArguments2(t *testing.T) {
	const src = `package foo

func Add[T1 any, T2 ~int](v1 T1, v2 ...T2) (sum T2) {
	println(v1)
	for _, v := range v2 {
		sum += v
	}
	return sum
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnAdd := pkgRef.Ref("Add")
	var msg string
	if isLeastGo(24) {
		msg = `./foo.gop:5:40: cannot infer T2 (declared at foo.go:3:18)`
	} else {
		msg = `./foo.gop:5:40: cannot infer T2 (foo.go:3:18)`
	}
	codeErrorTestEx(t, pkg, msg,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnAdd).Val(1).CallWith(1, 0, 0, source("foo.Add(1)", 5, 40)).EndStmt().
				End()
		})
}

func TestTypeParamsErrorCall(t *testing.T) {
	const src = `package foo

type Number interface {
	~int | float64
}

func Sum[T Number](vec []T) T {
	var sum T
	for _, elt := range vec {
		sum = sum + elt
	}
	return sum
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnSum := pkgRef.Ref("Sum")
	tyUint := types.Typ[types.Uint]
	tyUintSlice := types.NewSlice(tyUint)

	var msg string
	switch runtime.Version()[:6] {
	case "go1.18":
		msg = `./foo.gop:5:40: uint does not implement foo.Number`
	case "go1.19":
		msg = `./foo.gop:5:40: uint does not implement foo.Number (uint missing in ~int | float64)`
	default:
		msg = `./foo.gop:5:40: uint does not satisfy foo.Number (uint missing in ~int | float64)`
	}
	codeErrorTestEx(t, pkg, msg, func(pkg *gogen.Package) {
		pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
			Val(fnSum).Val(1).Val(2).Val(3).SliceLit(tyUintSlice, 3).CallWith(1, 0, 0, source(`foo.Sum([]uint{1,2,3})`, 5, 40)).EndInit(1).
			End()
	})
}

func TestTypeParamsErrorInferCall(t *testing.T) {
	const src = `package foo

func Loader[T1 any, T2 any](p1 T1, p2 T2) T1 {
	return p1
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnLoader := pkgRef.Ref("Loader")
	tyInt := types.Typ[types.Int]
	var msg string
	if isLeastGo(24) {
		msg = `./foo.gop:5:40: cannot infer T2 (declared at foo.go:3:21)`
	} else {
		msg = `./foo.gop:5:40: cannot infer T2 (foo.go:3:21)`
	}
	codeErrorTestEx(t, pkg, msg,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(fnLoader).Typ(tyInt).Index(1, 0, source(`foo.Loader[int]`, 5, 40)).Val(10).Val(nil).CallWith(2, 0, 0, source(`foo.Loader[int]`, 5, 40)).EndStmt().
				End()
		})
}

func TestTypeParamErrGenericType(t *testing.T) {
	const src = `package foo

type Data struct {
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tyData := pkgRef.Ref("Data").Type()
	tyInt := types.Typ[types.Int]
	codeErrorTestEx(t, pkg, `./foo.gop:5:40: foo.Data is not a generic type`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "v1").Typ(tyData).Typ(tyInt).Index(1, 0, source(`foo.Data[int]`, 5, 40)).Star().Val(nil).Call(1).EndInit(1).
				End()
		})
}

func TestTypeParamErrGenericType2(t *testing.T) {
	gt := newGoxTest()
	pkg := gt.NewPackage("", "main")
	tyInt := types.Typ[types.Int]
	tyString := types.Typ[types.String]

	codeErrorTestEx(t, pkg, `./foo.gop:5:40: string is not a generic type`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "v1").Typ(tyString).Typ(tyInt).Index(1, 0, source(`string[int]`, 5, 40)).Star().Val(nil).Call(1).EndInit(1).
				End()
		})
}

func TestTypeParamErrGenericFunc(t *testing.T) {
	const src = `package foo

func Loader(n int) string {
	return ""
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	fnLoader := pkgRef.Ref("Loader")
	tyInt := types.Typ[types.Int]

	codeErrorTestEx(t, pkg, `./foo.gop:5:40: invalid operation: cannot index foo.Loader (value of type func(n int) string)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "v1").Val(fnLoader).Typ(tyInt).Index(1, 0, source(`v1 := foo.Loader[int]`, 5, 40)).EndInit(1).
				End()
		})
}

func TestGenTypeParamsFunc(t *testing.T) {
	pkg := newMainPackage()
	ut1 := types.NewUnion([]*types.Term{types.NewTerm(true, types.Typ[types.Int]), types.NewTerm(false, types.Typ[types.Uint])})
	ut2 := types.NewUnion([]*types.Term{types.NewTerm(true, types.Typ[types.Int])})
	it := pkg.NewType("T").InitType(pkg, types.NewInterfaceType(nil, []types.Type{ut1}))
	tp1 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T1", nil), types.Universe.Lookup("any").Type())
	tp2 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T2", nil), ut2)
	tp3 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T3", nil), it)
	p1 := types.NewParam(token.NoPos, pkg.Types, "p1", tp1)
	p2 := types.NewParam(token.NoPos, pkg.Types, "p2", tp2)
	p3 := types.NewParam(token.NoPos, pkg.Types, "p3", tp3)
	sig := types.NewSignatureType(nil, nil, []*types.TypeParam{tp1, tp2, tp3}, types.NewTuple(p1, p2, p3), nil, false)
	fn1 := pkg.NewFuncDecl(token.NoPos, "test", sig)
	fn1.BodyStart(pkg).End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fn1).Val("hello").Val(100).Val(200).Call(3).EndStmt().
		Val(fn1).Typ(types.Typ[types.String]).Typ(types.Typ[types.Int]).Typ(types.Typ[types.Uint]).Index(3, 0).Val("hello").Val(100).Val(200).Call(3).EndStmt().
		Val(fn1).Typ(types.Typ[types.String]).Typ(types.Typ[types.Int]).Index(2, 0).Val("hello").Val(100).Val(200).Call(3).EndStmt().
		Val(fn1).Typ(types.Typ[types.String]).Index(1, 0).Val("hello").Val(100).Val(200).Call(3).EndStmt().
		End()

	domTest(t, pkg, `package main

type T interface {
	~int | uint
}

func test[T1 any, T2 ~int, T3 T](p1 T1, p2 T2, p3 T3) {
}
func main() {
	test("hello", 100, 200)
	test[string, int, uint]("hello", 100, 200)
	test[string, int]("hello", 100, 200)
	test[string]("hello", 100, 200)
}
`)
}

func TestTypeParamsConstraintImports(t *testing.T) {
	for _, tt := range []struct {
		name     string
		typeName string
		alias    bool
		deleted  bool
		grouped  bool
		want     string
	}{
		{
			name:     "Named",
			typeName: "Values",
			want: `package example

import "cmp"

type Values[T cmp.Ordered] []T
`,
		},
		{
			name:     "Alias",
			typeName: "Values",
			alias:    true,
			want: `package example

import "cmp"

type Values[T cmp.Ordered] = []T
`,
		},
		{
			name:     "RenamedImport",
			typeName: "cmp",
			want: `package example

import cmp1 "cmp"

type cmp[T cmp1.Ordered] []T
`,
		},
		{
			name:     "Deleted",
			typeName: "Values",
			deleted:  true,
			want:     "package example\n",
		},
		{
			name:     "DeletedFromGroup",
			typeName: "Values",
			deleted:  true,
			grouped:  true,
			want:     "package example\n\ntype Remaining int\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.alias && !isLeastGo(24) {
				t.Skip("generic type aliases require Go 1.24")
			}
			gt := newGoxTest()
			pkg := gt.NewPackage("example", "example")
			pkg.Import("fmt")
			constraint := pkg.Import("cmp").Ref("Ordered").Type()
			param := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T", nil), constraint)
			underlying := types.NewSlice(param)
			defs := pkg.NewTypeDefs()
			decl := defs.NewType(tt.typeName, []*gogen.TypeParam{param})
			if tt.alias {
				decl.AliasType(pkg, underlying)
			} else {
				decl.InitType(pkg, underlying)
			}
			if tt.deleted {
				decl.Delete()
			}
			if tt.grouped {
				defs.NewType("Remaining", nil).InitType(pkg, types.Typ[types.Int])
			}
			var out bytes.Buffer
			if err := gogen.WriteTo(&out, pkg); err != nil {
				t.Fatal(err)
			}
			if _, err := gt.LoadGoPackage("example", "generated.go", out.String()); err != nil {
				t.Fatalf("generated code does not type check: %v\n%s", err, out.String())
			}
			domTest(t, pkg, tt.want)
		})
	}
}

func TestGenTypeParamsType(t *testing.T) {
	pkg := newMainPackage()
	ut := types.NewUnion([]*types.Term{types.NewTerm(true, types.Typ[types.Int]), types.NewTerm(false, types.Typ[types.Uint])})
	it := pkg.NewType("T").InitType(pkg, types.NewInterfaceType(nil, []types.Type{ut}))

	// type M
	mp1 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T", nil), ut)
	mp2 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T", nil), ut)
	mt1 := pkg.NewTypeDefs().NewType("M", []*gogen.TypeParam{mp1}).InitType(pkg, types.NewStruct(nil, nil))
	msig1 := types.NewSignatureType(types.NewVar(token.NoPos, pkg.Types, "m1", types.NewPointer(mt1)), []*types.TypeParam{mp2}, nil, nil, nil, false)
	mfn1 := pkg.NewFuncDecl(token.NoPos, "test", msig1)
	mfn1.BodyStart(pkg).End()

	// type S
	sp1 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T1", nil), types.Universe.Lookup("any").Type())
	sp2 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T2", nil), ut)
	sp3 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T3", nil), it)

	st := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, pkg.Types, "f1", sp1, false),
		types.NewField(token.NoPos, pkg.Types, "f2", sp2, false),
		types.NewField(token.NoPos, pkg.Types, "f3", sp3, false),
	}, nil)
	named := pkg.NewTypeDefs().NewType("S", []*gogen.TypeParam{sp1, sp2, sp3}).InitType(pkg, st)

	tp1 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T1", nil), types.Universe.Lookup("any").Type())
	tp2 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T2", nil), ut)
	tp3 := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "T3", nil), it)
	p1 := types.NewParam(token.NoPos, pkg.Types, "p1", tp1)
	p2 := types.NewParam(token.NoPos, pkg.Types, "p2", tp2)
	p3 := types.NewParam(token.NoPos, pkg.Types, "p3", tp3)

	sig := types.NewSignatureType(types.NewVar(token.NoPos, pkg.Types, "r1", types.NewPointer(named)), []*types.TypeParam{tp1, tp2, tp3}, nil, types.NewTuple(p1, p2, p3), nil, false)
	fn1 := pkg.NewFuncDecl(token.NoPos, "test", sig)
	fn1.BodyStart(pkg).End()

	inst, err := types.Instantiate(nil, named, []types.Type{types.Typ[types.String], types.Typ[types.Int], types.Typ[types.Uint]}, true)
	if err != nil {
		t.Fatal(err)
	}
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(token.NoPos, "s").StructLit(inst, 0, false).UnaryOp(token.AND).EndInit(1).
		Val(ctxRef(pkg, "s")).MemberVal("test", 0).Val("hello").Val(100).Val(200).Call(3, false).EndStmt().
		Val(pkg.Builtin().Ref("println")).Val(ctxRef(pkg, "s")).MemberVal("f1", 0).Call(1, false).EndStmt().
		End()

	domTest(t, pkg, `package main

type T interface {
	~int | uint
}
type M[T ~int | uint] struct {
}

func (m1 *M[T]) test() {
}

type S[T1 any, T2 ~int | uint, T3 T] struct {
	f1 T1
	f2 T2
	f3 T3
}

func (r1 *S[T1, T2, T3]) test(p1 T1, p2 T2, p3 T3) {
}
func main() {
	s := &S[string, int, uint]{}
	s.test("hello", 100, 200)
	println(s.f1)
}
`)
}

func TestTypeParamsArgumentsSignature(t *testing.T) {
	const src = `package foo

import "fmt"

func ListMap[X any, T any](x X, ar []T, fn func(v T) T, dump func(i int,x X, v T)) {
	for i, v := range ar {
		ar[i] = fn(v)
		dump(i, x, ar[i])
	}
}

func ListMapv[X any, T any](x X, ar []T, fn func(v T) T, dump ...func(i int,x X, v T)) {
	for i, v := range ar {
		ar[i] = fn(v)
		dump[0](i, x, ar[i])
	}
}


func Add[N ~int](x N) N {
	return x+x
}

func Dump[N any, X any, Y any](i N, x X, y Y) {
	fmt.Println(i, x, y)
}

func Dump2[X any, Y any](i int, x X, y Y) {
	fmt.Println(i, x, y)
}

var Numbers = []int{1,2,3,4}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	fooRef := pkg.Import("foo")
	pkg.NewFunc(nil, "_", nil, nil, false).BodyStart(pkg).
		Val(fooRef.Ref("ListMap")).
		Val(100).Val(fooRef.Ref("Numbers")).Val(fooRef.Ref("Add")).Val(fooRef.Ref("Dump")).
		Call(4).EndStmt().
		Val(fooRef.Ref("ListMap")).
		Val("a").Val(fooRef.Ref("Numbers")).Val(fooRef.Ref("Add")).Val(fooRef.Ref("Dump")).
		Typ(types.Typ[types.Int]).Index(1, 0).
		Call(4).EndStmt().
		Val(fooRef.Ref("ListMap")).
		Val("a").Val(fooRef.Ref("Numbers")).Val(fooRef.Ref("Add")).Val(fooRef.Ref("Dump2")).
		Call(4).EndStmt().
		End()
	pkg.NewFunc(nil, "_", nil, nil, false).BodyStart(pkg).
		Val(fooRef.Ref("ListMapv")).
		Val(100).Val(fooRef.Ref("Numbers")).Val(fooRef.Ref("Add")).Val(fooRef.Ref("Dump")). //.SliceLit(tyFuncList, 1).
		Val(fooRef.Ref("Dump")).
		Typ(types.Typ[types.Int]).Index(1, 0).
		Val(fooRef.Ref("Dump2")).
		Call(6, false).EndStmt().
		Val(fooRef.Ref("ListMapv")).
		Val("a").Val(fooRef.Ref("Numbers")).Val(fooRef.Ref("Add")).Val(fooRef.Ref("Dump")). //.SliceLit(tyFuncList, 1).
		Val(fooRef.Ref("Dump")).
		Typ(types.Typ[types.Int]).Index(1, 0).
		Val(fooRef.Ref("Dump2")).
		Call(6, false).EndStmt().
		End()
	domTest(t, pkg, `package main

import "foo"

func _() {
	foo.ListMap(100, foo.Numbers, foo.Add[int], foo.Dump[int, int, int])
	foo.ListMap("a", foo.Numbers, foo.Add[int], foo.Dump[int, string, int])
	foo.ListMap("a", foo.Numbers, foo.Add[int], foo.Dump2[string, int])
}
func _() {
	foo.ListMapv(100, foo.Numbers, foo.Add[int], foo.Dump[int, int, int], foo.Dump[int, int, int], foo.Dump2[int, int])
	foo.ListMapv("a", foo.Numbers, foo.Add[int], foo.Dump[int, string, int], foo.Dump[int, string, int], foo.Dump2[string, int])
}
`)
}

func TestAliasTypeParams(t *testing.T) {
	if !isLeastGo(24) {
		t.Skip()
	}
	const src = `package foo

type Set[T comparable] = map[T]int
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackageEx("", "main", &gogen.Config{
		Fset: gt.fset, Importer: gt.imp},
	)
	fooRef := pkg.Import("foo")
	fmtRef := pkg.Import("fmt")
	set := pkg.Instantiate(fooRef.Ref("Set").Type(), []types.Type{types.Typ[types.String]})
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(token.NoPos, "mset").
		Val(&ast.BasicLit{Kind: token.STRING, Value: `"hello"`}).Val(1).
		Val(&ast.BasicLit{Kind: token.STRING, Value: `"world"`}).Val(2).
		MapLit(set, 4).EndInit(1).
		Val(fmtRef.Ref("Println")).Val(ctxRef(pkg, "mset")).Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import (
	"fmt"
	"foo"
)

func main() {
	mset := foo.Set[string]{"hello": 1, "world": 2}
	fmt.Println(mset)
}
`)
}
