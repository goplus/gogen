//go:build !genjs

/*
Copyright 2021 The XGo Authors (xgo.dev)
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
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"log"
	"math/big"
	"os"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/goplus/gogen"
	"github.com/goplus/gogen/packages"
)

// aliasTypeEx mirrors the removed TypeDefs.AliasTypeEx, declaring a possibly
// generic type alias via NewType(name, tparams).AliasType(pkg, typ).
func aliasTypeEx(pkg *gogen.Package, name string, typ types.Type, tparams []*gogen.TypeParam, src ...ast.Node) *types.Alias {
	return pkg.NewTypeDefs().NewType(name, tparams, src...).AliasType(pkg, typ)
}

type importer struct {
	packages map[string]*types.Package
	imp      types.Importer
}

func (i *importer) Import(path string) (*types.Package, error) {
	if pkg, ok := i.packages[path]; ok {
		return pkg, nil
	}
	return i.imp.Import(path)
}

type goxTest struct {
	fset *token.FileSet
	imp  *importer
}

func newGoxTest() *goxTest {
	fset := token.NewFileSet()
	return &goxTest{
		fset: fset,
		imp: &importer{
			packages: make(map[string]*types.Package),
			imp:      packages.NewImporter(fset),
		},
	}
}

func (p *goxTest) LoadGoPackage(pkgPath string, filename string, src string) (*types.Package, error) {
	if src == "" {
		return p.imp.imp.Import(pkgPath)
	}
	f, err := parser.ParseFile(p.fset, filename, src, 0)
	if err != nil {
		return nil, err
	}
	conf := types.Config{Importer: p.imp}
	pkg, err := conf.Check(pkgPath, p.fset, []*ast.File{f}, nil)
	if err != nil {
		return nil, err
	}
	p.imp.packages[pkgPath] = pkg
	return pkg, nil
}

func (p *goxTest) NewPackage(pkgPath string, name string) *gogen.Package {
	conf := &gogen.Config{
		Fset:            p.fset,
		Importer:        p.imp,
		NodeInterpreter: nodeInterp{},
		DbgPositioner:   nodeInterp{},
	}
	return gogen.NewPackage(pkgPath, name, conf)
}

func (p *goxTest) NewPackageEx(pkgPath string, name string, conf *gogen.Config) *gogen.Package {
	return gogen.NewPackage(pkgPath, name, conf)
}

// ----------------------------------------------------------------------------

func TestRedupPkgIssue796(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Import("github.com/goplus/gogen/internal/builtin")
	builtin.EnsureImported()
	context := pkg.Import("context")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(context.Ref("WithTimeout")).
		Val(context.Ref("Background")).Call(0).
		Val(pkg.Import("time").Ref("Minute")).Call(2).EndStmt().
		End()
	domTest(t, pkg, `package main

import (
	"context"
	"time"
)

func main() {
	context.WithTimeout(context.Background(), time.Minute)
}
`)
}

func TestBTIMethod(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.NewChan(0, types.Typ[types.Int]), "a").
		NewVar(types.NewSlice(types.Typ[types.Int]), "b").
		NewVar(types.NewSlice(types.Typ[types.String]), "c").
		NewVar(types.Typ[types.Int64], "e").
		Val(fmt.Ref("Println")).VarVal("a").MemberVal("Len", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("b").MemberVal("Len", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("c").MemberVal("Len", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("c").MemberVal("Join", 0).Val(",").Call(1).Call(1).EndStmt().
		Val(fmt.Ref("Println")).Val("Hi").MemberVal("Len", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).Val("100").MemberVal("Int", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).Val("100").MemberVal("Uint64", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).Val(int64(100)).MemberVal("String", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).Val(1.34).MemberVal("String", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("e").Debug(
		func(cb *gogen.CodeBuilder) {
			cb.Member("string", 0, gogen.MemberFlagAutoProperty)
		}).Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import (
	"fmt"
	"strconv"
	"strings"
)

func main() {
	var a chan int
	var b []int
	var c []string
	var e int64
	fmt.Println(len(a))
	fmt.Println(len(b))
	fmt.Println(len(c))
	fmt.Println(strings.Join(c, ","))
	fmt.Println(len("Hi"))
	fmt.Println(strconv.Atoi("100"))
	fmt.Println(strconv.ParseUint("100", 10, 64))
	fmt.Println(strconv.Itoa(100))
	fmt.Println(strconv.FormatFloat(1.34, 'g', -1, 64))
	fmt.Println(strconv.FormatInt(e, 10))
}
`)
}

func TestTypedBTIMethod(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	tyInt := pkg.NewType("MyInt").InitType(pkg, types.Typ[types.Int])
	tyInt64 := pkg.NewType("MyInt64").InitType(pkg, types.Typ[types.Int64])
	tyUint64 := pkg.NewType("MyUint64").InitType(pkg, types.Typ[types.Uint64])
	tyFloat64 := pkg.NewType("MyFloat64").InitType(pkg, types.Typ[types.Float64])
	tyString := pkg.NewType("MyString").InitType(pkg, types.Typ[types.String])
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyInt, "a").
		NewVar(tyInt64, "b").
		NewVar(tyUint64, "c").
		NewVar(tyFloat64, "d").
		NewVar(tyString, "e").
		Val(fmt.Ref("Println")).VarVal("a").MemberVal("String", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("b").MemberVal("String", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("c").MemberVal("String", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("d").MemberVal("String", 0).Call(0).Call(1).EndStmt().
		Val(fmt.Ref("Println")).VarVal("e").MemberVal("ToUpper", 0).Call(0).Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import (
	"fmt"
	"strconv"
	"strings"
)

type MyInt int
type MyInt64 int64
type MyUint64 uint64
type MyFloat64 float64
type MyString string

func main() {
	var a MyInt
	var b MyInt64
	var c MyUint64
	var d MyFloat64
	var e MyString
	fmt.Println(strconv.Itoa(int(a)))
	fmt.Println(strconv.FormatInt(int64(b), 10))
	fmt.Println(strconv.FormatUint(uint64(c), 10))
	fmt.Println(strconv.FormatFloat(float64(d), 'g', -1, 64))
	fmt.Println(strings.ToUpper(string(e)))
}
`)
}

func TestPrintlnPrintln(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val(fmt.Ref("Println")).Call(0).Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	fmt.Println(fmt.Println())
}
`)
}

func TestImportXGoPkg(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.Import("github.com/goplus/gogen/internal/foo")
	foo.EnsureImported()
	nodeSet := foo.Ref("NodeSet")
	if nodeSet == nil {
		t.Fatal("TestImportXGoPkg: NodeSet not found")
	}
	typ := nodeSet.(*types.TypeName).Type().(*types.Named)
	for i, n := 0, typ.NumMethods(); i < n; i++ {
		m := typ.Method(i)
		if m.Name() == "Attr" {
			funcs, ok := gogen.CheckOverloadMethod(m.Type().(*types.Signature))
			if !ok || len(funcs) != 2 {
				t.Fatal("CheckOverloadMethod failed:", funcs, ok)
			}
			return
		}
	}
	t.Fatal("TestImportXGoPkg: NodeSet.Attr not found")
}

func TestImportSparseOverloads(t *testing.T) {
	for _, kind := range []string{"Function", "ValueMethod", "PointerMethod", "InterfaceMethod"} {
		t.Run(kind, func(t *testing.T) {
			for _, tt := range []struct {
				name    string
				indices []string
				zero    bool
			}{
				{name: "Contiguous", indices: []string{"0", "1"}},
				{name: "Gap", indices: []string{"0", "2"}},
				{name: "LeadingGap", indices: []string{"2", "4"}},
				{name: "LetterIndices", indices: []string{"9", "a", "z"}},
				{name: "SingleHighIndex", indices: []string{"z"}},
				{name: "ZeroArgument", indices: []string{"0", "2"}, zero: true},
			} {
				t.Run(tt.name, func(t *testing.T) {
					var declarations strings.Builder
					declarations.WriteString("package sdk\nconst XGoPackage = true\n")
					if kind == "InterfaceMethod" {
						declarations.WriteString("type Item interface {\n")
					} else if kind != "Function" {
						declarations.WriteString("type Item struct {}\n")
					}
					for i := len(tt.indices) - 1; i >= 0; i-- {
						argument := []string{"int", "string", "bool"}[i]
						parameters, result := "value "+argument, "return value"
						if tt.zero && i == len(tt.indices)-1 {
							parameters, argument, result = "", "int", "return 0"
						}
						prefix := "func "
						switch kind {
						case "ValueMethod":
							prefix += "(Item) "
						case "PointerMethod":
							prefix += "(*Item) "
						case "InterfaceMethod":
							prefix = ""
						}
						declaration := prefix + "Choose__" + tt.indices[i] + "(" + parameters + ") " + argument
						if kind != "InterfaceMethod" {
							declaration += " { " + result + " }"
						}
						declarations.WriteString(declaration + "\n")
					}
					if kind == "InterfaceMethod" {
						declarations.WriteString("}\n")
					}
					fixture := newGoxTest()
					sdk, err := fixture.LoadGoPackage("example.com/sdk", "sdk.go", declarations.String())
					if err != nil {
						t.Fatal(err)
					}
					pkg := fixture.NewPackage("example.com/use", "use")
					imported := pkg.Import(sdk.Path())
					imported.EnsureImported()
					cb := pkg.NewFunc(nil, "run", nil, nil, false).BodyStart(pkg)
					var overload types.Object
					if kind == "Function" {
						overload = sdk.Scope().Lookup("Choose")
					} else {
						typ := sdk.Scope().Lookup("Item").Type()
						cb.NewVar(typ, "item")
						overload, _, _ = types.LookupFieldOrMethod(types.NewPointer(typ), true, sdk, "Choose")
						if kind == "InterfaceMethod" {
							overload, _, _ = types.LookupFieldOrMethod(typ, true, sdk, "Choose")
						}
					}
					if overload == nil {
						t.Fatal("missing overload group")
					}
					sig, ok := overload.Type().(*types.Signature)
					if !ok {
						t.Fatalf("overload type = %T, want signature", overload.Type())
					}
					_, candidates := gogen.CheckSigFuncExObjects(sig)
					if len(candidates) != len(tt.indices) {
						t.Fatalf("candidate count = %d, want %d", len(candidates), len(tt.indices))
					}
					for i, candidate := range candidates {
						want := "Choose__" + tt.indices[i]
						fn, ok := candidate.(*types.Func)
						if !ok || fn == nil || fn.Name() != want {
							t.Fatalf("candidate %d = %v, want %s", i, candidate, want)
						}
					}
					if kind == "Function" {
						if got := gogen.HasAutoProperty(sig); got != tt.zero {
							t.Errorf("automatic call = %v, want %v", got, tt.zero)
						}
					}
					push := func() {
						if kind == "Function" {
							cb.Val(overload)
						} else {
							cb.VarVal("item").MemberVal("Choose", 0)
						}
					}
					for i, suffix := range tt.indices {
						push()
						n := 1
						if tt.zero && i == len(tt.indices)-1 {
							n = 0
						} else {
							cb.Val([]any{1, "text", true}[i])
						}
						if err := cb.CallWithEx(n, 1, 0); err != nil {
							t.Fatal(err)
						}
						call, ok := cb.Get(-1).Val.(*ast.CallExpr)
						if !ok {
							t.Fatalf("call = %T, want call expression", cb.Get(-1).Val)
						}
						selector, ok := call.Fun.(*ast.SelectorExpr)
						if !ok || selector.Sel.Name != "Choose__"+suffix {
							t.Fatalf("selected call = %v, want Choose__%s", call.Fun, suffix)
						}
						cb.EndStmt()
					}
					if kind == "Function" && len(candidates) == 1 {
						cb.NewVarStart(nil, "inferred").Val(overload).EndInit(1).
							VarVal("inferred").Val(1).Call(1).EndStmt().
							NewVarStart(candidates[0].Type(), "typed").Val(overload).EndInit(1).
							VarVal("typed").Val(1).Call(1).EndStmt()
					}
					if !tt.zero {
						push()
						if err := cb.CallWithEx(0, 0, 0); err == nil {
							t.Error("missing zero-argument overload was accepted")
						}
						cb.ResetStmt()
					}
					cb.End()
					var output strings.Builder
					if err := gogen.WriteTo(&output, pkg); err != nil {
						t.Fatal(err)
					}
					file, err := parser.ParseFile(fixture.fset, "use.go", output.String(), 0)
					if err != nil {
						t.Fatal(err)
					}
					conf := types.Config{Importer: fixture.imp}
					if _, err := conf.Check("example.com/use", fixture.fset, []*ast.File{file}, nil); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

func TestGoTypesPkg(t *testing.T) {
	const src = `package foo

type mytype = byte

func bar(v mytype) rune {
	return 0
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "foo.go", src, 0)
	if err != nil {
		t.Fatal("parser.ParseFile:", err)
	}

	conf := types.Config{}
	pkg, err := conf.Check("foo", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal("conf.Check:", err)
	}
	bar := pkg.Scope().Lookup("bar")
	if bar.String() != "func foo.bar(v foo.mytype) rune" {
		t.Fatal("bar.Type:", bar)
	}
}

func TestMethods(t *testing.T) {
	const src = `package foo

type foo struct {}
func (a foo) A() {}
func (p *foo) Bar() {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "foo.go", src, 0)
	if err != nil {
		t.Fatal("parser.ParseFile:", err)
	}

	conf := types.Config{}
	pkg, err := conf.Check("foo", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal("conf.Check:", err)
	}
	foo, ok := pkg.Scope().Lookup("foo").Type().(*types.Named)
	if !ok {
		t.Fatal("foo not found")
	}
	if foo.NumMethods() != 2 {
		t.Fatal("foo.NumMethods:", foo.NumMethods())
	}
	if foo0 := foo.Method(0).String(); foo0 != "func (foo.foo).A()" {
		t.Fatal("foo.0 =", foo0)
	}
	if foo1 := foo.Method(1).String(); foo1 != "func (*foo.foo).Bar()" {
		t.Fatal("foo.1 =", foo1)
	}
}

// ----------------------------------------------------------------------------

func comment(txt string) *ast.CommentGroup {
	return &ast.CommentGroup{List: []*ast.Comment{{Text: txt}}}
}

func TestBasic(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	if pkg.Ref("main") == nil {
		t.Fatal("main not found")
	}
	domTest(t, pkg, `package main

func main() {
}
`)
}

func TestTestingFile(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	_, err := pkg.SetCurFile("test", false)
	if err != syscall.ENOENT {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	old, err := pkg.SetCurFile("test", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	pkg.NewFunc(nil, "foo", nil, nil, false).BodyStart(pkg).End()
	domTestEx(t, pkg, `package main

func foo() {
}
`, "test")
	file := pkg.CurFile()
	if file.Name() != "test" {
		t.Fatal("TestTestingFile: curfile =", file.Name())
	}
	if file.Empty() {
		t.Fatal("TestTestingFile: file is empty")
	}
	err = gogen.WriteFile("_xgo_autogen_test.go", pkg, "test")
	pkg.RestoreCurFile(old)
	if err != nil {
		t.Fatal("gogen.WriteFile failed:", err)
	}
	os.Remove("_xgo_autogen_test.go")
	err = gogen.WriteTo(nil, pkg, "unknown")
	if err != syscall.ENOENT {
		t.Fatal("gogen.WriteTo failed:", err)
	}
	if gogen.ASTFile(pkg, "unknown") != nil {
		t.Fatal("gogen.ASTFile: not nil")
	}
	if gogen.CommentedASTFile(pkg, "unknown") != nil {
		t.Fatal("gogen.CommentedASTFile: not nil")
	}
	err = gogen.WriteFile("?.go", pkg, "unknown")
	if err != syscall.ENOENT {
		t.Fatal("gogen.WriteFile failed:", err)
	}
	pkg.ForEachFile(func(fname string, file *gogen.File) {
		if fname != "" && fname != "test" {
			t.Fatal("pkg.ForEachFile unexpected file:", fname)
		}
	})
}

func TestMake(t *testing.T) {
	pkg := newMainPackage()
	tySlice := types.NewSlice(types.Typ[types.Int])
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(tySlice, "a").Val(pkg.Builtin().Ref("make")).
		/**/ Typ(tySlice).Val(0).Val(big.NewInt(2)).Call(3).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a []int = make([]int, 0, 2)
}
`)
}

func TestNew(t *testing.T) {
	pkg := newMainPackage()
	tyInt := types.Typ[types.Int]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(types.NewPointer(tyInt), "a").Val(pkg.Builtin().Ref("new")).
		Val(ctxRef(pkg, "int")).Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a *int = new(int)
}
`)
}

func TestNewExpr(t *testing.T) {
	pkg := newMainPackage()
	tyInt := types.Typ[types.Int]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(types.NewPointer(tyInt), "a").Val(pkg.Builtin().Ref("new")).
		Val(42).Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a *int = new(42)
}
`)
}

func TestNewExprString(t *testing.T) {
	pkg := newMainPackage()
	tyStr := types.Typ[types.String]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(types.NewPointer(tyStr), "a").Val(pkg.Builtin().Ref("new")).
		Val("hello").Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a *string = new("hello")
}
`)
}

func TestTypeConv(t *testing.T) { // TypeCast
	pkg := newMainPackage()
	tyInt := types.Typ[types.Uint32]
	tyPInt := types.NewPointer(tyInt)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(tyInt, "a").Typ(tyInt).Val(0).Call(1).EndInit(1).
		NewVarStart(tyPInt, "b").Typ(tyPInt).Val(nil).Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a uint32 = uint32(0)
	var b *uint32 = (*uint32)(nil)
}
`)
}

func TestTypeConvBool(t *testing.T) { // TypeCast
	pkg := newMainPackage()
	tyBool := types.Typ[types.Bool]
	tyInt := types.Typ[types.Uint32]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(tyBool, "a").Val(false).EndInit(1).
		NewVarStart(tyInt, "b").Typ(tyInt).VarVal("a").Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a bool = false
	var b uint32 = func() uint32 {
		if a {
			return 1
		} else {
			return 0
		}
	}()
}
`)
}

func TestIncDec(t *testing.T) {
	pkg := newMainPackage()
	tyInt := types.Typ[types.Uint]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		SetComments(comment("\n// new var a"), false).
		NewVar(tyInt, "a").
		SetComments(comment("\n// inc a"), true).
		VarRef(ctxRef(pkg, "a")).IncDec(token.INC).EndStmt().
		VarRef(ctxRef(pkg, "a")).IncDec(token.DEC).EndStmt().
		End()
	cb := pkg.CB()
	if c, _ := cb.BackupComments(); c != nil || cb.Comments() != nil {
		t.Fatal("comment is not nil")
	}
	domTest(t, pkg, `package main

func main() {
	// new var a
	var a uint
	// inc a
	a++
	a--
}
`)
}

func TestSend(t *testing.T) {
	pkg := newMainPackage()
	tyChan := types.NewChan(types.SendRecv, types.Typ[types.Uint])
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyChan, "a").
		VarVal("a").Val(1).Send().
		End()
	domTest(t, pkg, `package main

func main() {
	var a chan uint
	a <- 1
}
`)
}

func TestRecv(t *testing.T) {
	pkg := newMainPackage()
	tyChan := types.NewChan(types.SendRecv, types.Typ[types.Uint])
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyChan, "a").
		NewVarStart(types.Typ[types.Uint], "b").VarVal("a").UnaryOp(token.ARROW).EndInit(1).
		DefineVarStart(0, "c", "ok").VarVal("a").UnaryOpEx(token.ARROW, 2, nil).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a chan uint
	var b uint = <-a
	c, ok := <-a
}
`)
}

func TestRecv2(t *testing.T) {
	pkg := newMainPackage()
	tyChan := types.NewChan(types.SendRecv, types.Typ[types.Uint])
	typ := pkg.NewType("T").InitType(pkg, tyChan)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(typ, "a").
		NewVarStart(types.Typ[types.Uint], "b").VarVal("a").UnaryOp(token.ARROW).EndInit(1).
		DefineVarStart(0, "c", "ok").VarVal("a").UnaryOpEx(token.ARROW, 2).EndInit(1).
		End()
	domTest(t, pkg, `package main

type T chan uint

func main() {
	var a T
	var b uint = <-a
	c, ok := <-a
}
`)
}

func TestRecv3(t *testing.T) {
	pkg := newMainPackage()
	tyUint := pkg.NewType("Uint").InitType(pkg, types.Typ[types.Uint])
	tyChan := types.NewChan(types.SendRecv, tyUint)
	typ := pkg.NewType("T").InitType(pkg, tyChan)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(typ, "a").
		NewVarStart(tyUint, "b").VarVal("a").UnaryOp(token.ARROW).EndInit(1).
		DefineVarStart(0, "c", "ok").VarVal("a").UnaryOpEx(token.ARROW, 2).EndInit(1).
		End()
	domTest(t, pkg, `package main

type Uint uint
type T chan Uint

func main() {
	var a T
	var b Uint = <-a
	c, ok := <-a
}
`)
}

/* TODO(xsw): to be removed
func TestZeroLit(t *testing.T) {
	pkg := newMainPackage()
	tyMap := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
	ret := pkg.NewAutoParam("ret")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(tyMap, "a").
			NewClosure(nil, types.NewTuple(ret), false).BodyStart(pkg).
				VarRef(ctxRef(pkg, "ret")).ZeroLit(ret.Type()).Assign(1).
				Val(ctxRef(pkg, "ret")).Val("Hi").IndexRef(1).Val(1).Assign(1).
				Return(0).
			End().Call(0).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a map[string]int = func() (ret map[string]int) {
		ret = map[string]int{}
		ret["Hi"] = 1
		return
	}()
}
`)
}
*/

func TestZeroLitAlias(t *testing.T) {
	pkg := newPackage("main")
	bar := aliasType(pkg, "bar", types.Typ[types.Float64])
	results := types.NewTuple(types.NewVar(token.NoPos, pkg.Types, "", bar))
	pkg.NewFunc(nil, "foo", nil, results, false).BodyStart(pkg).
		ZeroLit(bar).Return(1).End()
	domTest(t, pkg, `package main

type bar = float64

func foo() bar {
	return 0
}
`)
}

func TestZeroLitAllTypes(t *testing.T) {
	pkg := newMainPackage()
	tyString := types.Typ[types.String]
	tyBool := types.Typ[types.Bool]
	tyUP := types.Typ[types.UnsafePointer]
	tyMap := types.NewMap(tyString, types.Typ[types.Int])
	tySlice := types.NewSlice(types.Typ[types.Int])
	tyArray := types.NewArray(types.Typ[types.Int], 10)
	tyPointer := types.NewPointer(types.Typ[types.Int])
	tyChan := types.NewChan(types.SendRecv, types.Typ[types.Int])
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(tyMap, "a").ZeroLit(tyMap).EndInit(1).
		NewVarStart(tySlice, "b").ZeroLit(tySlice).EndInit(1).
		NewVarStart(tyPointer, "c").ZeroLit(tyPointer).EndInit(1).
		NewVarStart(tyChan, "d").ZeroLit(tyChan).EndInit(1).
		NewVarStart(tyBool, "e").ZeroLit(tyBool).EndInit(1).
		NewVarStart(tyString, "f").ZeroLit(tyString).EndInit(1).
		NewVarStart(tyUP, "g").ZeroLit(tyUP).EndInit(1).
		NewVarStart(gogen.TyEmptyInterface, "h").ZeroLit(gogen.TyEmptyInterface).EndInit(1).
		NewVarStart(tyArray, "i").ZeroLit(tyArray).EndInit(1).
		End()
	domTest(t, pkg, `package main

import "unsafe"

func main() {
	var a map[string]int = nil
	var b []int = nil
	var c *int = nil
	var d chan int = nil
	var e bool = false
	var f string = ""
	var g unsafe.Pointer = nil
	var h interface{} = nil
	var i [10]int = [10]int{}
}
`)
}

func TestTypeDeclInFunc(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	foo := cb.NewType("foo").InitType(pkg, typ)
	cb.NewTypeDefs().NewType("bar", nil).AliasType(pkg, typ)
	a := cb.NewTypeDefs().NewType("a", nil).AliasType(pkg, foo)
	cb.NewTypeDefs().NewType("b", nil).AliasType(pkg, a)
	cb.End()
	domTest(t, pkg, `package main

func main() {
	type foo struct {
		x int
		y string
	}
	type bar = struct {
		x int
		y string
	}
	type a = foo
	type b = a
}
`)
}

func TestTypeDoc(t *testing.T) {
	pkg := newMainPackage()
	typ := types.NewStruct(nil, nil)
	def := pkg.NewTypeDefs().SetComments(nil)
	def.NewType("foo", nil).SetComments(pkg, comment("\n//go:notinheap")).InitType(pkg, typ)
	def.Complete()
	domTest(t, pkg, `package main

//go:notinheap
type foo struct {
}
`)
}

func TestTypeBodyComments(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "Name", types.Typ[types.String], false),
		types.NewField(token.NoPos, pkg.Types, "Timeout", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "Flags", types.Typ[types.Uint], false),
		types.NewField(token.NoPos, pkg.Types, "Extra", types.Typ[types.Int], false),
	}
	typ := types.NewStruct(fields, []string{"", "", `json:"flags"`})
	def := pkg.NewTypeDefs()
	decl := def.NewType("Config", nil)
	decl.InitType(pkg, typ)
	decl.SetBodyComments(pkg, []*ast.CommentGroup{comment("// replaced")}, nil)
	decl.SetComments(pkg, comment("\n// Config holds the library settings."))
	decl.SetBodyComments(pkg,
		[]*ast.CommentGroup{
			comment("// Name is the display name."),
			nil,
			{List: []*ast.Comment{{Text: "// Flags doc"}, {Text: "// more"}}},
			comment("\n\n// Extra doc"),
		},
		[]*ast.CommentGroup{nil, comment("// milliseconds"), comment("/* flags */")},
	)
	def.Complete()
	domTest(t, pkg, `package main

// Config holds the library settings.
type Config struct {
	// Name is the display name.
	Name    string
	Timeout int // milliseconds
	// Flags doc
	// more
	Flags uint `+"`json:\"flags\"`"+` /* flags */

	// Extra doc
	Extra int
}
`)
}

func TestInterfaceBodyComments(t *testing.T) {
	pkg := newMainPackage()
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	methods := []*types.Func{
		types.NewFunc(token.NoPos, pkg.Types, "Close", sig),
		types.NewFunc(token.NoPos, pkg.Types, "Reset", sig),
	}
	tyStringer := pkg.Import("fmt").Ref("Stringer").Type()
	typ := types.NewInterfaceType(methods, []types.Type{tyStringer}).Complete()
	def := pkg.NewTypeDefs()
	decl := def.NewType("Resetter", nil)
	decl.InitType(pkg, typ)
	decl.SetBodyComments(pkg,
		[]*ast.CommentGroup{nil, nil, comment("// Reset resets the state.")},
		[]*ast.CommentGroup{comment("// embedded"), comment("// close it")},
	)
	def.Complete()
	domTest(t, pkg, `package main

import "fmt"

type Resetter interface {
	fmt.Stringer // embedded
	Close()      // close it
	// Reset resets the state.
	Reset()
}
`)
}

func TestNewInterfaceType(t *testing.T) {
	pkg := newMainPackage()
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	// Methods are given out of alphabetical order on purpose: go/types sorts
	// them, so NewInterfaceType must realign the comments with the final order.
	methods := []gogen.ExplicitMethod{
		{
			Func:    types.NewFunc(token.NoPos, pkg.Types, "Reset", sig),
			Doc:     comment("// Reset resets the state."),
			Comment: comment("// reset it"),
		},
		{
			Func:    types.NewFunc(token.NoPos, pkg.Types, "Close", sig),
			Comment: comment("// close it"),
		},
	}
	tyStringer := pkg.Import("fmt").Ref("Stringer").Type()
	embeddeds := []gogen.EmbeddedType{
		{Type: tyStringer, Comment: comment("// embedded")},
	}
	iface, fieldDocs, fieldComments := gogen.NewInterfaceType(methods, embeddeds)
	def := pkg.NewTypeDefs()
	decl := def.NewType("Resetter", nil)
	decl.InitType(pkg, iface)
	decl.SetBodyComments(pkg, fieldDocs, fieldComments)
	def.Complete()
	domTest(t, pkg, `package main

import "fmt"

type Resetter interface {
	fmt.Stringer // embedded
	Close()      // close it
	// Reset resets the state.
	Reset() // reset it
}
`)
}

func TestNewInterfaceTypeNoComments(t *testing.T) {
	pkg := newMainPackage()
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	methods := []gogen.ExplicitMethod{
		{Func: types.NewFunc(token.NoPos, pkg.Types, "Close", sig)},
	}
	iface, fieldDocs, fieldComments := gogen.NewInterfaceType(methods, nil)
	def := pkg.NewTypeDefs()
	decl := def.NewType("Closer", nil)
	decl.InitType(pkg, iface)
	decl.SetBodyComments(pkg, fieldDocs, fieldComments)
	def.Complete()
	domTest(t, pkg, `package main

type Closer interface {
	Close()
}
`)
}

func TestTypeBodyCommentsErr(t *testing.T) {
	pkg := newMainPackage()
	def := pkg.NewTypeDefs()
	foo := def.NewType("foo", nil)
	safeRun(t, func() {
		foo.SetBodyComments(pkg, nil, nil)
	})
	foo.InitType(pkg, types.Typ[types.Int])
	safeRun(t, func() {
		foo.SetBodyComments(pkg, nil, nil)
	})
	bar := def.NewType("bar", nil)
	bar.InitType(pkg, types.NewStruct(nil, nil))
	bar.SetBodyComments(pkg, nil, nil)
	safeRun(t, func() {
		bar.SetBodyComments(pkg, []*ast.CommentGroup{nil}, nil)
	})
	safeRun(t, func() {
		bar.SetBodyComments(pkg, nil, []*ast.CommentGroup{nil})
	})
}

func TestDeleteType(t *testing.T) {
	pkg := newMainPackage()
	typ := types.NewStruct(nil, nil)
	def := pkg.NewTypeDefs()
	decl := def.NewType("foo", nil)
	if decl.State() != gogen.TyStateUninited {
		t.Fatal("TypeDecl.State failed")
	}
	decl.InitType(pkg, typ)
	if decl.State() != gogen.TyStateInited {
		t.Fatal("TypeDecl.State failed")
	}
	decl.Delete()
	if decl.State() != gogen.TyStateDeleted {
		t.Fatal("TypeDecl.State failed")
	}
	def.NewType("t", nil).InitType(def.Pkg(), gogen.TyByte)
	def.NewType("bar", nil).Delete()
	def.Complete()
	domTest(t, pkg, `package main

type t byte
`)
}

func TestTypeDecl(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	foo := pkg.NewType("foo").InitType(pkg, typ)
	aliasType(pkg, "bar", typ)
	a := aliasType(pkg, "a", foo)
	aliasType(pkg, "b", a)
	domTest(t, pkg, `package main

type foo struct {
	x int
	y string
}
type bar = struct {
	x int
	y string
}
type a = foo
type b = a
`)
}

func TestTypeCycleDef(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.NewType("foo")
	a := aliasType(pkg, "a", foo.Type())
	b := aliasType(pkg, "b", a)
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "p", types.NewPointer(b), false),
	}
	foo.InitType(pkg, types.NewStruct(fields, nil))
	domTest(t, pkg, `package main

type foo struct {
	p *b
}
type a = foo
type b = a
`)
}

func TestTypeMethods(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	foo := pkg.NewType("foo").InitType(pkg, typ)
	recv := newParam(pkg, token.NoPos, "a", foo)
	precv := newParam(pkg, token.NoPos, "p", types.NewPointer(foo))
	pkg.NewFunc(recv, "Bar", nil, nil, false).SetComments(pkg, comment("\n// abc")).BodyStart(pkg).End()
	pkg.NewFunc(precv, "Print", nil, nil, false).BodyStart(pkg).End()
	if foo.NumMethods() != 2 {
		t.Fatal("foo.NumMethods != 2")
	}
	domTest(t, pkg, `package main

type foo struct {
	x int
	y string
}

// abc
func (a foo) Bar() {
}
func (p *foo) Print() {
}
`)
}

func TestBlockCommentFunc(t *testing.T) {
	pkg := newMainPackage()
	// A /*-style comment whose text ends with a trailing newline used to
	// produce a spurious extra "*/" before the declaration (issue #589).
	pkg.NewFunc(nil, "main", nil, nil, false).
		SetComments(pkg, comment("/* returns the version of cJSON as a string */\n")).
		BodyStart(pkg).End()
	domTest(t, pkg, `package main
/* returns the version of cJSON as a string */
func main() {
}
`)
}

func TestAssignInterface(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.NewType("foo").InitType(pkg, types.Typ[types.Int])
	recv := newParam(pkg, token.NoPos, "a", foo)
	ret := newParam(pkg, token.NoPos, "ret", types.Typ[types.String])
	pkg.NewFunc(recv, "Error", nil, types.NewTuple(ret), false).BodyStart(pkg).
		Return(0).
		End()
	pkg.CB().NewVarStart(gogen.TyError, "err").
		Typ(foo).ZeroLit(foo).Call(1).
		EndInit(1)
	domTest(t, pkg, `package main

type foo int

func (a foo) Error() (ret string) {
	return
}

var err error = foo(0)
`)
}

func TestAssignUserInterface(t *testing.T) {
	pkg := newMainPackage()
	methods := []*types.Func{
		types.NewFunc(token.NoPos, pkg.Types, "Bar", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
	}
	tyInterf := types.NewInterfaceType(methods, nil).Complete()
	typStruc := types.NewStruct(nil, nil)
	foo := pkg.NewType("foo").InitType(pkg, tyInterf)
	bar := pkg.NewType("bar").InitType(pkg, typStruc)
	pbar := types.NewPointer(bar)
	recv := newParam(pkg, token.NoPos, "p", pbar)
	vfoo := types.NewTuple(newParam(pkg, token.NoPos, "v", types.NewSlice(foo)))
	pkg.NewFunc(recv, "Bar", nil, nil, false).BodyStart(pkg).End()
	pkg.NewFunc(nil, "f", vfoo, nil, true).BodyStart(pkg).End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(pbar, "v").
		VarVal("f").
		VarVal("v").VarVal("v").Call(2).EndStmt().
		End()
	domTest(t, pkg, `package main

type foo interface {
	Bar()
}
type bar struct {
}

func (p *bar) Bar() {
}
func f(v ...foo) {
}
func main() {
	var v *bar
	f(v, v)
}
`)
}

func TestTypeAssert(t *testing.T) {
	pkg := newMainPackage()
	params := types.NewTuple(newParam(pkg, token.NoPos, "v", gogen.TyEmptyInterface))
	pkg.NewFunc(nil, "foo", params, nil, false).BodyStart(pkg, source("{}", 1, 5)).
		DefineVarStart(0, "x").VarVal("v").TypeAssert(types.Typ[types.Int], 0).EndInit(1).
		DefineVarStart(0, "y", "ok").VarVal("v").TypeAssert(types.Typ[types.String], 2).EndInit(1).
		End()
	domTest(t, pkg, `package main

func foo(v interface{}) {
	x := v.(int)
	y, ok := v.(string)
}
`)
}

func newFuncDecl(pkg *gogen.Package, name string, params, results *types.Tuple) *gogen.Func {
	sig := types.NewSignatureType(nil, nil, nil, params, results, false)
	return pkg.NewFuncDecl(token.NoPos, name, sig)
}

func TestTypeSwitch(t *testing.T) {
	pkg := newMainPackage()
	p := newParam(pkg, token.NoPos, "p", types.NewPointer(gogen.TyEmptyInterface))
	v := newParam(pkg, token.NoPos, "v", gogen.TyEmptyInterface)
	newFuncDecl(pkg, "bar", types.NewTuple(p), nil)
	newFuncDecl(pkg, "foo", types.NewTuple(v), nil).BodyStart(pkg).
		/**/ TypeSwitch("t").Val(v).TypeAssertThen().
		/****/ TypeCase().Typ(types.Typ[types.Int]).Typ(types.Typ[types.String]).Then().
		/******/ Val(ctxRef(pkg, "bar")).VarRef(ctxRef(pkg, "t")).UnaryOp(token.AND).Call(1).EndStmt().
		/****/ End().
		/**/ TypeCase().Typ(types.Typ[types.Bool]).Then().
		/******/ NewVarStart(types.Typ[types.Bool], "x").Val(ctxRef(pkg, "t")).EndInit(1).
		/****/ End().
		/****/ TypeDefaultThen().
		/******/ Val(ctxRef(pkg, "bar")).VarRef(ctxRef(pkg, "t")).UnaryOp(token.AND).Call(1).EndStmt().
		/****/ End().
		/**/ End().
		End()
	domTest(t, pkg, `package main

func bar(p *interface{})
func foo(v interface{}) {
	switch t := v.(type) {
	case int, string:
		bar(&t)
	case bool:
		var x bool = t
	default:
		bar(&t)
	}
}
`)
}

func TestTypeSwitch2(t *testing.T) {
	pkg := newMainPackage()
	p := newParam(pkg, token.NoPos, "p", types.NewPointer(gogen.TyEmptyInterface))
	v := newParam(pkg, token.NoPos, "v", gogen.TyEmptyInterface)
	pkg.NewFunc(nil, "bar", types.NewTuple(p), nil, false).BodyStart(pkg).End()
	pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
		/**/ TypeSwitch("").Val(ctxRef(pkg, "bar")).Val(nil).Call(1).EndStmt().Val(v).TypeAssertThen().
		/****/ TypeCase().Typ(types.Typ[types.Int]).Then().
		/******/ Val(ctxRef(pkg, "bar")).VarRef(ctxRef(pkg, "v")).UnaryOp(token.AND).Call(1).EndStmt().
		/****/ End().
		/**/ End().
		End()
	domTest(t, pkg, `package main

func bar(p *interface{}) {
}
func foo(v interface{}) {
	switch bar(nil); v.(type) {
	case int:
		bar(&v)
	}
}
`)
}

func TestSelect(t *testing.T) {
	pkg := newMainPackage()
	tyXchg := types.NewChan(types.SendRecv, types.Typ[types.Int])
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyXchg, "xchg").
		/**/ Select().
		/****/ CommCase().DefineVarStart(0, "x").Val(ctxRef(pkg, "xchg")).UnaryOp(token.ARROW).EndInit(1).Then().
		/******/ NewVarStart(types.Typ[types.Int], "t").Val(ctxRef(pkg, "x")).EndInit(1).
		/****/ End().
		/****/ CommCase().Val(ctxRef(pkg, "xchg")).Val(1).Send().Then().
		/******/ DefineVarStart(0, "x").Val(1).EndInit(1).
		/****/ End().
		/****/ CommDefaultThen().
		/******/ DefineVarStart(0, "x").Val("Hi").EndInit(1).
		/****/ End().
		/**/ End().
		End()
	domTest(t, pkg, `package main

func main() {
	var xchg chan int
	select {
	case x := <-xchg:
		var t int = x
	case xchg <- 1:
		x := 1
	default:
		x := "Hi"
	}
}
`)
}

func TestStructLit(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	pkg.CB().NewVarStart(nil, "a").
		StructLit(typ, 0, false).EndInit(1)
	pkg.CB().NewVarStart(nil, "b").
		Val(123).Val("Hi").
		StructLit(typ, 2, false).EndInit(1)
	pkg.CB().NewVarStart(nil, "c").
		Val(1).Val("abc").
		StructLit(typ, 2, true).EndInit(1)
	domTest(t, pkg, `package main

var a = struct {
	x int
	y string
}{}
var b = struct {
	x int
	y string
}{123, "Hi"}
var c = struct {
	x int
	y string
}{y: "abc"}
`)
}

func TestNamedStructLit(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typU := types.NewStruct(fields, nil)
	typ := pkg.NewType("foo").InitType(pkg, typU)
	bar := aliasType(pkg, "bar", typ)
	pkg.CB().NewVarStart(typ, "a").
		StructLit(typ, 0, false).EndInit(1)
	pkg.CB().NewVarStart(types.NewPointer(bar), "b").
		Val(123).Val("Hi").
		StructLit(bar, 2, false).
		UnaryOp(token.AND).
		EndInit(1)
	pkg.CB().NewVarStart(bar, "c").
		Val(1).Val("abc").
		StructLit(typ, 2, true).EndInit(1)
	domTest(t, pkg, `package main

type foo struct {
	x int
	y string
}
type bar = foo

var a foo = foo{}
var b *bar = &bar{123, "Hi"}
var c bar = foo{y: "abc"}
`)
}

func TestMapLit(t *testing.T) {
	pkg := newMainPackage()
	pkg.CB().NewVarStart(nil, "a").
		Val("a").Val(1).Val("b").Val(2).MapLit(nil, 4).EndInit(1)
	pkg.CB().NewVarStart(nil, "b").
		Val("a").Val(1).Val("b").Val(1.2).MapLit(nil, 4).EndInit(1)
	pkg.CB().NewVarStart(nil, "c").
		MapLit(nil, 0).EndInit(1)
	pkg.CB().NewVarStart(nil, "d").
		Val(1).Val(true).
		MapLit(types.NewMap(types.Typ[types.Int], types.Typ[types.Bool]), 2).EndInit(1)
	domTest(t, pkg, `package main

var a = map[string]int{"a": 1, "b": 2}
var b = map[string]float64{"a": 1, "b": 1.2}
var c = map[string]interface{}{}
var d = map[int]bool{1: true}
`)
}

func TestNamedMapLit(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.NewType("foo").InitType(pkg, types.NewMap(types.Typ[types.Int], types.Typ[types.Bool]))
	bar := aliasType(pkg, "bar", foo)
	pkg.CB().NewVarStart(foo, "a").
		Val(1).Val(true).
		MapLit(foo, 2).EndInit(1)
	pkg.CB().NewVarStart(bar, "b").
		Val(1).Val(true).
		MapLit(bar, 2).EndInit(1)
	domTest(t, pkg, `package main

type foo map[int]bool
type bar = foo

var a foo = foo{1: true}
var b bar = bar{1: true}
`)
}

func TestSliceLit(t *testing.T) {
	pkg := newMainPackage()
	pkg.CB().NewVarStart(nil, "a").
		Val("a").Val("b").SliceLit(nil, 2).EndInit(1)
	pkg.CB().NewVarStart(nil, "b").
		Val(1).Val(1.2).Val(3).SliceLit(nil, 3).EndInit(1)
	pkg.CB().NewVarStart(nil, "c").
		SliceLit(nil, 0).EndInit(1)
	pkg.CB().NewVarStart(nil, "d").
		Val(1).
		SliceLit(types.NewSlice(types.Typ[types.Int]), 1).EndInit(1)
	domTest(t, pkg, `package main

var a = []string{"a", "b"}
var b = []float64{1, 1.2, 3}
var c = []interface{}{}
var d = []int{1}
`)
}

func TestNamedSliceLit(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.NewType("foo").InitType(pkg, types.NewSlice(types.Typ[types.Int]))
	bar := aliasType(pkg, "bar", foo)
	pkg.CB().NewVarStart(foo, "a").
		Val(1).
		SliceLit(foo, 1).EndInit(1)
	pkg.CB().NewVarStart(bar, "b").
		Val(1).
		SliceLit(bar, 1).EndInit(1)
	domTest(t, pkg, `package main

type foo []int
type bar = foo

var a foo = foo{1}
var b bar = bar{1}
`)
}

func TestKeyValModeLit(t *testing.T) {
	pkg := newMainPackage()
	pkg.CB().NewVarStart(nil, "a").
		None().Val(1).Val(3).Val(3.4).None().Val(5).
		ArrayLit(types.NewArray(types.Typ[types.Float64], -1), 6, true).EndInit(1)
	pkg.CB().NewVarStart(nil, "b").
		Val(2).Val(1.2).None().Val(3).Val(6).Val(4.5).
		SliceLit(types.NewSlice(types.Typ[types.Float64]), 6, true).EndInit(1)
	domTest(t, pkg, `package main

var a = [...]float64{1, 3: 3.4, 5}
var b = []float64{2: 1.2, 3, 6: 4.5}
`)
}

func TestNamedArrayLit(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.NewType("foo").InitType(pkg, types.NewArray(types.Typ[types.String], 2))
	bar := aliasType(pkg, "bar", foo)
	pkg.CB().NewVarStart(foo, "a").
		Val("a").Val("b").ArrayLit(foo, 2).EndInit(1)
	pkg.CB().NewVarStart(bar, "b").
		Val("a").Val("b").ArrayLit(bar, 2).EndInit(1)
	domTest(t, pkg, `package main

type foo [2]string
type bar = foo

var a foo = foo{"a", "b"}
var b bar = bar{"a", "b"}
`)
}

func TestArrayLit(t *testing.T) {
	pkg := newMainPackage()
	pkg.CB().NewVarStart(nil, "a").
		Val("a").Val("b").ArrayLit(types.NewArray(types.Typ[types.String], 2), 2).EndInit(1)
	pkg.CB().NewVarStart(nil, "b").
		Val(1).Val(1.2).Val(3).ArrayLit(types.NewArray(types.Typ[types.Float64], -1), 3).EndInit(1)
	pkg.CB().NewVarStart(nil, "c").
		ArrayLit(types.NewArray(gogen.TyEmptyInterface, 10), 0).EndInit(1)
	domTest(t, pkg, `package main

var a = [2]string{"a", "b"}
var b = [...]float64{1, 1.2, 3}
var c = [10]interface{}{}
`)
}

func TestBlockStmt(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Block().
		/**/ NewVar(types.Typ[types.String], "x", "y").
		End().
		Block().
		/**/ DefineVarStart(token.NoPos, "x", "y").Val(1).Val(4.0).EndInit(2).
		End().
		VBlock().
		/**/ DefineVarStart(token.NoPos, "x", "y").Val(10).Val(100).EndInit(2).
		/**/ Debug(func(cb *gogen.CodeBuilder) {
			if !cb.InVBlock() {
				t.Fatal("InVBlock: false?")
			}
		}).
		End().
		Debug(func(cb *gogen.CodeBuilder) {
			if cb.InVBlock() {
				t.Fatal("InVBlock: true?")
			}
		}).
		End()
	domTest(t, pkg, `package main

func main() {
	{
		var x, y string
	}
	{
		x, y := 1, 4.0
	}
	x, y := 10, 100
}
`)
	safeRun(t, func() {
		pkg.CB().Then()
	})
	safeRun(t, func() {
		pkg.CB().Val(1).Then()
	})
	safeRun(t, func() {
		pkg.CB().Else()
	})
	safeRun(t, func() {
		pkg.CB().TypeAssertThen()
	})
	safeRun(t, func() {
		pkg.CB().Case()
	})
	safeRun(t, func() {
		pkg.CB().Fallthrough()
	})
	safeRun(t, func() {
		pkg.CB().Post()
	})
	safeRun(t, func() {
		pkg.CB().RangeAssignThen(0)
	})
	safeRun(t, func() {
		pkg.CB().TypeCase()
	})
	safeRun(t, func() {
		pkg.CB().CommCase()
	})
	safeRun(t, func() {
		pkg.CB().Val(2).Val(3).EndStmt()
	})
}

func safeRun(t *testing.T, doSth func()) {
	defer func() {
		if e := recover(); e == nil {
			t.Fatal("no error?")
		}
	}()
	doSth()
}

func TestConst(t *testing.T) {
	pkg := newMainPackage()
	tv := pkg.ConstStart().Val(1).Val(2).BinaryOp(token.ADD).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeInt64(3)) {
		t.Fatal("TestConst: != 3, it is", tv.CVal)
	}
	tv = pkg.ConstStart().Val("1").Val("2").BinaryOp(token.ADD).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeString("12")) {
		t.Fatal("TestConst: != 12, it is", tv.CVal)
	}
}

func TestConstLenCap(t *testing.T) {
	pkg := newMainPackage()
	typ := types.NewArray(types.Typ[types.Int], 10)
	typAP := types.NewPointer(typ)
	pkg.Types.Scope().Insert(types.NewVar(token.NoPos, pkg.Types, "array", typ))
	pkg.Types.Scope().Insert(types.NewVar(token.NoPos, pkg.Types, "parray", typAP))
	tv := pkg.ConstStart().Val(pkg.Builtin().Ref("len")).Val(pkg.Ref("array")).Call(1).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeInt64(10)) {
		t.Fatal("TestConst: != 10, it is", tv.CVal)
	}
	tv = pkg.ConstStart().Val(pkg.Builtin().Ref("len")).Val(pkg.Ref("parray")).Call(1).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeInt64(10)) {
		t.Fatal("TestConst: != 10, it is", tv.CVal)
	}
	tv = pkg.ConstStart().Val(pkg.Builtin().Ref("len")).Val("Hi").Call(1).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeInt64(2)) {
		t.Fatal("TestConst: != 2, it is", tv.CVal)
	}
	tv = pkg.ConstStart().Val(pkg.Builtin().Ref("cap")).Val(pkg.Ref("array")).Call(1).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeInt64(10)) {
		t.Fatal("TestConst: != 10, it is", tv.CVal)
	}
	tv = pkg.ConstStart().Val(pkg.Builtin().Ref("cap")).Val(pkg.Ref("parray")).Call(1).EndConst()
	if constant.Compare(tv.CVal, token.NEQ, constant.MakeInt64(10)) {
		t.Fatal("TestConst: != 10, it is", tv.CVal)
	}
}

func TestLenCapDefinedOperands(t *testing.T) {
	const fixture = `package fixture

type Array [2]int
type ArrayAlias = Array
type Pointer *ArrayAlias
type PointerAlias = Pointer
type Generic[T any] [2]T
type Bytes []byte
type PlainArrayAlias = [2]int

var Value Array
var Aliased ArrayAlias
var PlainPointer *Array
var NamedPointer Pointer
var AliasedPointer PointerAlias
var GenericValue Generic[int]
var Arrays chan Array
var Pointers chan Pointer
var Slice Bytes
var PointerToAlias *PlainArrayAlias

func MakeArray() Array { return Array{} }
func MakePointer() Pointer { return nil }
`
	for _, tt := range []struct {
		name, operand string
		build         func(*gogen.CodeBuilder)
		wantConst     bool
	}{
		{name: "Array", operand: "Value", wantConst: true},
		{name: "ArrayAlias", operand: "Aliased", wantConst: true},
		{name: "PointerToArray", operand: "PlainPointer", wantConst: true},
		{name: "DefinedPointer", operand: "NamedPointer", wantConst: true},
		{name: "PointerAlias", operand: "AliasedPointer", wantConst: true},
		{name: "GenericArray", operand: "GenericValue", wantConst: true},
		{name: "ArrayCall", operand: "MakeArray", build: func(cb *gogen.CodeBuilder) { cb.Call(0) }},
		{name: "PointerCall", operand: "MakePointer", build: func(cb *gogen.CodeBuilder) { cb.Call(0) }},
		{name: "ArrayReceive", operand: "Arrays", build: func(cb *gogen.CodeBuilder) { cb.UnaryOp(token.ARROW) }},
		{name: "PointerReceive", operand: "Pointers", build: func(cb *gogen.CodeBuilder) { cb.UnaryOp(token.ARROW) }},
		{name: "Slice", operand: "Slice"},
		{name: "PointerToAlias", operand: "PointerToAlias", wantConst: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, builtin := range []string{"len", "cap"} {
				t.Run(builtin, func(t *testing.T) {
					gt := newGoxTest()
					sdk, err := gt.LoadGoPackage("fixture", "fixture.go", fixture)
					if err != nil {
						t.Fatal(err)
					}
					pkg := gt.NewPackage("main", "main")
					var cb *gogen.CodeBuilder
					if tt.wantConst {
						cb = pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "size")
					} else {
						cb = pkg.NewVarStart(token.NoPos, nil, "size")
					}
					cb.Val(pkg.Builtin().Ref(builtin)).Val(sdk.Scope().Lookup(tt.operand))
					if tt.build != nil {
						tt.build(cb)
					}
					cb.Call(1)
					got := cb.Get(-1)
					if got.Type != types.Typ[types.Int] {
						t.Errorf("type = %v, want int", got.Type)
					}
					if tt.wantConst {
						if got.CVal == nil || got.CVal.ExactString() != "2" {
							t.Fatalf("constant value = %v, want 2", got.CVal)
						}
					} else if got.CVal != nil {
						t.Fatalf("constant value = %v, want nil", got.CVal)
					}
					cb.EndInit(1)
					var out bytes.Buffer
					if err := pkg.WriteTo(&out); err != nil {
						t.Fatal(err)
					}
					if _, err := gt.LoadGoPackage("main", "generated.go", out.String()); err != nil {
						t.Fatalf("generated source does not type check: %v\n%s", err, out.String())
					}
				})
			}
		})
	}
}

func TestLenCapSharedCallee(t *testing.T) {
	for _, builtin := range []struct{ name, value string }{{"Len", "len"}, {"Cap", "cap"}} {
		t.Run(builtin.name, func(t *testing.T) {
			pkg := newMainPackage()
			cb := pkg.CB()
			cb.NewVar(types.Typ[types.Int], "value")
			cb.Val(pkg.Builtin().Ref("min"))
			fn := cb.Get(-1)
			cb.ResetStmt()
			id, ok := fn.Val.(*ast.Ident)
			if !ok {
				t.Fatalf("callee = %T, want *ast.Ident", fn.Val)
			}
			obj := ast.NewObj(ast.Fun, "min")
			obj.Data = "original"
			id.Obj = obj

			cb.Val(fn).Val(1).Val(2).Call(2)
			folded := cb.Get(-1)
			cb.ResetStmt()
			cb.Val(fn).VarVal("value").Val(2).Call(2)
			nonconstant := cb.Get(-1)
			cb.ResetStmt()
			if id.Obj != obj || id.Obj.Data != "original" {
				t.Fatal("call classification changed the shared callee")
			}

			cb.Val(pkg.Builtin().Ref(builtin.value)).Val(folded).
				ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false).Call(1)
			got := cb.Get(-1).CVal
			if got == nil || got.ExactString() != "2" {
				t.Fatalf("constant value = %v, want 2", got)
			}
			cb.ResetStmt()
			cb.Val(pkg.Builtin().Ref(builtin.value)).Val(nonconstant).
				ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false).Call(1)
			if got := cb.Get(-1).CVal; got != nil {
				t.Fatalf("constant value = %v, want nil", got)
			}
		})
	}
}

func TestLenCapReusedExpression(t *testing.T) {
	for _, tt := range []struct {
		name  string
		build func(*gogen.Package) *gogen.Element
		array bool
	}{
		{"PointerConversion", func(pkg *gogen.Package) *gogen.Element {
			pkg.CB().Typ(types.NewPointer(types.NewArray(types.Typ[types.Int], 2))).Val(nil).Call(1)
			return pkg.CB().Get(-1)
		}, false},
		{"BasicConversion", func(pkg *gogen.Package) *gogen.Element {
			pkg.CB().Typ(types.Typ[types.Int]).Val(1).Call(1)
			return pkg.CB().Get(-1)
		}, true},
		{"ConstantBuiltin", func(pkg *gogen.Package) *gogen.Element {
			pkg.CB().Val(pkg.Builtin().Ref("len")).Val("hi").Call(1)
			return pkg.CB().Get(-1)
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, builtin := range []struct{ name, value string }{{"Len", "len"}, {"Cap", "cap"}} {
				t.Run(builtin.name, func(t *testing.T) {
					first := newMainPackage()
					operand := tt.build(first)
					second := newMainPackage()
					cb := second.CB().Val(second.Builtin().Ref(builtin.value)).Val(operand)
					if tt.array {
						cb.ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
					}
					cb.Call(1)
					result := cb.Get(-1)
					if result.CVal == nil || result.CVal.ExactString() != "2" {
						t.Fatalf("constant value = %v, want 2", result.CVal)
					}
				})
			}
		})
	}
}

func TestLenCapConstantOperandBoundary(t *testing.T) {
	const operand = "string(unsafe.Sizeof(func() [2]int { return [2]int{} }()))"
	fset := token.NewFileSet()
	checked := types.NewPackage("checked", "checked")
	checked.Scope().Insert(types.NewPkgName(token.NoPos, checked, "unsafe", types.Unsafe))
	for _, builtin := range []struct{ name, value string }{{"Len", "len"}, {"Cap", "cap"}} {
		t.Run(builtin.name, func(t *testing.T) {
			text := builtin.value + "([2]int{len(" + operand + ")})"
			expr, err := parser.ParseExprFrom(fset, "oracle.go", text, 0)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}
			if err := types.CheckExpr(fset, checked, token.NoPos, expr, info); err != nil {
				t.Fatal(err)
			}
			want := info.Types[expr].Value
			if want == nil {
				t.Fatal("Go expression is not constant")
			}

			arg, err := parser.ParseExprFrom(fset, "operand.go", operand, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := types.CheckExpr(fset, checked, token.NoPos, arg, info); err != nil {
				t.Fatal(err)
			}
			typed := info.Types[arg]
			pkg := newMainPackage()
			cb := pkg.CB().Val(pkg.Builtin().Ref(builtin.value)).
				Val(pkg.Builtin().Ref("len")).
				Val(&gogen.Element{Val: arg, Type: typed.Type, CVal: typed.Value}).Call(1).
				ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false).Call(1)
			got := cb.Get(-1).CVal
			if got == nil || got.ExactString() != want.ExactString() {
				t.Fatalf("constant value = %v, want %v", got, want)
			}
		})
	}
}

func TestLenCapEvaluation(t *testing.T) {
	const fixture = `package fixture

var Array [2]int
var Pointer *[2]int
var Arrays chan [2]int
var Pointers chan *[2]int
var Ints chan int
var Value int
var Flag bool
var Slice []int
var FloatValue float32
var ComplexValue complex64

func ArrayCall() [2]int { return [2]int{} }
func PointerCall() *[2]int { return nil }
func ScalarCall() int { return 1 }
func Operator(x, y int) int { return x + y }
func StructCall() struct { Value int } { return struct { Value int }{} }
var FactoryPointer *func() [2]int
type Box[T any] struct { Value T }
type Pair[A, B any] struct { First A; Second B }
var BoxValue struct { Value int }
var PairValue struct { First int; Second string }
func Generic[T any]() [2]int { return [2]int{} }
func GenericPair[A, B any]() [2]int { return [2]int{} }

type CastType struct { Value int }
const CastType_IsUntyped = true
func CastType_Cast(value int) CastType { return CastType{value} }

`
	for _, builtin := range []struct {
		name  string
		value string
	}{
		{"Len", "len"},
		{"Cap", "cap"},
	} {
		t.Run(builtin.name, func(t *testing.T) {
			for _, tt := range []struct {
				name      string
				wantConst bool
				build     func(*gogen.CodeBuilder, gogen.PkgRef)
			}{
				{"ArrayVariable", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("Array"))
				}},
				{"ArrayPointer", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("Pointer"))
				}},
				{"ArrayCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("ArrayCall")).Call(0)
				}},
				{"PointerCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("PointerCall")).Call(0)
				}},
				{"ArrayReceive", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("Arrays")).UnaryOp(token.ARROW)
				}},
				{"PointerReceive", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("Pointers")).UnaryOp(token.ARROW)
				}},
				{"LiteralCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("ScalarCall")).Call(0).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"LiteralReceive", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("Ints")).UnaryOp(token.ARROW).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Conversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(ref.Ref("Value")).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"PointerConversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.NewPointer(types.NewArray(types.Typ[types.Int], 2))).Val(nil).Call(1)
				}},
				{"ArrayConversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.NewArray(types.Typ[types.Int], 2)).Val(ref.Ref("Slice")).Call(1)
				}},
				{"PointerScalarConversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					typ := types.NewPointer(types.Typ[types.Int])
					cb.Typ(typ).Val(nil).Call(1).ArrayLit(types.NewArray(typ, 2), 1, false)
				}},
				{"GenericConversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					typ := cb.Pkg().Instantiate(ref.Ref("Box").Type(), []types.Type{types.Typ[types.Int]})
					cb.Typ(typ).Val(ref.Ref("BoxValue")).Call(1).ArrayLit(types.NewArray(typ, 2), 1, false)
				}},
				{"GenericPairConversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					typ := cb.Pkg().Instantiate(ref.Ref("Pair").Type(), []types.Type{types.Typ[types.Int], types.Typ[types.String]})
					cb.Typ(typ).Val(ref.Ref("PairValue")).Call(1).ArrayLit(types.NewArray(typ, 2), 1, false)
				}},
				{"GenericCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("Generic")).Typ(types.Typ[types.Int]).Index(1, 0).Call(0)
				}},
				{"GenericPairCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("GenericPair")).Typ(types.Typ[types.Int]).Typ(types.Typ[types.String]).
						Index(2, 0).Call(0)
				}},
				{"FunctionPointerCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(ref.Ref("FactoryPointer")).Elem().Call(0)
				}},
				{"ResolvedConversion", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					typ := &gogen.Element{
						Val:  &ast.Ident{Name: "int", Obj: ast.NewObj(ast.Typ, "int")},
						Type: gogen.NewTypeType(types.Typ[types.Int]),
					}
					cb.Val(typ).Val(ref.Ref("Value")).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"ConstantBuiltin", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("len")).Val("hi").Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"TypedComplex", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("complex")).
						Typ(types.Typ[types.Float32]).Val(1).Call(1).
						Typ(types.Typ[types.Float32]).Val(2).Call(1).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Complex64], 2), 1, false)
				}},
				{"TypedReal", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("real")).
						Typ(types.Typ[types.Complex64]).Val(&ast.BasicLit{Kind: token.IMAG, Value: "2i"}).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Float32], 2), 1, false)
				}},
				{"TypedImag", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("imag")).
						Typ(types.Typ[types.Complex64]).Val(&ast.BasicLit{Kind: token.IMAG, Value: "2i"}).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Float32], 2), 1, false)
				}},
				{"NonconstantComplexReal", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("complex")).Val(ref.Ref("FloatValue")).Val(2).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Complex64], 2), 1, false)
				}},
				{"NonconstantComplexImag", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("complex")).Val(1).Val(ref.Ref("FloatValue")).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Complex64], 2), 1, false)
				}},
				{"NonconstantReal", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("real")).Val(ref.Ref("ComplexValue")).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Float32], 2), 1, false)
				}},
				{"NonconstantImag", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("imag")).Val(ref.Ref("ComplexValue")).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Float32], 2), 1, false)
				}},
				{"Min", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("min")).Val(1).Val(2).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Max", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("max")).Val(1).Val(2).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Complex", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("complex")).Val(1).Val(2).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Complex128], 2), 1, false)
				}},
				{"Real", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("real")).
						Val(&ast.BasicLit{Kind: token.IMAG, Value: "2i"}).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Imag", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("imag")).
						Val(&ast.BasicLit{Kind: token.IMAG, Value: "2i"}).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"NonconstantBuiltin", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("len")).Val(ref.Ref("Slice")).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"NestedConstantBuiltin", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("len")).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 0, false).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"NestedNonconstantBuiltin", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Val(cb.Pkg().Builtin().Ref("len")).Val(ref.Ref("ScalarCall")).Call(0).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Sizeof", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Sizeof")).
						Val(ref.Ref("Array")).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Alignof", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Alignof")).
						Val(ref.Ref("Array")).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"Offsetof", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Offsetof")).
						Val(ref.Ref("BoxValue")).MemberVal("Value", 0).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"AlignofCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Alignof")).
						Val(ref.Ref("ArrayCall")).Call(0).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"OffsetofCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Offsetof")).
						Val(ref.Ref("StructCall")).Call(0).MemberVal("Value", 0).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"SizeofCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Sizeof")).
						Val(ref.Ref("ArrayCall")).Call(0).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"SizeofReceive", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Sizeof")).
						Val(ref.Ref("Arrays")).UnaryOp(token.ARROW).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"ClosureBody", true, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.NewClosure(nil, nil, false).BodyStart(cb.Pkg()).
						Val(ref.Ref("ScalarCall")).Call(0).EndStmt().End().
						ArrayLit(types.NewArray(types.NewSignatureType(nil, nil, nil, nil, nil, false), 2), 1, false)
				}},
				{"UntypedCast", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					typ := ref.Ref("CastType").Type()
					cb.Typ(typ).Val(1).Call(1)
					cb.ArrayLit(types.NewArray(typ, 2), 1, false)
				}},
				{"NestedUntypedCast", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					typ := ref.Ref("CastType").Type()
					cb.Val(cb.Pkg().Builtin().Ref("len")).Typ(typ).Val(1).Call(1).
						ArrayLit(types.NewArray(typ, 2), 1, false).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"UntypedCastInSizeof", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(cb.Pkg().Unsafe().Ref("Sizeof")).
						Typ(ref.Ref("CastType").Type()).Val(1).Call(1).Call(1).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"OperatorCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					params := types.NewTuple(
						types.NewParam(token.NoPos, ref.Types, "x", types.Typ[types.Int]),
						types.NewParam(token.NoPos, ref.Types, "y", types.Typ[types.Int]),
					)
					results := types.NewTuple(types.NewParam(token.NoPos, ref.Types, "", types.Typ[types.Int]))
					sig := gogen.NewTemplateSignature(nil, nil, params, results, false, token.ADD)
					fn := gogen.NewTemplateFunc(token.NoPos, ref.Types, "Operator", sig)
					cb.Val(fn).Val(1).Val(2).Call(2).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
				{"GeneratedConversionCall", false, func(cb *gogen.CodeBuilder, ref gogen.PkgRef) {
					cb.Typ(types.Typ[types.Int]).Val(ref.Ref("Flag")).Call(1).
						ArrayLit(types.NewArray(types.Typ[types.Int], 2), 1, false)
				}},
			} {
				t.Run(tt.name, func(t *testing.T) {
					gt := newGoxTest()
					if _, err := gt.LoadGoPackage("example.com/fixture", "fixture.go", fixture); err != nil {
						t.Fatal(err)
					}
					pkg := gt.NewPackage("example", "example")
					var cb *gogen.CodeBuilder
					if tt.wantConst {
						cb = pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "size")
					} else {
						cb = pkg.NewVarStart(token.NoPos, nil, "size")
					}
					cb.Val(pkg.Builtin().Ref(builtin.value))
					tt.build(cb, pkg.Import("example.com/fixture"))
					cb.Call(1)
					value := cb.Get(-1).CVal
					if tt.wantConst {
						if value == nil || !constant.Compare(value, token.EQL, constant.MakeInt64(2)) {
							t.Fatalf("constant value = %v, want 2", value)
						}
					} else if value != nil {
						t.Fatalf("constant value = %v, want nil", value)
					}
					cb.EndInit(1)
					var out bytes.Buffer
					if err := pkg.WriteTo(&out); err != nil {
						t.Fatal(err)
					}
					if _, err := gt.LoadGoPackage("example", "generated.go", out.String()); err != nil {
						t.Fatalf("generated source does not type check: %v\n%s", err, out.String())
					}
				})
			}
		})
	}
}

func TestCodeBuilderCallUntypedCast(t *testing.T) {
	for _, name := range []string{"Int128", "Uint128"} {
		t.Run(name, func(t *testing.T) {
			pkg := newXGoMainPackage()
			typ := pkg.Import("github.com/goplus/gogen/internal/builtin").Ref(name).Type()
			pkg.CB().Typ(typ).Val(1).Call(1)
			result := pkg.CB().Get(-1)
			if !types.Identical(result.Type, typ) {
				t.Fatalf("type = %v, want %v", result.Type, typ)
			}
			if result.CVal == nil || result.CVal.ExactString() != "1" {
				t.Fatalf("cast constant value = %v, want 1", result.CVal)
			}
		})
	}
}

func TestConstDecl(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	pkg.NewConstDefs(pkg.CB().Scope()).SetComments(nil).New(func(cb *gogen.CodeBuilder) int {
		cb.Val(1).Val(2).BinaryOp(token.ADD)
		return 1
	}, 0, token.NoPos, nil, "n")
	pkg.CB().NewConstStart(types.Typ[types.String], "x").
		Val("1").Val("2").BinaryOp(token.ADD).EndInit(1)
	pkg.CB().NewConstStart(types.Typ[types.String], "y").
		Val("Hello").EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	const n = 1 + 2
	const x string = "1" + "2"
	const y string = "Hello"
}
`)
}

func TestConstDecl2(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewConstDefs(pkg.Types.Scope()).
		New(func(cb *gogen.CodeBuilder) int {
			cb.Val(ctxRef(pkg, "iota"))
			return 1
		}, 0, token.NoPos, nil, "a").
		Next(1, token.NoPos, "_").
		Next(2, token.NoPos, "_").
		Next(3, token.NoPos, "b").
		New(func(cb *gogen.CodeBuilder) int {
			cb.Val(ctxRef(pkg, "iota"))
			return 1
		}, 4, token.NoPos, nil, "c")
	o := pkg.Types.Scope().Lookup("b")
	if v, ok := constant.Int64Val(o.(*types.Const).Val()); !ok || v != 3 {
		t.Fatal("TestConstDecl2 failed: b =", v)
	}
	o2 := pkg.Types.Scope().Lookup("c")
	if v, ok := constant.Int64Val(o2.(*types.Const).Val()); !ok || v != 4 {
		t.Fatal("TestConstDecl2 failed: c =", v)
	}
	domTest(t, pkg, `package main

const (
	a = iota
	_
	_
	b
	c = iota
)
`)
}

func TestConstDecl3(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewConstDefs(pkg.Types.Scope()).
		New(func(cb *gogen.CodeBuilder) int {
			cb.Val(1).Val(ctxRef(pkg, "iota")).BinaryOp(token.SHL)
			return 1
		}, 0, token.NoPos, types.Typ[types.Uint16], "a").
		Next(1, token.NoPos, "_").
		Next(2, token.NoPos, "_").
		Next(3, token.NoPos, "b")
	o := pkg.Types.Scope().Lookup("b")
	if v, ok := constant.Int64Val(o.(*types.Const).Val()); !ok || v != 8 {
		t.Fatal("TestConstDecl3 failed:", v)
	}
	domTest(t, pkg, `package main

const (
	a uint16 = 1 << iota
	_
	_
	b
)
`)
}

func TestConstDeclDoc(t *testing.T) {
	pkg := newMainPackage()
	defs := pkg.NewConstDefs(pkg.Types.Scope())

	a := defs.NewPos()
	a.Doc = &ast.CommentGroup{
		List: []*ast.Comment{
			{Text: "\n// a is a constant"},
			{Text: "// multi-line"},
		},
	}
	defs.NewAt(a, func(cb *gogen.CodeBuilder) int {
		cb.Val(1).Val(ctxRef(pkg, "iota")).BinaryOp(token.SHL)
		return 1
	}, 0, token.NoPos, types.Typ[types.Uint16], "a")

	b := defs.NewPos()
	b.Doc = &ast.CommentGroup{
		List: []*ast.Comment{
			{Text: "\n// b comments"},
		},
	}
	defs.NextAt(b, defs.F, 1, token.NoPos, "b")

	domTest(t, pkg, `package main

const (
	// a is a constant
	// multi-line
	a uint16 = 1 << iota
	// b comments
	b
)
`)
}

type fldAdder struct {
	Fields   []*types.Var
	pkgTypes *types.Package
}

func (p *fldAdder) addFld(idx int, name string, typ types.Type, embed bool) {
	fld := types.NewField(token.NoPos, p.pkgTypes, name, typ, embed)
	p.Fields = append(p.Fields, fld)
}

func TestClassDefsInitWithoutType(t *testing.T) {
	pkg := newMainPackage()
	fa := fldAdder{pkgTypes: pkg.Types}
	typ := pkg.NewTypeDefs().NewType("Rect", nil)
	recv := types.NewParam(token.NoPos, pkg.Types, "this", types.NewPointer(typ.Type()))
	defs := pkg.ClassDefsStart(recv, fa.addFld)
	defs.NewAndInit(func(cb *gogen.CodeBuilder) int {
		cb.Val(1).Val(2).BinaryOp(token.ADD).
			Val("1").Val("2").BinaryOp(token.ADD)
		return 2
	}, token.NoPos, nil, "n", "s")
	defs.End()
	typ.InitType(pkg, types.NewStruct(fa.Fields, nil))
	domTest(t, pkg, `package main

type Rect struct {
	n int
	s string
}

func (this *Rect) XGo_Init() *Rect {
	this.n, this.s = 1+2, "1"+"2"
	return this
}
`)
}

func TestClassDefsInitWithType(t *testing.T) {
	pkg := newMainPackage()
	fa := fldAdder{pkgTypes: pkg.Types}
	typ := pkg.NewTypeDefs().NewType("Rect", nil)
	recv := types.NewParam(token.NoPos, pkg.Types, "this", types.NewPointer(typ.Type()))
	defs := pkg.ClassDefsStart(recv, fa.addFld)
	defs.NewAndInit(func(cb *gogen.CodeBuilder) int {
		cb.Val(1).Val(2).BinaryOp(token.ADD).
			Val(5)
		return 2
	}, token.NoPos, types.Typ[types.Int], "a", "b")
	defs.End()
	typ.InitType(pkg, types.NewStruct(fa.Fields, nil))
	domTest(t, pkg, `package main

type Rect struct {
	a int
	b int
}

func (this *Rect) XGo_Init() *Rect {
	this.a, this.b = 1+2, 5
	return this
}
`)
}

func TestClassDefsInitPanic(t *testing.T) {
	defer func() {
		if e := recover(); e == nil {
			t.Fatal("no panic?")
		}
	}()
	pkg := newMainPackage()
	fa := fldAdder{pkgTypes: pkg.Types}
	typ := pkg.NewTypeDefs().NewType("Rect", nil)
	recv := types.NewParam(token.NoPos, pkg.Types, "this", types.NewPointer(typ.Type()))
	defs := pkg.ClassDefsStart(recv, fa.addFld)
	defs.NewAndInit(func(cb *gogen.CodeBuilder) int {
		panic("fail")
	}, token.NoPos, types.Typ[types.Int], "a", "b")
	defs.End()
	typ.InitType(pkg, types.NewStruct(fa.Fields, nil))
}

func TestClassDefsNoInit(t *testing.T) {
	pkg := newMainPackage()
	fa := fldAdder{pkgTypes: pkg.Types}
	typ := pkg.NewTypeDefs().NewType("Rect", nil)
	defs := pkg.ClassDefsStart(nil, fa.addFld)
	defs.NewAndInit(nil, token.NoPos, types.Typ[types.Int], "a", "b")
	defs.End()
	typ.InitType(pkg, types.NewStruct(fa.Fields, nil))
	domTest(t, pkg, `package main

type Rect struct {
	a int
	b int
}
`)
}

func TestClassDefsEmbedNoInit(t *testing.T) {
	pkg := newMainPackage()
	fa := fldAdder{pkgTypes: pkg.Types}
	typ := pkg.NewTypeDefs().NewType("Rect", nil)
	defs := pkg.ClassDefsStart(nil, fa.addFld)
	defs.NewAndInit(nil, token.NoPos, types.Typ[types.Int])
	defs.End()
	typ.InitType(pkg, types.NewStruct(fa.Fields, nil))
	domTest(t, pkg, `package main

type Rect struct {
	int
}
`)
}

func TestClassDefsEmbedInit(t *testing.T) {
	pkg := newMainPackage()
	fa := fldAdder{pkgTypes: pkg.Types}
	typ := pkg.NewTypeDefs().NewType("Rect", nil)
	recv := types.NewParam(token.NoPos, pkg.Types, "this", types.NewPointer(typ.Type()))
	defs := pkg.ClassDefsStart(recv, fa.addFld)
	defs.NewAndInit(func(cb *gogen.CodeBuilder) int {
		cb.Val(5)
		return 1
	}, token.NoPos, types.Typ[types.Int])
	defs.End()
	typ.InitType(pkg, types.NewStruct(fa.Fields, nil))
	domTest(t, pkg, `package main

type Rect struct {
	int
}

func (this *Rect) XGo_Init() *Rect {
	this.int = 5
	return this
}
`)
}

func TestDeleteVarDecl(t *testing.T) {
	pkg := newMainPackage()
	pkg.SetRedeclarable(true)
	scope := pkg.CB().Scope()
	defs := pkg.NewVarDefs(scope).SetComments(nil)
	decl := defs.New(token.NoPos, types.Typ[types.Int], "a", "b")
	defs.New(token.NoPos, types.Typ[types.String], "c")
	defs.New(token.NoPos, types.Typ[types.String], "s")
	if decl.Inited() {
		t.Fatal("TestDeleteVarDecl: inited?")
	}
	defs.Delete("b")
	defs.Delete("c")
	defs.NewAndInit(func(cb *gogen.CodeBuilder) int {
		cb.Val(10)
		return 1
	}, token.NoPos, types.Typ[types.Int], "b")
	if err := defs.Delete("b"); err != syscall.EACCES {
		t.Fatal("defs.Delete b failed:", err)
	}
	if err := defs.Delete("unknown"); err != syscall.ENOENT {
		t.Fatal("defs.Delete unknown failed:", err)
	}
	domTest(t, pkg, `package main

var (
	a int
	s string
	b int = 10
)
`)
}

func TestVarDecl(t *testing.T) {
	pkg := newMainPackage()
	scope := pkg.CB().Scope()
	decl := pkg.NewVarDefs(scope)
	decl.NewAndInit(func(cb *gogen.CodeBuilder) int {
		cb.Val(1).Val(2).BinaryOp(token.ADD).
			Val("1").Val("2").BinaryOp(token.ADD)
		return 2
	}, token.NoPos, nil, "n", "s")
	pkg.CB().NewVarStart(types.Typ[types.String], "x").
		Val("Hello, ").Val("XGo").BinaryOp(token.ADD).
		EndInit(1)
	if decl.New(token.NoPos, types.Typ[types.String], "y").Ref("y") == nil {
		t.Fatal("TestVarDecl failed: var y not found")
	}
	pkg.NewVarDefs(scope) // no variables, ignore
	domTest(t, pkg, `package main

var (
	n, s = 1 + 2, "1" + "2"
	y    string
)
var x string = "Hello, " + "XGo"
`)
}

func TestVarDeclNoBody(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewVarEx(pkg.Types.Scope(), token.NoPos, types.Typ[types.String], "x")
	domTest(t, pkg, `package main

var x string
`)
}

func TestVarDeclInFunc(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.String], "x", "y").
		NewVarStart(nil, "a", "_").Val(1).Val(2).BinaryOp(token.ADD).Val("Hi").EndInit(2).
		NewVarStart(nil, "n", "_").Val(fmt.Ref("Println")).Val(2).Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var x, y string
	var a, _ = 1 + 2, "Hi"
	var n, _ = fmt.Println(2)
}
`)
}

func TestDefineVar(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Int], "n").
		DefineVarStart(0, "n", "err").Val(fmt.Ref("Println")).Val(2).Call(1).EndInit(1).
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var n int
	n, err := fmt.Println(2)
}
`)
}

func TestFuncDoc(t *testing.T) {
	pkg := newMainPackage()
	fn := pkg.NewFunc(nil, "main", nil, nil, false).SetComments(pkg, comment("\n//go:noinline"))
	fn.BodyStart(pkg).End()
	if fn.Comments() == nil {
		t.Fatal("TestFuncDoc failed: no doc?")
	}
	domTest(t, pkg, `package main

//go:noinline
func main() {
}
`)
}

func TestFuncDoc2(t *testing.T) {
	pkg := newMainPackage()
	fn := pkg.NewFunc(nil, "main", nil, nil, false).SetComments(pkg, comment("\n/*\n doc\n*/"))
	fn.BodyStart(pkg).End()
	if fn.Comments() == nil {
		t.Fatal("TestFuncDoc2 failed: no doc?")
	}
	domTest(t, pkg, `package main

/*
 doc
*/
func main() {
}
`)
}

func TestFuncBasic(t *testing.T) {
	pkg := newMainPackage()
	v := newParam(pkg, token.NoPos, "v", gogen.TyByte)
	pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).End().Pkg().
		NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(v byte) {
}
func main() {
}
`)
}

func TestFuncDeclNoBody(t *testing.T) {
	pkg := newMainPackage()
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	_, err := pkg.NewFuncWith(token.NoPos, "foo", sig, nil)
	if err != nil {
		t.Fatal("pkg.NewFuncWith failed:", err)
	}
	domTest(t, pkg, `package main

func foo()
`)
}

func TestMethodDeclNoBody(t *testing.T) {
	pkg := newMainPackage()
	recv := types.NewParam(token.NoPos, pkg.Types, "p", types.NewPointer(types.NewNamed(
		types.NewTypeName(token.NoPos, pkg.Types, "T", nil), nil, nil,
	)))
	sig := types.NewSignatureType(recv, nil, nil, nil, nil, false)
	_, err := pkg.NewFuncWith(token.NoPos, "foo", sig, nil)
	if err != nil {
		t.Fatal("pkg.NewFuncWith failed:", err)
	}
	domTest(t, pkg, `package main

func (p *T) foo()
`)
}

func TestFuncVariadic(t *testing.T) {
	pkg := newMainPackage()
	v := newParam(pkg, token.NoPos, "v", types.NewSlice(gogen.TyByte))
	pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, true).BodyStart(pkg).End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(v ...byte) {
}
func main() {
}
`)
}

func TestInitFunc(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "init", nil, nil, false).BodyStart(pkg).End()
	pkg.NewFunc(nil, "init", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func init() {
}
func init() {
}
`)
}

func TestFuncAsParam(t *testing.T) {
	pkg := newMainPackage()
	v := newParam(pkg, token.NoPos, "v", types.NewSignatureType(nil, nil, nil, nil, nil, false))
	x := newParam(pkg, token.NoPos, "x", types.NewPointer(types.Typ[types.Bool]))
	y := newParam(pkg, token.NoPos, "y", types.NewChan(types.SendOnly, types.Typ[types.Bool]))
	z := newParam(pkg, token.NoPos, "z", types.Typ[types.UnsafePointer])
	pkg.NewFunc(nil, "foo", types.NewTuple(v, x, y, z), nil, false).BodyStart(pkg).End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

import "unsafe"

func foo(v func(), x *bool, y chan<- bool, z unsafe.Pointer) {
}
func main() {
}
`)
}

func TestNamedFuncAsParam(t *testing.T) {
	pkg := newMainPackage()
	typ := pkg.NewType("foo").InitType(pkg, types.NewSignatureType(nil, nil, nil, nil, nil, false))
	v := newParam(pkg, token.NoPos, "v", typ)
	pkg.NewFunc(nil, "bar", types.NewTuple(v), nil, false).BodyStart(pkg).
		VarVal("v").Call(0).EndStmt().
		End()
	domTest(t, pkg, `package main

type foo func()

func bar(v foo) {
	v()
}
`)
}

func TestDefOverloadFunc(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "bar__0", nil, nil, false).BodyStart(pkg).
		End()
	domTest(t, pkg, `package main

func bar__0() {
}
`)
}

func TestDefTemplateMethod(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "XGot_bar", nil, nil, false).BodyStart(pkg).
		End()
	domTest(t, pkg, `package main

func XGot_bar() {
}
`)
}

func TestBuiltinFunc(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	v := newParam(pkg, token.NoPos, "v", types.NewSlice(types.Typ[types.Int]))
	array := newParam(pkg, token.NoPos, "array", types.NewArray(types.Typ[types.Int], 10))
	pkg.NewFunc(nil, "foo", types.NewTuple(v, array), nil, false).BodyStart(pkg).
		NewVar(types.NewSlice(types.Typ[types.Int]), "a").NewVar(types.Typ[types.Int], "n").
		VarRef("a").
		/**/ Val(builtin.Ref("append")).Val(v).Val(1).Val(2).Call(3).
		/**/ Assign(1).EndStmt().
		VarRef("n").Val(builtin.Ref("len")).VarVal("a").Call(1).Assign(1).EndStmt().
		VarRef("n").Val(builtin.Ref("cap")).Val(array).Call(1).Assign(1).EndStmt().
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(v []int, array [10]int) {
	var a []int
	var n int
	a = append(v, 1, 2)
	n = len(a)
	n = cap(array)
}
func main() {
}
`)
}

func TestComplex(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "a").
		Val(ctxRef(pkg, "complex")).Val(1).Val(2).Call(2).
		EndInit(1)
	pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "b").
		Val(ctxRef(pkg, "real")).VarVal("a").Call(1).
		EndInit(1)
	pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "c").
		Val(ctxRef(pkg, "imag")).VarVal("a").Call(1).
		EndInit(1)
	domTest(t, pkg, `package main

const a = complex(1, 2)
const b = real(a)
const c = imag(a)
`)
}

func TestMinMax(t *testing.T) {
	t.Run("IntConsts", func(t *testing.T) {
		pkg := newMainPackage()
		builtin := pkg.Builtin()
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "a").
			Val(builtin.Ref("min")).Val(3).Val(1).Val(2).Call(3).
			EndInit(1)
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "b").
			Val(builtin.Ref("max")).Val(3).Val(1).Val(2).Call(3).
			EndInit(1)
		domTest(t, pkg, `package main

const a = min(3, 1, 2)
const b = max(3, 1, 2)
`)
	})

	t.Run("FloatConsts", func(t *testing.T) {
		pkg := newMainPackage()
		builtin := pkg.Builtin()
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "a").
			Val(builtin.Ref("min")).Val(3.5).Val(1.2).Call(2).
			EndInit(1)
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "b").
			Val(builtin.Ref("max")).Val(3.5).Val(1.2).Call(2).
			EndInit(1)
		domTest(t, pkg, `package main

const a = min(3.5, 1.2)
const b = max(3.5, 1.2)
`)
	})

	t.Run("StringConsts", func(t *testing.T) {
		pkg := newMainPackage()
		builtin := pkg.Builtin()
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "a").
			Val(builtin.Ref("min")).Val("banana").Val("apple").Call(2).
			EndInit(1)
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "b").
			Val(builtin.Ref("max")).Val("banana").Val("apple").Call(2).
			EndInit(1)
		domTest(t, pkg, `package main

const a = min("banana", "apple")
const b = max("banana", "apple")
`)
	})

	t.Run("TypedConsts", func(t *testing.T) {
		pkg := newMainPackage()
		builtin := pkg.Builtin()
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, types.Typ[types.Int], "a").
			Val(builtin.Ref("min")).Val(5).Val(3).Call(2).
			EndInit(1)
		pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, types.Typ[types.Int], "b").
			Val(builtin.Ref("max")).Val(5).Val(3).Call(2).
			EndInit(1)
		domTest(t, pkg, `package main

const a int = min(5, 3)
const b int = max(5, 3)
`)
	})

	t.Run("WithVariables", func(t *testing.T) {
		pkg := newMainPackage()
		builtin := pkg.Builtin()
		pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
			NewVar(types.Typ[types.Int], "x").
			NewVar(types.Typ[types.Int], "y").
			DefineVarStart(token.NoPos, "a").
			Val(builtin.Ref("min")).VarVal("x").VarVal("y").Call(2).EndInit(1).
			DefineVarStart(token.NoPos, "b").
			Val(builtin.Ref("max")).VarVal("x").VarVal("y").Call(2).EndInit(1).
			Val(ctxRef(pkg, "println")).VarVal("a").VarVal("b").Call(2).EndStmt().
			End()
		domTest(t, pkg, `package main

func main() {
	var x int
	var y int
	a := min(x, y)
	b := max(x, y)
	println(a, b)
}
`)
	})
}

func TestClose(t *testing.T) {
	pkg := newMainPackage()
	tyChan := types.NewChan(types.SendOnly, types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", types.NewTuple(newParam(pkg, token.NoPos, "c", tyChan)), nil, false).BodyStart(pkg).
		Val(ctxRef(pkg, "close")).VarVal("c").Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

func foo(c chan<- int) {
	close(c)
}
`)
}

func TestAppend(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	tySlice := types.NewSlice(types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", types.NewTuple(newParam(pkg, token.NoPos, "a", tySlice)), nil, false).BodyStart(pkg).
		NewVar(tySlice, "b").VarRef(ctxRef(pkg, "b")).Val(builtin.Ref("append")).
		VarVal("b").VarVal("a").Call(2, true).Assign(1).EndStmt().
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(a []int) {
	var b []int
	b = append(b, a...)
}
func main() {
}
`)
}

func TestAppend2(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	tySlice := pkg.NewType("T").InitType(pkg, types.NewSlice(types.Typ[types.Int]))
	pkg.NewFunc(nil, "foo", types.NewTuple(newParam(pkg, token.NoPos, "a", tySlice)), nil, false).BodyStart(pkg).
		NewVar(tySlice, "b").VarRef(ctxRef(pkg, "b")).Val(builtin.Ref("append")).
		VarVal("b").VarVal("a").Call(2, true).Assign(1).EndStmt().
		End()
	domTest(t, pkg, `package main

type T []int

func foo(a T) {
	var b T
	b = append(b, a...)
}
`)
}

func TestAppendString(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	tySlice := types.NewSlice(types.Typ[types.Byte])
	pkg.NewFunc(nil, "foo", types.NewTuple(newParam(pkg, token.NoPos, "a", tySlice)), nil, false).BodyStart(pkg).
		VarRef(ctxRef(pkg, "a")).Val(builtin.Ref("append")).
		VarVal("a").Val("Hi").Call(2, true).Assign(1).EndStmt().
		End()
	domTest(t, pkg, `package main

func foo(a []uint8) {
	a = append(a, "Hi"...)
}
`)
}

func TestCopyString(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	tySlice := types.NewSlice(types.Typ[types.Byte])
	pkg.NewFunc(nil, "foo", types.NewTuple(newParam(pkg, token.NoPos, "a", tySlice)), nil, false).BodyStart(pkg).
		NewVarStart(types.Typ[types.Int], "n").Val(builtin.Ref("copy")).
		VarVal("a").Val("Hi").Call(2).EndInit(1).
		End()
	domTest(t, pkg, `package main

func foo(a []uint8) {
	var n int = copy(a, "Hi")
}
`)
}

func TestUnsafeFunc(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	tyT := pkg.NewType("T").InitType(pkg, typ)
	tyUintptr := types.Typ[types.Uintptr]
	builtin := pkg.Builtin()
	unsafe := gogen.PkgRef{types.Unsafe}
	pkg.NewFunc(nil, "test", nil, nil, false).BodyStart(pkg).
		NewVar(tyT, "a").NewVar(tyUintptr, "r").
		VarRef(ctxRef(pkg, "r")).Val(unsafe.Ref("Sizeof")).VarVal("a").Call(1).Assign(1).EndStmt().
		VarRef(ctxRef(pkg, "r")).Val(unsafe.Ref("Alignof")).VarVal("a").Call(1).Assign(1).EndStmt().
		VarRef(ctxRef(pkg, "r")).Val(unsafe.Ref("Offsetof")).VarVal("a").MemberVal("y", 0).Call(1).Assign(1).EndStmt().
		Val(builtin.Ref("println")).VarRef(ctxRef(pkg, "r")).Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "unsafe"

type T struct {
	x int
	y string
}

func test() {
	var a T
	var r uintptr
	r = unsafe.Sizeof(a)
	r = unsafe.Alignof(a)
	r = unsafe.Offsetof(a.y)
	println(r)
}
`)
}

func TestUnsafeFunc2(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	unsafe := pkg.Unsafe()
	tyUP := types.Typ[types.UnsafePointer]
	tyInt := types.Typ[types.Int]
	pkg.NewFunc(nil, "test17", nil, nil, false).BodyStart(pkg).
		NewVar(tyUP, "a").NewVar(tyUP, "r").
		NewVarStart(nil, "ar").
		Val(1).Val(2).Val(3).ArrayLit(types.NewArray(tyInt, 3), 3).EndInit(1).
		NewVar(types.NewSlice(tyInt), "r2").
		VarRef(ctxRef(pkg, "r")).Val(unsafe.Ref("Add")).VarVal("a").Val(10).Call(2).Assign(1).EndStmt().
		VarRef(ctxRef(pkg, "r2")).Val(unsafe.Ref("Slice")).Val(ctxRef(pkg, "ar")).Val(0).Index(1, 0).UnaryOp(token.AND).Val(3).Call(2).Assign(1).EndStmt().
		Val(builtin.Ref("println")).VarRef(ctxRef(pkg, "r")).VarRef(ctxRef(pkg, "r2")).Call(2).EndStmt().
		End()
	domTest(t, pkg, `package main

import "unsafe"

func test17() {
	var a unsafe.Pointer
	var r unsafe.Pointer
	var ar = [3]int{1, 2, 3}
	var r2 []int
	r = unsafe.Add(a, 10)
	r2 = unsafe.Slice(&ar[0], 3)
	println(r, r2)
}
`)
}

func TestUnsafeConst(t *testing.T) {
	pkg := newMainPackage()
	unsafe_ := pkg.Unsafe()
	fieldsM := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "m", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "n", types.Typ[types.String], false),
	}
	typM := types.NewStruct(fieldsM, nil)
	tyM := pkg.NewType("M").InitType(pkg, typM)
	fieldsT := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
		types.NewField(token.NoPos, pkg.Types, "", tyM, true),
	}
	typT := types.NewStruct(fieldsT, nil)
	tyT := pkg.NewType("T").InitType(pkg, typT)
	pkg.CB().NewVar(tyT, "t")
	pkg.CB().NewConstStart(nil, "c1").
		Val(unsafe_.Ref("Sizeof")).Val(100).Call(1).EndInit(1)
	pkg.CB().NewConstStart(nil, "c2").
		Val(unsafe_.Ref("Sizeof")).Val(ctxRef(pkg, "t")).Call(1).EndInit(1)
	pkg.CB().NewConstStart(nil, "c3").
		Val(unsafe_.Ref("Alignof")).Val("hello").Call(1).EndInit(1)
	pkg.CB().NewConstStart(nil, "c4").
		Val(unsafe_.Ref("Alignof")).Val(ctxRef(pkg, "t")).Call(1).EndInit(1)
	pkg.CB().NewConstStart(nil, "c5").
		Val(unsafe_.Ref("Offsetof")).Val(ctxRef(pkg, "t")).MemberVal("y", 0).Call(1).EndInit(1)
	pkg.CB().NewConstStart(nil, "c6").
		Val(unsafe_.Ref("Offsetof")).Val(ctxRef(pkg, "t")).MemberVal("n", 0).Call(1).EndInit(1)

	domTest(t, pkg, `package main

import "unsafe"

type M struct {
	m int
	n string
}
type T struct {
	x int
	y string
	M
}

var t T

const c1 = unsafe.Sizeof(100)
const c2 = unsafe.Sizeof(t)
const c3 = unsafe.Alignof("hello")
const c4 = unsafe.Alignof(t)
const c5 = unsafe.Offsetof(t.y)
const c6 = unsafe.Offsetof(t.n)
`)
	c1 := pkg.CB().Val(unsafe_.Ref("Sizeof")).Val(ctxRef(pkg, "t")).Call(1).Get(-1)
	if v, ok := constant.Int64Val(c1.CVal); !ok || uintptr(v) != (unsafe.Sizeof(int(0))*2+unsafe.Sizeof("")*2) {
		t.Fatalf("unsafe.Sizeof(t) %v", c1.CVal)
	}
	c2 := pkg.CB().Val(unsafe_.Ref("Alignof")).Val(ctxRef(pkg, "t")).Call(1).Get(-1)
	if v, ok := constant.Int64Val(c2.CVal); !ok || uintptr(v) != unsafe.Alignof("") {
		t.Fatalf("unsafe.Alignof(t) %v", c2.CVal)
	}
	c3 := pkg.CB().Val(unsafe_.Ref("Offsetof")).Val(ctxRef(pkg, "t")).MemberVal("y", 0).Call(1).Get(-1)
	if v, ok := constant.Int64Val(c3.CVal); !ok || uintptr(v) != unsafe.Sizeof(int(0)) {
		t.Fatalf("unsafe.Offsetof(t.y) %v", c3.CVal)
	}
	c4 := pkg.CB().Val(unsafe_.Ref("Offsetof")).Val(ctxRef(pkg, "t")).MemberVal("n", 0).Call(1).Get(-1)
	if v, ok := constant.Int64Val(c4.CVal); !ok || uintptr(v) != (unsafe.Sizeof(int(0))*2+unsafe.Sizeof("")) {
		t.Fatalf("unsafe.Offsetof(t.n) %v", c4.CVal)
	}
}

func TestEmptyInterface(t *testing.T) {
	pkg := newMainPackage()
	v := newParam(pkg, token.NoPos, "v", types.NewSlice(gogen.TyEmptyInterface))
	pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, true).BodyStart(pkg).End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(v ...interface{}) {
}
func main() {
}
`)
}

func TestInterfaceMethods(t *testing.T) {
	pkg := newMainPackage()
	methods := []*types.Func{
		types.NewFunc(token.NoPos, pkg.Types, "Bar", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
	}
	tyInterf := types.NewInterfaceType(methods, nil).Complete()
	bar := pkg.NewType("bar").InitType(pkg, tyInterf)
	b := newParam(pkg, token.NoPos, "b", bar)
	v := newParam(pkg, token.NoPos, "v", types.NewSlice(tyInterf))
	pkg.NewFunc(nil, "foo", types.NewTuple(b, v), nil, true).BodyStart(pkg).
		Val(b).MemberVal("Bar", 0).Call(0).EndStmt().
		Val(v).Val(0).Index(1, 0).MemberVal("Bar", 0).Call(0).EndStmt().
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

type bar interface {
	Bar()
}

func foo(b bar, v ...interface {
	Bar()
}) {
	b.Bar()
	v[0].Bar()
}
func main() {
}
`)
}

func TestFuncCall(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1, false).EndStmt().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	fmt.Println("Hello")
}
`)
}

func TestFuncCallEllipsis(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	v := newParam(pkg, token.NoPos, "v", types.NewSlice(types.NewInterfaceType(nil, nil).Complete()))
	pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, true).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val(v).Call(1, true).EndStmt().
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

import "fmt"

func foo(v ...interface{}) {
	fmt.Println(v...)
}
func main() {
}
`)
}

func TestDelayedLoadUnused(t *testing.T) {
	pkg := newMainPackage()
	println := gogen.NewOverloadFunc(token.NoPos, pkg.Types, "println", pkg.Import("fmt").Ref("Println"))
	pkg.Types.Scope().Insert(println)
	format := newParam(pkg, token.NoPos, "format", types.Typ[types.String])
	args := newParam(pkg, token.NoPos, "args", types.NewSlice(gogen.TyEmptyInterface))
	n := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	err := newParam(pkg, token.NoPos, "", types.Universe.Lookup("error").Type())
	pkg.NewFunc(nil, "foo", types.NewTuple(format, args), types.NewTuple(n, err), true).BodyStart(pkg).
		ZeroLit(types.Typ[types.Int]).ZeroLit(types.Universe.Lookup("error").Type()).Return(2).
		End()
	domTest(t, pkg, `package main

func foo(format string, args ...interface{}) (int, error) {
	return 0, nil
}
`)
}

func TestDelayedLoadUsed(t *testing.T) {
	pkg := newMainPackage()
	printf := gogen.NewOverloadFunc(token.NoPos, pkg.Types, "printf", pkg.Import("fmt").Ref("Printf"))
	pkg.Types.Scope().Insert(printf)
	format := newParam(pkg, token.NoPos, "format", types.Typ[types.String])
	args := newParam(pkg, token.NoPos, "args", types.NewSlice(gogen.TyEmptyInterface))
	n := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	err := newParam(pkg, token.NoPos, "", types.Universe.Lookup("error").Type())
	pkg.NewFunc(nil, "foo", types.NewTuple(format, args), types.NewTuple(n, err), true).BodyStart(pkg).
		Val(printf).Val(format).Val(args).Call(2, true).Return(1).
		End()
	domTest(t, pkg, `package main

import "fmt"

func foo(format string, args ...interface{}) (int, error) {
	return fmt.Printf(format, args...)
}
`)
}

func TestIf(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		/**/ If().DefineVarStart(0, "x").Val(3).EndInit(1).
		/******/ Val(ctxRef(pkg, "x")).Val(1).BinaryOp(token.GTR).Then().
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val("OK!").Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	if x := 3; x > 1 {
		fmt.Println("OK!")
	}
}
`)
}

func TestIfElse(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		/**/ If().DefineVarStart(0, "x").Val(3).EndInit(1).
		/******/ Val(ctxRef(pkg, "x")).Val(1).BinaryOp(token.GTR).Then().
		/******/ Val(fmt.Ref("Println")).Val("OK!").Call(1).EndStmt().
		/**/ Else().If().Val(ctxRef(pkg, "x")).Val(0).BinaryOp(token.GTR).Then().
		/******/ Val(fmt.Ref("Println")).Val("Hi").Call(1).EndStmt().
		/****/ Else().
		/******/ Val(fmt.Ref("Println")).Val("Error!").Call(1).EndStmt().
		/****/ End().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	if x := 3; x > 1 {
		fmt.Println("OK!")
	} else if x > 0 {
		fmt.Println("Hi")
	} else {
		fmt.Println("Error!")
	}
}
`)
}

func TestGoto(t *testing.T) {
	pkg := newMainPackage()
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	l := cb.NewLabel(token.NoPos, token.NoPos, "retry")
	cb.Label(l).Goto(l).
		End()
	domTest(t, pkg, `package main

func main() {
retry:
	goto retry
}
`)
}

func TestMultiLabel(t *testing.T) {
	pkg := newMainPackage()
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	l := cb.NewLabel(token.NoPos, token.NoPos, "retry")
	l2 := cb.NewLabel(token.NoPos, token.NoPos, "retry2")
	cb.Label(l).Label(l2).Goto(l).Goto(l2).
		End()
	domTest(t, pkg, `package main

func main() {
retry:
	;
retry2:
	goto retry
	goto retry2
}
`)
}

func TestBreakContinue(t *testing.T) { // TODO: check invalid syntax
	pkg := newMainPackage()
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	l := cb.NewLabel(token.NoPos, token.NoPos, "retry")
	cb.Label(l).Break(nil).Continue(nil).
		Break(l).Continue(l).
		End()
	domTest(t, pkg, `package main

func main() {
retry:
	break
	continue
	break retry
	continue retry
}
`)
}

func TestGoDefer(t *testing.T) { // TODO: check invalid syntax
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hi").Call(1).Go().
		Val(fmt.Ref("Println")).Val("XGo").Call(1).Defer().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	go fmt.Println("Hi")
	defer fmt.Println("XGo")
}
`)
}

func TestSwitch(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		/**/ Switch().DefineVarStart(0, "x").Val(3).EndInit(1).Val(ctxRef(pkg, "x")).Then(). // switch x := 3; x {
		/**/ Case().Val(1).Val(2).Then(). // case 1, 2:
		/******/ Val(fmt.Ref("Println")).Val("1 or 2").Call(1).EndStmt().
		/******/ End().
		/**/ Case().Val(3).Then(). // case 3:
		/******/ Val(fmt.Ref("Println")).Val("3").Call(1).EndStmt().
		/******/ End().
		/**/ DefaultThen(). // default:
		/******/ Val(fmt.Ref("Println")).Val("other").Call(1).EndStmt().
		/******/ End().
		/**/ End(). // end switch
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	switch x := 3; x {
	case 1, 2:
		fmt.Println("1 or 2")
	case 3:
		fmt.Println("3")
	default:
		fmt.Println("other")
	}
}
`)
}

func TestSwitchNoTag(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		/**/ DefineVarStart(0, "x").Val(3).EndInit(1).
		/**/ Switch().None().Then(). // switch {
		/**/ Case().Val(ctxRef(pkg, "x")).Val(2).BinaryOp(token.EQL).Then(). // case x == 2:
		/******/ Val(fmt.Ref("Println")).Val("x = 2").Call(1).EndStmt().
		/******/ Fallthrough().
		/******/ End().
		/**/ Case().Val(ctxRef(pkg, "x")).Val(3).BinaryOp(token.LSS).Then(). // case x < 3:
		/******/ Val(fmt.Ref("Println")).Val("x < 3").Call(1).EndStmt().
		/******/ End().
		/**/ DefaultThen(). // default:
		/******/ Val(fmt.Ref("Println")).Val("other").Call(1).EndStmt().
		/******/ End().
		/**/ End(). // end switch
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	x := 3
	switch {
	case x == 2:
		fmt.Println("x = 2")
		fallthrough
	case x < 3:
		fmt.Println("x < 3")
	default:
		fmt.Println("other")
	}
}
`)
}

func TestFor(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		/**/ For().DefineVarStart(0, "i").Val(0).EndInit(1). // for i := 0; i < len("Hello"); i=i+1 {
		/******/ Val(ctxRef(pkg, "i")).Val(ctxRef(pkg, "len")).Val("Hello").Call(1).BinaryOp(token.LSS).Then().
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		/******/ Post().
		/******/ VarRef(ctxRef(pkg, "i")).Val(ctxRef(pkg, "i")).Val(1).BinaryOp(token.ADD).Assign(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	for i := 0; i < len("Hello"); i = i + 1 {
		fmt.Println(i)
	}
}
`)
}

func TestLoopFor(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		/**/ For().None().Then(). // for {
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val("Hi").Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	for {
		fmt.Println("Hi")
	}
}
`)
}

func TestLabeledFor(t *testing.T) {
	pkg := newMainPackage()
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	l := cb.NewLabel(token.NoPos, token.NoPos, "label")
	cb.Label(l).
		/**/ For().DefineVarStart(0, "i").Val(0).EndInit(1). // for i := 0; i < 10; i=i+1 {
		/******/ Val(ctxRef(pkg, "i")).Val(10).BinaryOp(token.LSS).Then().
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		/******/ Break(l).
		/******/ Post().
		/******/ VarRef(ctxRef(pkg, "i")).Val(ctxRef(pkg, "i")).Val(1).BinaryOp(token.ADD).Assign(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
label:
	for i := 0; i < 10; i = i + 1 {
		fmt.Println(i)
		break label
	}
}
`)
}

func TestForRange(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "a").Val(1).Val(1.2).Val(3).SliceLit(nil, 3).EndInit(1).
		/**/ ForRange("i").VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	a := []float64{1, 1.2, 3}
	for i := range a {
		fmt.Println(i)
	}
}
`)
}

func TestForRange2(t *testing.T) {
	pkg := newMainPackage()
	typ := pkg.NewType("T").InitType(pkg, types.NewSlice(types.Typ[types.Float64]))
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "a").Val(1).Val(1.2).Val(3).SliceLit(typ, 3).EndInit(1).
		/**/ ForRange("i").VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

type T []float64

func main() {
	a := T{1, 1.2, 3}
	for i := range a {
		fmt.Println(i)
	}
}
`)
}

func TestForRange3(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		ForRange().Val("Hi").RangeAssignThen(token.NoPos).End().
		End()
	domTest(t, pkg, `package main

func main() {
	for range "Hi" {
	}
}
`)
}

func TestForRangeChan(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.NewChan(types.SendRecv, types.Typ[types.Int]), "a").
		/**/ ForRange("_", "i").VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var a chan int
	for i := range a {
		fmt.Println(i)
	}
}
`)
}

func TestForRangeKV(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "a").Val(1).Val(1.2).Val(3).ArrayLit(types.NewArray(types.Typ[types.Float64], 3), 3).EndInit(1).
		/**/ ForRange("_", "x").VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "x")).Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	a := [3]float64{1, 1.2, 3}
	for _, x := range a {
		fmt.Println(x)
	}
}
`)
}

func TestForRangeArrayPointer(t *testing.T) {
	pkg := newMainPackage()
	v := newParam(pkg, token.NoPos, "a", types.NewPointer(types.NewArray(types.Typ[types.Float64], 3)))
	pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
		/**/ ForRange("_", "x").VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "x")).Call(1).EndStmt().
		/**/ End().
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

import "fmt"

func foo(a *[3]float64) {
	for _, x := range a {
		fmt.Println(x)
	}
}
func main() {
}
`)
}

func TestForRangeNoAssign(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "a").Val(1).Val(1.2).Val(3).SliceLit(nil, 3).EndInit(1).
		/**/ ForRange().VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val("Hi").Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	a := []float64{1, 1.2, 3}
	for range a {
		fmt.Println("Hi")
	}
}
`)
}

func TestForRangeAssignKV(t *testing.T) {
	pkg := newMainPackage()
	tyString := types.Typ[types.String]
	tyInt := types.Typ[types.Int]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyString, "k").NewVar(tyInt, "v").
		DefineVarStart(0, "a").Val("a").Val(1).Val("b").Val(3).MapLit(nil, 4).EndInit(1).
		/**/ ForRange().VarRef(ctxRef(pkg, "k")).VarRef(ctxRef(pkg, "v")).VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "k")).VarVal("v").Call(2).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var k string
	var v int
	a := map[string]int{"a": 1, "b": 3}
	for k, v = range a {
		fmt.Println(k, v)
	}
}
`)
}

func TestForRangeAssign(t *testing.T) {
	pkg := newMainPackage()
	tyBool := types.Typ[types.Bool]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyBool, "k").
		NewVar(types.NewChan(types.SendRecv, tyBool), "a").
		/**/ ForRange().VarRef(ctxRef(pkg, "k")).VarVal("a").RangeAssignThen(token.NoPos).
		/******/ Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "k")).Call(1).EndStmt().
		/**/ End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var k bool
	var a chan bool
	for k = range a {
		fmt.Println(k)
	}
}
`)
}

func TestForRangeFunc0(t *testing.T) {
	// Test range over func(yield func() bool) - 0 values
	pkg := newMainPackage()
	// Define iterator function type: func(yield func() bool)
	yieldSig := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.Bool])), false)
	yieldParam := newParam(pkg, token.NoPos, "yield", yieldSig)
	iterSig := types.NewTuple(yieldParam)

	// Define foo function
	pkg.NewFunc(nil, "foo", iterSig, nil, false).BodyStart(pkg).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		ForRange().Val(ctxRef(pkg, "foo")).RangeAssignThen(token.NoPos).
		Val(pkg.Import("fmt").Ref("Println")).Val("Hi").Call(1).EndStmt().
		End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func foo(yield func() bool) {
}
func main() {
	for range foo {
		fmt.Println("Hi")
	}
}
`)
}

func TestForRangeFunc1(t *testing.T) {
	// Test range over func(yield func(V) bool) - 1 value
	pkg := newMainPackage()
	// Define iterator function type: func(yield func(string) bool)
	yieldParamV := types.NewVar(token.NoPos, nil, "v", types.Typ[types.String])
	yieldRet := types.NewVar(token.NoPos, nil, "", types.Typ[types.Bool])
	yieldSig := types.NewSignatureType(nil, nil, nil, types.NewTuple(yieldParamV), types.NewTuple(yieldRet), false)
	iterParam := newParam(pkg, token.NoPos, "yield", yieldSig)
	iterSig := types.NewTuple(iterParam)

	// Define bar function
	pkg.NewFunc(nil, "bar", iterSig, nil, false).BodyStart(pkg).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		ForRange("v").Val(ctxRef(pkg, "bar")).RangeAssignThen(token.NoPos).
		Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "v")).Call(1).EndStmt().
		End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func bar(yield func(v string) bool) {
}
func main() {
	for v := range bar {
		fmt.Println(v)
	}
}
`)
}

func TestForRangeFunc2(t *testing.T) {
	// Test range over func(yield func(K, V) bool) - 2 values (key-value pairs)
	pkg := newMainPackage()
	// Define iterator function type: func(yield func(string, int) bool)
	yieldParamK := types.NewVar(token.NoPos, nil, "k", types.Typ[types.String])
	yieldParamV := types.NewVar(token.NoPos, nil, "v", types.Typ[types.Int])
	yieldRet := types.NewVar(token.NoPos, nil, "", types.Typ[types.Bool])
	yieldSig := types.NewSignatureType(nil, nil, nil, types.NewTuple(yieldParamK, yieldParamV), types.NewTuple(yieldRet), false)
	iterParam := newParam(pkg, token.NoPos, "yield", yieldSig)
	iterSig := types.NewTuple(iterParam)

	// Define weekdays function
	pkg.NewFunc(nil, "weekdays", iterSig, nil, false).BodyStart(pkg).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		ForRange("k", "v").Val(ctxRef(pkg, "weekdays")).RangeAssignThen(token.NoPos).
		Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "k")).Val(ctxRef(pkg, "v")).Call(2).EndStmt().
		End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func weekdays(yield func(k string, v int) bool) {
}
func main() {
	for k, v := range weekdays {
		fmt.Println(k, v)
	}
}
`)
}

func TestForRangeInt(t *testing.T) {
	// Test range over integer: for i := range 10
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		ForRange("i").Val(10).RangeAssignThen(token.NoPos).
		Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	for i := range 10 {
		fmt.Println(i)
	}
}
`)
}

func TestForRangeIntNoVar(t *testing.T) {
	// Test range over integer with no variable: for range 10
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		ForRange().Val(10).RangeAssignThen(token.NoPos).End().
		End()
	domTest(t, pkg, `package main

func main() {
	for range 10 {
	}
}
`)
}

func TestForRangeIntTyped(t *testing.T) {
	// Test range over typed integer: for i := range uint8(n)
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "n").Val(10, source("10", 1, 1)).EndInit(1).
		ForRange("i").VarVal("n").RangeAssignThen(token.NoPos).
		Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	n := 10
	for i := range n {
		fmt.Println(i)
	}
}
`)
}

func TestForRangeIntAssign(t *testing.T) {
	// Test range over integer with assignment: for i = range 10
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Int], "i").
		ForRange().
		VarRef(ctxRef(pkg, "i")).
		Val(10).
		RangeAssignThen(token.NoPos).
		Val(pkg.Import("fmt").Ref("Println")).Val(ctxRef(pkg, "i")).Call(1).EndStmt().
		End().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var i int
	for i = range 10 {
		fmt.Println(i)
	}
}
`)
}

func TestReturn(t *testing.T) {
	pkg := newMainPackage()
	format := newParam(pkg, token.NoPos, "format", types.Typ[types.String])
	args := newParam(pkg, token.NoPos, "args", types.NewSlice(gogen.TyEmptyInterface))
	n := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	err := newParam(pkg, token.NoPos, "", types.Universe.Lookup("error").Type())
	pkg.NewFunc(nil, "foo", types.NewTuple(format, args), types.NewTuple(n, err), true).BodyStart(pkg).
		Val(pkg.Import("fmt").Ref("Printf")).Val(format).Val(args).Call(2, true).Return(1).
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

import "fmt"

func foo(format string, args ...interface{}) (int, error) {
	return fmt.Printf(format, args...)
}
func main() {
}
`)
}

func TestReturnExpr(t *testing.T) {
	pkg := newMainPackage()
	format := newParam(pkg, token.NoPos, "format", types.Typ[types.String])
	args := newParam(pkg, token.NoPos, "args", types.NewSlice(gogen.TyEmptyInterface))
	n := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	err := newParam(pkg, token.NoPos, "", types.Universe.Lookup("error").Type())
	pkg.NewFunc(nil, "foo", types.NewTuple(format, args), types.NewTuple(n, err), true).BodyStart(pkg).
		Val(0).Val(types.Universe.Lookup("nil")).Return(2).
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(format string, args ...interface{}) (int, error) {
	return 0, nil
}
func main() {
}
`)
}

func TestReturnNamedResults(t *testing.T) {
	pkg := newMainPackage()
	format := newParam(pkg, token.NoPos, "format", types.Typ[types.String])
	args := newParam(pkg, token.NoPos, "args", types.NewSlice(gogen.TyEmptyInterface))
	n := newParam(pkg, token.NoPos, "n", types.Typ[types.Int])
	err := newParam(pkg, token.NoPos, "err", types.Universe.Lookup("error").Type())
	pkg.NewFunc(nil, "foo", types.NewTuple(format, args), types.NewTuple(n, err), true).BodyStart(pkg).
		VarRef(pkg.CB().Scope().Lookup("n")).VarRef(err).Val(1).Val(nil).Assign(2).
		Return(0).
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(format string, args ...interface{}) (n int, err error) {
	n, err = 1, nil
	return
}
func main() {
}
`)
}

func TestImport(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")

	v := newParam(pkg, token.NoPos, "v", types.NewSlice(gogen.TyByte))
	pkg.NewFunc(nil, "fmt", types.NewTuple(v), nil, false).BodyStart(pkg).End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import fmt1 "fmt"

func fmt(v []byte) {
}
func main() {
	fmt1.Println("Hello")
}
`)
}

func TestMultiFiles(t *testing.T) {
	pkg := newMainPackage()

	_, err := pkg.SetCurFile("a.go", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()

	_, err = pkg.SetCurFile("b.go", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	pkg.NewFunc(nil, "demo", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()

	domTestEx(t, pkg, `package main

import "fmt"

func main() {
	fmt.Println("Hello")
}
`, "a.go")

	domTestEx(t, pkg, `package main

import "fmt"

func demo() {
	fmt.Println("Hello")
}
`, "b.go")
}

type FmtPatchImporter struct{}

func (m *FmtPatchImporter) Import(path string) (pkg *types.Package, err error) {
	if path == "fmt@patch" {
		fmtPkg, _ := gblImp.Import("fmt")
		fmtPrintfObj := fmtPkg.Scope().Lookup("Printf")
		patchPkg := types.NewPackage(path, "fmt")
		patchPrintfObj := types.NewFunc(fmtPrintfObj.Pos(), patchPkg, "Printf", fmtPrintfObj.Type().(*types.Signature))
		patchPkg.Scope().Insert(patchPrintfObj)
		return patchPkg, nil
	}
	return gblImp.Import(path)
}

// TestPatchImport tests importing behavior for patched package.
// See related issue: https://github.com/goplus/igop/pull/275
func TestPatchImport(t *testing.T) {
	pkg := gogen.NewPackage("", "main", &gogen.Config{
		Fset:            gblFset,
		Importer:        &FmtPatchImporter{},
		Recorder:        eventRecorder{},
		NodeInterpreter: nodeInterp{},
		DbgPositioner:   nodeInterp{},
	})

	_, err := pkg.SetCurFile("a.go", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	fmt := pkg.Import("fmt")
	fmt2 := pkg.Import("fmt@patch")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		Val(fmt2.Ref("Printf")).Val("Hello").Call(1).EndStmt().
		End()

	_, err = pkg.SetCurFile("b.go", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	pkg.NewFunc(nil, "demo", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()

	domTestEx(t, pkg, `package main

import (
	"fmt"
	fmt1 "fmt@patch"
)

func main() {
	fmt.Println("Hello")
	fmt1.Printf("Hello")
}
`, "a.go")

	domTestEx(t, pkg, `package main

import "fmt"

func demo() {
	fmt.Println("Hello")
}
`, "b.go")
}

func TestImportMultiFiles(t *testing.T) {
	pkg := newMainPackage()

	_, err := pkg.SetCurFile("a.go", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	fmt := pkg.Import("fmt")
	v := newParam(pkg, token.NoPos, "v", types.NewSlice(gogen.TyByte))
	pkg.NewFunc(nil, "fmt", types.NewTuple(v), nil, false).BodyStart(pkg).End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()

	_, err = pkg.SetCurFile("b.go", true)
	if err != nil {
		t.Fatal("pkg.SetCurFile failed:", err)
	}
	pkg.NewFunc(nil, "demo", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()

	domTestEx(t, pkg, `package main

import fmt1 "fmt"

func fmt(v []byte) {
}
func main() {
	fmt1.Println("Hello")
}
`, "a.go")

	domTestEx(t, pkg, `package main

import fmt1 "fmt"

func demo() {
	fmt1.Println("Hello")
}
`, "b.go")
}

func TestImportUnused(t *testing.T) {
	pkg := newMainPackage()
	pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func main() {
}
`)
}

func TestImportForceUsed(t *testing.T) {
	pkg := newMainPackage()
	pkg.ForceImport("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

import _ "fmt"

func main() {
}
`)
}

func TestImportForceUsed2(t *testing.T) {
	pkg := newMainPackage()
	pkg.Import("fmt").MarkForceUsed(pkg)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

import _ "fmt"

func main() {
}
`)
}

func TestImportAnyWhere(t *testing.T) {
	pkg := newMainPackage()

	v := newParam(pkg, token.NoPos, "v", types.NewSlice(gogen.TyByte))
	pkg.NewFunc(nil, "fmt", types.NewTuple(v), nil, false).BodyStart(pkg).End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(pkg.Import("fmt").Ref("Println")).Val("Hello").Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import fmt1 "fmt"

func fmt(v []byte) {
}
func main() {
	fmt1.Println("Hello")
}
`)
}

func TestImportAndCallMethod(t *testing.T) {
	pkg := newMainPackage()
	strings := pkg.Import("strings")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.String], "x").
		VarRef("x").Val(strings.Ref("NewReplacer")).Val("?").Val("!").Call(2).
		/**/ MemberVal("Replace", 0).Val("hello, world???").Call(1).Assign(1).EndStmt().
		Val(pkg.Builtin().Ref("println")).VarVal("x").Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "strings"

func main() {
	var x string
	x = strings.NewReplacer("?", "!").Replace("hello, world???")
	println(x)
}
`)
}

func TestOverloadFunc(t *testing.T) {
	pkg := newMainPackage()
	builtin := pkg.Builtin()
	c64 := newParam(pkg, token.NoPos, "c64", types.Typ[types.Complex64])
	c128 := newParam(pkg, token.NoPos, "c128", types.Typ[types.Complex128])
	pkg.NewFunc(nil, "foo", types.NewTuple(c64, c128), nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Float64], "f").NewVar(types.Typ[types.Float32], "g").
		NewVar(types.Typ[types.Complex128], "x").NewVar(types.Typ[types.Complex64], "y").
		VarRef("f").Val(builtin.Ref("imag")).Val(c128).Call(1).Assign(1).EndStmt().
		VarRef("g").Val(builtin.Ref("real")).Val(c64).Call(1).Assign(1).EndStmt().
		VarRef("x").Val(builtin.Ref("complex")).Val(0).VarVal("f").Call(2).Assign(1).EndStmt().
		VarRef("y").Val(builtin.Ref("complex")).VarVal("g").Val(1).Call(2).Assign(1).EndStmt().
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(c64 complex64, c128 complex128) {
	var f float64
	var g float32
	var x complex128
	var y complex64
	f = imag(c128)
	g = real(c64)
	x = complex(0, f)
	y = complex(g, 1)
}
func main() {
}
`)
}

func TestOverloadFunc2(t *testing.T) {
	pkg := newMainPackage()
	bar := pkg.Import("github.com/goplus/gogen/internal/overload")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(bar.Ref("Put")).Val("1").Call(1).EndStmt().
		Val(bar.Ref("Put2")).Val(1).Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "github.com/goplus/gogen/internal/overload"

func main() {
	overload.PutString("1")
	overload.Put2__0(1)
}
`)
}

func TestOverloadMethod(t *testing.T) {
	pkg := newMainPackage()
	bar := pkg.Import("github.com/goplus/gogen/internal/overload")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(bar.Ref("Game").Type(), "g").
		VarVal("g").MemberVal("Run", 0).Val("Hi").Call(1).EndStmt().
		VarVal("g").MemberVal("Run2", 0).Val(1).Call(1).EndStmt().
		// TODO: VarVal("g").MemberVal("Run3").Val("1").Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "github.com/goplus/gogen/internal/overload"

func main() {
	var g overload.Game
	g.RunString("Hi")
	g.Run2__0(1)
}
`)
}

func TestOverloadMethod2(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.Import("github.com/goplus/gogen/internal/foo")
	nodeSet := foo.Ref("NodeSet").Type()
	v := newParam(pkg, token.NoPos, "v", nodeSet)
	pkg.NewFunc(nil, "bar", types.NewTuple(v), nil, false).BodyStart(pkg).
		DefineVarStart(token.NoPos, "val", "err").Val(v).
		Debug(func(cb *gogen.CodeBuilder) {
			if kind, err := cb.Member("attr", 0, gogen.MemberFlagAutoProperty); err == nil {
				t.Fatal("cb.Member v.attr no error?", kind)
			}
			cb.Member("attr", 0, gogen.MemberFlagMethodAlias)
		}).
		Val("key").Call(1).EndInit(1).EndStmt().
		Val(v).
		Debug(func(cb *gogen.CodeBuilder) {
			cb.Member("len", 0, gogen.MemberFlagAutoProperty)
		}).EndStmt().
		VarRef(v).Val(v).MemberVal("Attr", 0).Val("key").Val("val").Call(2).Assign(1).
		End()
	domTest(t, pkg, `package main

import "github.com/goplus/gogen/internal/foo"

func bar(v foo.NodeSet) {
	val, err := v.Attr__0("key")
	v.Len__0()
	v = v.Attr__1("key", "val")
}
`)
}

func TestOverloadInterfaceMethod(t *testing.T) {
	pkg := newMainPackage()
	foo := pkg.Import("github.com/goplus/gogen/internal/foo")
	nodeSet := foo.Ref("NodeSeter").Type()
	v := newParam(pkg, token.NoPos, "v", nodeSet)
	pkg.NewFunc(nil, "bar", types.NewTuple(v), nil, false).BodyStart(pkg).
		DefineVarStart(token.NoPos, "val", "err").Val(v).
		Debug(func(cb *gogen.CodeBuilder) {
			if kind, err := cb.Member("attr", 0, gogen.MemberFlagAutoProperty); err == nil {
				t.Fatal("cb.Member v.attr no error?", kind)
			}
			cb.Member("attr", 0, gogen.MemberFlagMethodAlias)
		}).
		Val("key").Call(1).EndInit(1).EndStmt().
		Val(v).
		Debug(func(cb *gogen.CodeBuilder) {
			cb.Member("len", 0, gogen.MemberFlagAutoProperty)
		}).EndStmt().
		VarRef(v).Val(v).MemberVal("Attr", 0).Val("key").Val("val").Call(2).Assign(1).
		End()
	domTest(t, pkg, `package main

import "github.com/goplus/gogen/internal/foo"

func bar(v foo.NodeSeter) {
	val, err := v.Attr__0("key")
	v.Len__0()
	v = v.Attr__1("key", "val")
}
`)
}

func TestPkgVar(t *testing.T) {
	pkg := newMainPackage()
	flag := pkg.Import("flag")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		VarRef(flag.Ref("Usage")).Val(nil).Assign(1).
		End()
	domTest(t, pkg, `package main

import "flag"

func main() {
	flag.Usage = nil
}
`)
}

func TestEmbbedMember(t *testing.T) {
	pkg := newMainPackage()
	test := pkg.Import("testing")
	typ := newParam(pkg, token.NoPos, "t", types.NewPointer(test.Ref("T").Type()))
	pkg.NewFunc(nil, "foo", types.NewTuple(typ), nil, false).BodyStart(pkg).
		Val(ctxRef(pkg, "t")).
		MemberVal("Fatal", 0).
		Call(0).
		EndStmt().
		End()
	domTest(t, pkg, `package main

import "testing"

func foo(t *testing.T) {
	t.Fatal()
}
`)
}

func TestEmbbedField(t *testing.T) {
	pkg := newMainPackage()
	bar := pkg.Import("github.com/goplus/gogen/internal/bar")
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "", bar.Ref("Info").Type(), true),
		types.NewField(token.NoPos, pkg.Types, "id", types.Typ[types.String], false),
	}
	st := types.NewStruct(fields, nil)
	typ := newParam(pkg, token.NoPos, "t", types.NewPointer(st))
	pkg.NewFunc(nil, "foo", types.NewTuple(typ), nil, false).BodyStart(pkg).
		Val(ctxRef(pkg, "t")).
		MemberRef("id").Val("0").Assign(1).
		End()
	domTest(t, pkg, `package main

import "github.com/goplus/gogen/internal/bar"

func foo(t *struct {
	bar.Info
	id string
}) {
	t.id = "0"
}
`)
}

func TestMemberAutoProperty(t *testing.T) {
	pkg := newMainPackage()
	test := pkg.Import("testing")
	typ := newParam(pkg, token.NoPos, "t", types.NewPointer(test.Ref("T").Type()))
	pkg.NewFunc(nil, "foo", types.NewTuple(typ), nil, false).BodyStart(pkg).
		Val(ctxRef(pkg, "t")).
		Debug(func(cb *gogen.CodeBuilder) {
			if kind, err := cb.Member("fatal", 0, gogen.MemberFlagAutoProperty); err == nil {
				t.Fatal("cb.Member t.fatal no error?", kind)
			}
			cb.Member("name", 0, gogen.MemberFlagAutoProperty)
		}).
		EndStmt().
		End()
	domTest(t, pkg, `package main

import "testing"

func foo(t *testing.T) {
	t.Name()
}
`)
}

func TestStructMember(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	foo := pkg.NewType("foo").InitType(pkg, typ)
	pkg.CB().NewVarStart(nil, "a").
		Val(123).Val("Hi").
		StructLit(typ, 2, false).EndInit(1)
	pkg.CB().NewVarStart(nil, "b").
		VarVal("a").
		Debug(func(cb *gogen.CodeBuilder) {
			kind, err := cb.Member("unknown", 0, gogen.MemberFlagVal, source("a.unknown", 1, 5))
			if kind != gogen.MemberInvalid ||
				err.Error() != "./foo.gop:1:5: a.unknown undefined (type struct{x int; y string} has no field or method unknown)" {
				t.Fatal("Member unknown:", kind, err)
			}
		}).
		MemberVal("y", 0).EndInit(1)
	pkg.CB().NewVarStart(nil, "c").
		Val(123).Val("Hi").
		StructLit(foo, 2, false).EndInit(1)
	pkg.CB().NewVarStart(nil, "d").
		VarVal("c").MemberVal("x", 0).EndInit(1)
	pkg.CB().NewVarStart(nil, "e").
		VarVal("a").UnaryOp(token.AND).EndInit(1)
	pkg.CB().NewVarStart(nil, "f").
		VarVal("e").MemberVal("x", 0).EndInit(1)
	pkg.CB().NewVarStart(nil, "g").
		VarVal("c").UnaryOp(token.AND).EndInit(1)
	pkg.CB().NewVarStart(nil, "h").
		VarVal("g").MemberVal("y", 0).EndInit(1)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		VarVal("c").MemberRef("x").Val(1).Assign(1).
		VarVal("a").MemberRef("y").Val("1").Assign(1).
		End()
	domTest(t, pkg, `package main

type foo struct {
	x int
	y string
}

var a = struct {
	x int
	y string
}{123, "Hi"}
var b = a.y
var c = foo{123, "Hi"}
var d = c.x
var e = &a
var f = e.x
var g = &c
var h = g.y

func main() {
	c.x = 1
	a.y = "1"
}
`)
}

func TestSlice(t *testing.T) {
	pkg := newMainPackage()

	tySlice := types.NewSlice(types.Typ[types.Int])
	tyArray := types.NewArray(types.Typ[types.Int], 10)
	tyPArray := types.NewPointer(tyArray)
	tyString := types.Typ[types.String]
	p := newParam(pkg, token.NoPos, "p", tyPArray)
	x := newParam(pkg, token.NoPos, "x", tySlice)
	y := newParam(pkg, token.NoPos, "y", tyString)
	z := newParam(pkg, token.NoPos, "z", tyArray)
	pkg.NewFunc(nil, "foo", types.NewTuple(p, x, y, z), nil, false).BodyStart(pkg).
		NewVarStart(tySlice, "a").Val(x).None().Val(2).Slice(false).EndInit(1).
		NewVarStart(tySlice, "b").Val(x).None().None().Slice(false).EndInit(1).
		NewVarStart(tySlice, "c").Val(x).Val(1).Val(3).Val(10).Slice(true).EndInit(1).
		NewVarStart(tyString, "d").Val(y).Val(1).Val(3).Slice(false).EndInit(1).
		NewVarStart(tySlice, "e").Val(p).None().Val(5).Slice(false).EndInit(1).
		NewVarStart(tySlice, "f").Val(z).None().Val(5).Slice(false).EndInit(1).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(p *[10]int, x []int, y string, z [10]int) {
	var a []int = x[:2]
	var b []int = x[:]
	var c []int = x[1:3:10]
	var d string = y[1:3]
	var e []int = p[:5]
	var f []int = z[:5]
}
func main() {
}
`)
}

func TestIndex(t *testing.T) {
	pkg := newMainPackage()

	x := newParam(pkg, token.NoPos, "x", types.NewSlice(types.Typ[types.Int]))
	y := newParam(pkg, token.NoPos, "y", types.NewMap(types.Typ[types.String], types.Typ[types.Int]))
	z := newParam(pkg, token.NoPos, "z", gogen.TyEmptyInterface)
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", types.NewTuple(x, y, z), types.NewTuple(ret), false).BodyStart(pkg).
		DefineVarStart(0, "v", "ok").Val(y).Val("a").Index(1, 2).EndInit(1).
		DefineVarStart(0, "v1", "ok").Val(z).Val("a").Index(1, 2).EndInit(1).
		DefineVarStart(0, "v2").Val(y).MemberVal("a", 0).EndInit(1).
		DefineVarStart(0, "v3", "ok").Val(y).MemberVal("b", 2).EndInit(1).
		DefineVarStart(0, "v4", "ok").Val(z).MemberVal("c", 2).EndInit(1).
		DefineVarStart(0, "v5").Val(z).MemberVal("d", 0).EndInit(1).
		Val(x).Val(0).Index(1, 0).Return(1).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(x []int, y map[string]int, z interface{}) int {
	v, ok := y["a"]
	_autoGo_1, _ := z.(map[string]any)
	v1, ok := _autoGo_1["a"]
	v2 := y["a"]
	v3, ok := y["b"]
	_autoGo_2, _ := z.(map[string]any)
	v4, ok := _autoGo_2["c"]
	_autoGo_3, _ := z.(map[string]any)
	v5 := _autoGo_3["d"]
	return x[0]
}
func main() {
}
`)
}

func TestIndexRef(t *testing.T) {
	pkg := newMainPackage()

	tyArray := types.NewArray(types.Typ[types.Int], 10)
	x := newParam(pkg, token.NoPos, "x", tyArray)
	y := newParam(pkg, token.NoPos, "y", types.NewPointer(tyArray))
	z := newParam(pkg, token.NoPos, "z", types.NewMap(types.Typ[types.String], types.Typ[types.Int]))
	pkg.NewFunc(nil, "foo", types.NewTuple(x, y, z), nil, false).BodyStart(pkg).
		Val(x).Val(0).IndexRef(1).Val(1).Assign(1).
		Val(y).Val(1).IndexRef(1).Val(2).Assign(1).
		Val(z).Val("a").IndexRef(1).Val(3).Assign(1).
		Val(z).MemberRef("b").Val(3).Assign(1).
		Val(y).ElemRef().Val(x).Assign(1).
		VarRef(x).Val(y).Elem().Assign(1).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).End()
	domTest(t, pkg, `package main

func foo(x [10]int, y *[10]int, z map[string]int) {
	x[0] = 1
	y[1] = 2
	z["a"] = 3
	z["b"] = 3
	*y = x
	x = *y
}
func main() {
}
`)
}

func TestStar(t *testing.T) {
	pkg := newMainPackage()
	tyInt := types.Typ[types.Uint32]
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "a").Typ(tyInt).Star().Val(nil).Call(1).EndInit(1).
		NewVarStart(tyInt, "b").VarVal("a").Star().EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	a := (*uint32)(nil)
	var b uint32 = *a
}
`)
}

func TestAssignOp(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.String], "a", "b").
		VarRef(ctxRef(pkg, "a")).VarVal("b").AssignOp(token.ADD_ASSIGN).
		End()
	domTest(t, pkg, `package main

func main() {
	var a, b string
	a += b
}
`)
}

func TestAssign(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.String], "a").NewVar(types.Typ[types.Int], "b").
		NewVar(types.Typ[types.Int], "c").NewVar(types.Typ[types.Bool], "d").
		NewVar(types.Universe.Lookup("rune").Type(), "e").NewVar(types.Typ[types.Float64], "f").
		NewVar(types.Typ[types.Float64], "g").
		VarRef("a").VarRef("b").VarRef("d").VarRef("e").VarRef("f").VarRef("g").
		Val("Hi").Val(3).Val(true).Val('!').Val(1.2).Val(&ast.BasicLit{Kind: token.FLOAT, Value: "12.3"}).
		Assign(6).EndStmt().
		VarRef("c").VarVal("b").Assign(1).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	var a string
	var b int
	var c int
	var d bool
	var e rune
	var f float64
	var g float64
	a, b, d, e, f, g = "Hi", 3, true, '!', 1.2, 12.3
	c = b
}
`)
}

func TestAssignFnCall(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Int], "n").NewVar(gogen.TyError, "err").
		VarRef("n").VarRef("err").
		Val(fmt.Ref("Println")).Val("Hello").Call(1).
		Assign(2, 1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var n int
	var err error
	n, err = fmt.Println("Hello")
}
`)
}

func TestAssignUnderscore(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(gogen.TyError, "err").
		VarRef(nil).VarRef("err").
		Val(fmt.Ref("Println")).Val("Hello").Call(1).
		Assign(2, 1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var err error
	_, err = fmt.Println("Hello")
}
`)
}

func TestOperator(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.String], "a").NewVar(types.Typ[types.String], "b").
		NewVar(types.Typ[types.Int], "c").NewVar(types.Typ[types.Int], "d").
		VarRef("a").Val("Hi").Assign(1).EndStmt().
		VarRef("b").VarVal("a").Val("!").BinaryOp(token.ADD).Assign(1).EndStmt().
		VarRef("c").Val(&ast.BasicLit{Kind: token.INT, Value: "13"}).Assign(1).EndStmt().
		VarRef("d").VarVal("c").UnaryOp(token.SUB).Assign(1).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	var a string
	var b string
	var c int
	var d int
	a = "Hi"
	b = a + "!"
	c = 13
	d = -c
}
`)
}

func TestOperatorComplex(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Complex128], "a").
		VarRef("a").Val(123.1).Val(&ast.BasicLit{Kind: token.IMAG, Value: "3i"}).BinaryOp(token.SUB).Assign(1).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	var a complex128
	a = 123.1 - 3i
}
`)
}

func TestBinaryOpUntyped(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.String], "a").
		VarRef("a").Val("Hi").Val("!").BinaryOp(token.ADD).Assign(1).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	var a string
	a = "Hi" + "!"
}
`)
}

func TestBinaryOpSHL(t *testing.T) {
	pkg := newMainPackage()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Int32], "a").
		NewVar(types.Typ[types.Int], "b").
		VarVal("b").Val(1).VarVal("a").BinaryOp(token.SHL).BinaryOp(token.AND).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	var a int32
	var b int
	b & (1 << a)
}
`)
}

func TestImplicitCast(t *testing.T) {
	pkg := newMainPackage(func(pkg *gogen.Package, V, T types.Type, pv *gogen.Element) bool {
		log.Println("ImplicitCast:", V, T)
		*pv = *pkg.CB().Typ(T).Val(pv).Call(1).InternalStack().Pop()
		return true
	})
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Int32], "a").
		NewVar(types.Typ[types.Int64], "b").
		VarRef(ctxRef(pkg, "b")).VarVal("a").AssignOp(token.ADD_ASSIGN).
		End()
	domTest(t, pkg, `package main

func main() {
	var a int32
	var b int64
	b += int64(a)
}
`)
}

func TestBinaryOpCmpNil(t *testing.T) {
	pkg := newMainPackage()
	typ := types.NewSlice(gogen.TyEmptyInterface)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(typ, "a").
		NewVarStart(types.Typ[types.Bool], "b").
		VarVal("a").Val(nil).BinaryOp(token.NEQ).EndInit(1).
		NewVarStart(types.Typ[types.Bool], "c").
		Val(nil).VarVal("a").BinaryOp(token.EQL).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a []interface{}
	var b bool = a != nil
	var c bool = nil == a
}
`)
}

func TestAutoLambda1(t *testing.T) {
	pkg := newMainPackage()
	results := types.NewTuple(types.NewVar(0, pkg.Types, "", types.Typ[types.Int]))
	sig := types.NewSignatureType(nil, nil, nil, nil, results, false)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewClosureWith(sig, gogen.AutoLambdaLoop).BodyStart(pkg).
		End().Call(0).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	func() int {
		return 0
	}()
}
`)
}

func TestAutoLambda2(t *testing.T) {
	pkg := newMainPackage()
	results := types.NewTuple(types.NewVar(0, pkg.Types, "", types.Typ[types.Int]))
	sig := types.NewSignatureType(nil, nil, nil, nil, results, false)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewClosureWith(sig, gogen.AutoLambdaLoop).BodyStart(pkg).
		For().None().Then().End().
		End().Call(0).EndStmt().
		End()
	domTest(t, pkg, `package main

func main() {
	func() int {
		for {
		}
		return 0
	}()
}
`)
}

func TestClosure(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	paramV := newParam(pkg, token.NoPos, "v", types.Typ[types.String]) // v string
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewClosure(types.NewTuple(paramV), nil, false).BodyStart(pkg).
		/**/ Debug(func(cb *gogen.CodeBuilder) {
			if cb.Func().Ancestor().Name() != "main" {
				t.Fatal("closure.Ancestor != main")
			}
		}).
		/**/ Val(fmt.Ref("Println")).Val(paramV).Call(1).EndStmt().
		/**/ End().
		Val("Hello").Call(1).EndStmt(). // func(v string) { fmt.Println(v) } ("Hello")
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	func(v string) {
		fmt.Println(v)
	}("Hello")
}
`)
}

/* TODO(xsw): to be removed
func TestClosureAutoParamRet(t *testing.T) {
	pkg := newMainPackage()
	ret := pkg.NewAutoParam("ret")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVarStart(types.NewSlice(types.Typ[types.Int]), "a").
			NewClosure(nil, types.NewTuple(ret), false).BodyStart(pkg).
				VarRef(ctxRef(pkg, "ret")).Val(pkg.Builtin().Ref("append")).Val(ctxRef(pkg, "ret")).Val(1).Call(2).Assign(1).
				Return(0).
			End().Call(0).EndInit(1).
		End()
	domTest(t, pkg, `package main

func main() {
	var a []int = func() (ret []int) {
		ret = append(ret, 1)
		return
	}()
}
`)
}
*/

func TestReturnErr(t *testing.T) {
	pkg := newMainPackage()
	tyErr := types.Universe.Lookup("error").Type()
	format := newParam(pkg, token.NoPos, "format", types.Typ[types.String])
	args := newParam(pkg, token.NoPos, "args", types.NewSlice(gogen.TyEmptyInterface))
	n := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	err := newParam(pkg, token.NoPos, "", tyErr)
	pkg.NewFunc(nil, "foo", types.NewTuple(format, args), types.NewTuple(n, err), true).BodyStart(pkg).
		NewVar(tyErr, "_xgo_err").
		Val(ctxRef(pkg, "_xgo_err")).ReturnErr(false).
		End()
	domTest(t, pkg, `package main

func foo(format string, args ...interface{}) (int, error) {
	var _xgo_err error
	return 0, _xgo_err
}
`)
}

/* TODO(xsw): to be removed
func TestCallInlineClosure(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	ret := pkg.NewAutoParam("ret")
	err := newParam(pkg, token.NoPos, "", gogen.TyError)
	sig := gogen.NewSignature(nil, nil, types.NewTuple(ret), false)
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(err), false).BodyStart(pkg).
		DefineVarStart(0, "n").
		CallInlineClosureStart(sig, 0, false).
			DefineVarStart(0, "n", "err").Val(fmt.Ref("Println")).Val("Hi").Call(1).EndInit(1).
			If().Val(ctxRef(pkg, "err")).CompareNil(token.NEQ).Then().
				Val(ctxRef(pkg, "err")).ReturnErr(true).
				End().
			Val(ctxRef(pkg, "n")).Return(1).
			End().
		EndInit(1).
		ZeroLit(gogen.TyError).Return(1).
		End()
	domTest(t, pkg, `package main

import "fmt"

func foo() error {
	var _autoGo_1 int
	{
		n, err := fmt.Println("Hi")
		if err != nil {
			return err
		}
		_autoGo_1 = n
		goto _autoGo_2
	_autoGo_2:
	}
	n := _autoGo_1
	return nil
}
`)
}
*/

/* TODO(xsw): to be removed
func TestCallInlineClosureAssign(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	ret := pkg.NewAutoParam("ret")
	sig := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(ret), false)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).
		CallInlineClosureStart(sig, 0, false).
			NewVar(types.Universe.Lookup("error").Type(), "err").
			VarRef(ret).VarRef(ctxRef(pkg, "err")).Val(fmt.Ref("Println")).Val("Hi").Call(1).Assign(2, 1).
			Return(0).
			End().
		Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var _autoGo_1 int
	{
		var err error
		_autoGo_1, err = fmt.Println("Hi")
		goto _autoGo_2
	_autoGo_2:
	}
	fmt.Println(_autoGo_1)
}
`)
}
*/

/* TODO(xsw): to be removed
func TestCallInlineClosureEllipsis(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	x := newParam(pkg, token.NoPos, "x", types.NewSlice(gogen.TyEmptyInterface))
	ret := pkg.NewAutoParam("ret")
	sig := types.NewSignatureType(nil, nil, nil, types.NewTuple(x), types.NewTuple(ret), true)
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).
		Val(1).SliceLit(types.NewSlice(gogen.TyEmptyInterface), 1).
		CallInlineClosureStart(sig, 1, true).
		 	DefineVarStart(0, "n", "err").Val(fmt.Ref("Println")).Val(x).Call(1, true).EndInit(1).
			Val(ctxRef(pkg, "n")).Return(1).
			End().
		Call(1).EndStmt().
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	var _autoGo_1 int
	{
		var _autoGo_2 []interface{} = []interface{}{1}
		n, err := fmt.Println(_autoGo_2...)
		_autoGo_1 = n
		goto _autoGo_3
	_autoGo_3:
	}
	fmt.Println(_autoGo_1)
}
`)
}
*/

// ----------------------------------------------------------------------------

func TestExample(t *testing.T) {
	pkg := newMainPackage()

	fmt := pkg.Import("fmt")

	v := newParam(pkg, token.NoPos, "v", types.Typ[types.String]) // v string

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "a", "b").Val("Hi").Val(3).EndInit(2). // a, b := "Hi", 3
		NewVarStart(nil, "c").VarVal("b").EndInit(1).            // var c = b
		NewVar(gogen.TyEmptyInterface, "x", "y").                // var x, y interface{}
		Val(fmt.Ref("Println")).
		/**/ VarVal("a").VarVal("b").VarVal("c"). // fmt.Println(a, b, c)
		/**/ Call(3).EndStmt().
		NewClosure(types.NewTuple(v), nil, false).BodyStart(pkg).
		/**/ Val(fmt.Ref("Println")).Val(v).Call(1).EndStmt(). // fmt.Println(v)
		/**/ End().
		Val("Hello").Call(1).EndStmt(). // func(v string) { ... } ("Hello")
		End()
	domTest(t, pkg, `package main

import "fmt"

func main() {
	a, b := "Hi", 3
	var c = b
	var x, y interface{}
	fmt.Println(a, b, c)
	func(v string) {
		fmt.Println(v)
	}("Hello")
}
`)
}

// ----------------------------------------------------------------------------

func TestInterfaceMethodVarCall(t *testing.T) {
	pkg := newMainPackage()
	fmt := pkg.Import("fmt")
	tyInt := types.Typ[types.Int]
	tyString := types.Typ[types.String]
	methods := []*types.Func{
		types.NewFunc(token.NoPos, pkg.Types, "bar", types.NewSignatureType(
			nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "info", tyString)), nil, false)),
	}
	tyInterf := types.NewInterfaceType(methods, nil).Complete()
	foo := pkg.NewType("foo").InitType(pkg, tyInterf)
	_ = foo
	tt := pkg.NewType("t").InitType(pkg, tyInt)
	recv := newParam(pkg, token.NoPos, "tt", tt)
	pkg.NewFunc(recv, "bar", types.NewTuple(types.NewVar(token.NoPos, nil, "info", tyString)), nil, false).BodyStart(pkg).
		Val(fmt.Ref("Println")).Val(recv).Val(newParam(pkg, token.NoPos, "info", tyString)).Call(2).EndStmt(). // fmt.Println(v)
		End()
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		DefineVarStart(0, "v").Val(ctxRef(pkg, "foo")).MemberVal("bar", 0).EndInit(1).
		NewVarStart(tt, "tt").Val(123).EndInit(1).
		VarVal("v").Val(ctxRef(pkg, "tt")).Val("hello").Call(2, false).
		EndStmt().End()
	domTest(t, pkg, `package main

import "fmt"

type foo interface {
	bar(info string)
}
type t int

func (tt t) bar(info string) {
	fmt.Println(tt, info)
}
func main() {
	v := (foo).bar
	var tt t = 123
	v(tt, "hello")
}
`)
}

func TestTypeNamed(t *testing.T) {
	pkg := newMainPackage()
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	t1 := pkg.NewType("T").InitType(pkg, typ)
	recv := newParam(pkg, token.NoPos, "a", t1)
	pkg.NewFunc(recv, "Bar", nil, nil, false).BodyStart(pkg).End()
	t2 := pkg.NewType("T1").InitType(pkg, types.NewNamed(types.NewTypeName(token.NoPos, nil, "T", t1), t1.Underlying(), nil))
	recv2 := newParam(pkg, token.NoPos, "a", t2)
	pkg.NewFunc(recv2, "Foo", nil, nil, false).BodyStart(pkg).End()
	pkg.CB().NewType("X").InitType(pkg, gogen.TyByte)
	domTest(t, pkg, `package main

type T struct {
	x int
	y string
}

func (a T) Bar() {
}

type T1 T

func (a T1) Foo() {
}

type X byte
`)
}

func TestMethodAccess(t *testing.T) {
	const src = `package foo

type M struct {
}

func (m *M) setValue() {
}

func (m *M) SetValue() {
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tyM := pkgRef.Ref("M").Type()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyM, "m").VarVal("m").Debug(
		func(cb *gogen.CodeBuilder) {
			cb.Member("setValue", 0, gogen.MemberFlagMethodAlias)
		}).Call(0).EndStmt().
		End()
	domTest(t, pkg, `package main

import "foo"

func main() {
	var m foo.M
	m.SetValue()
}
`)
}

func TestPackageName(t *testing.T) {
	const src = `package foo2

type M struct {
}

func (m *M) SetValue() {
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "main")
	pkgRef := pkg.Import("foo")
	tyM := pkgRef.Ref("M").Type()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyM, "m").VarVal("m").Debug(
		func(cb *gogen.CodeBuilder) {
			cb.Member("SetValue", 0, gogen.MemberFlagMethodAlias)
		}).Call(0).EndStmt().
		End()
	domTest(t, pkg, `package main

import "foo"

func main() {
	var m foo2.M
	m.SetValue()
}
`)
}

func TestMethodAlias(t *testing.T) {
	pkg := newMainPackage()

	typ := types.NewStruct(nil, nil)
	tyM := pkg.NewType("M").InitType(pkg, typ)
	recv := newParam(pkg, token.NoPos, "p", types.NewPointer(tyM))
	pkg.NewFunc(recv, "SetValue", nil, nil, false).BodyStart(pkg).End()
	pkg.NewFunc(recv, "setValue", nil, nil, false).BodyStart(pkg).End()
	pkg.NewFunc(recv, "Value", nil, nil, false).BodyStart(pkg).End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		NewVar(tyM, "m").
		VarVal("m").Debug(
		func(cb *gogen.CodeBuilder) {
			cb.Member("setValue", 0, gogen.MemberFlagMethodAlias)
		}).Call(0).EndStmt().
		VarVal("m").Debug(
		func(cb *gogen.CodeBuilder) {
			cb.Member("SetValue", 0, gogen.MemberFlagMethodAlias)
		}).Call(0).EndStmt().
		VarVal("m").Debug(
		func(cb *gogen.CodeBuilder) {
			cb.Member("value", 0, gogen.MemberFlagMethodAlias)
		}).Call(0).EndStmt().
		End()
	domTest(t, pkg, `package main

type M struct {
}

func (p *M) SetValue() {
}
func (p *M) setValue() {
}
func (p *M) Value() {
}
func main() {
	var m M
	m.setValue()
	m.SetValue()
	m.Value()
}
`)
}

func TestTypeAliasInFunc(t *testing.T) {
	pkg := newPackage("main")
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	foo := cb.NewType("foo").InitType(pkg, typ)
	cb.NewTypeDefs().NewType("bar", nil).AliasType(pkg, typ)
	a := cb.NewTypeDefs().NewType("a", nil).AliasType(pkg, foo)
	var alias types.Type = cb.NewTypeDefs().NewType("b", nil).AliasType(pkg, a)
	if _, ok := alias.(*types.Named); ok {
		t.Fatal("no named")
	}
	cb.End()
	domTest(t, pkg, `package main

func main() {
	type foo struct {
		x int
		y string
	}
	type bar = struct {
		x int
		y string
	}
	type a = foo
	type b = a
}
`)
}

func TestTypeAliasInInitType(t *testing.T) {
	pkg := newPackage("main")
	foo := pkg.NewType("foo").InitType(pkg, types.Typ[types.Float64])
	foo2 := aliasType(pkg, "foo2", types.Typ[types.Float64])
	afoo := aliasType(pkg, "afoo", foo)
	pkg.NewType("tfoo").InitType(pkg, afoo)
	pkg.NewType("tfoo2").InitType(pkg, foo2)
	domTest(t, pkg, `package main

type foo float64
type foo2 = float64
type afoo = foo
type tfoo afoo
type tfoo2 foo2
`)
}

func TestTypeAliasError(t *testing.T) {
	defer func() {
		v := recover()
		if v == nil {
			t.Fatal("no error?")
		}
	}()
	pkg := newPackage("main")
	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typ := types.NewStruct(fields, nil)
	cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
	cb.NewType("foo").InitType(pkg, typ)
	cb.NewTypeDefs().NewType("foo", nil).AliasType(pkg, typ)
	cb.End()
}

func TestTypesAliasLit(t *testing.T) {
	pkg := newPackage("main")
	mfoo := pkg.NewType("mfoo").InitType(pkg, types.NewMap(types.Typ[types.Int], types.Typ[types.Bool]))
	mbar := aliasType(pkg, "mbar", mfoo)
	pkg.CB().NewVarStart(mfoo, "_").
		Val(1).Val(true).
		MapLit(mfoo, 2).EndInit(1)
	pkg.CB().NewVarStart(mbar, "_").
		Val(1).Val(true).
		MapLit(mbar, 2).EndInit(1)

	sfoo := pkg.NewType("sfoo").InitType(pkg, types.NewSlice(types.Typ[types.Int]))
	sbar := aliasType(pkg, "sbar", sfoo)
	pkg.CB().NewVarStart(sfoo, "_").
		Val(1).
		SliceLit(sfoo, 1).EndInit(1)
	pkg.CB().NewVarStart(sbar, "_").
		Val(1).
		SliceLit(sbar, 1).EndInit(1)
	pkg.CB().NewVarStart(types.Typ[types.Int], "_").
		Val(1).
		SliceLit(sbar, 1).Val(0).Index(1, 0).EndInit(1)

	afoo := pkg.NewType("afoo").InitType(pkg, types.NewArray(types.Typ[types.String], 2))
	abar := aliasType(pkg, "abar", afoo)
	pkg.CB().NewVarStart(afoo, "_").
		Val("a").Val("b").ArrayLit(afoo, 2).EndInit(1)
	pkg.CB().NewVarStart(abar, "_").
		Val("a").Val("b").ArrayLit(abar, 2).EndInit(1)

	fields := []*types.Var{
		types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
		types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
	}
	typU := types.NewStruct(fields, nil)
	tfoo := pkg.NewType("tfoo").InitType(pkg, typU)
	tbar := aliasType(pkg, "tbar", tfoo)
	pkg.CB().NewVarStart(tfoo, "_").
		StructLit(tfoo, 0, false).EndInit(1)
	pkg.CB().NewVarStart(types.NewPointer(tbar), "_").
		Val(123).Val("Hi").
		StructLit(tbar, 2, false).
		UnaryOp(token.AND).
		EndInit(1)
	pkg.CB().NewVarStart(tbar, "_").
		Val(1).Val("abc").
		StructLit(tfoo, 2, true).EndInit(1)

	domTest(t, pkg, `package main

type mfoo map[int]bool
type mbar = mfoo

var _ mfoo = mfoo{1: true}
var _ mbar = mbar{1: true}

type sfoo []int
type sbar = sfoo

var _ sfoo = sfoo{1}
var _ sbar = sbar{1}
var _ int = sbar{1}[0]

type afoo [2]string
type abar = afoo

var _ afoo = afoo{"a", "b"}
var _ abar = abar{"a", "b"}

type tfoo struct {
	x int
	y string
}
type tbar = tfoo

var _ tfoo = tfoo{}
var _ *tbar = &tbar{123, "Hi"}
var _ tbar = tfoo{y: "abc"}
`)
}

func TestEmbedFields(t *testing.T) {
	const src = `package foo

const XGoPackage = true

type Sprite struct {
}
func (p *Sprite) Play__0(sound int) {
}
func (p *Sprite) Play__1(sound int, wait bool) {
}

type Game struct {
}
`
	gt := newGoxTest()
	_, err := gt.LoadGoPackage("foo", "foo.go", src)
	if err != nil {
		t.Fatal(err)
	}
	pkg := gt.NewPackage("", "test")
	foo := pkg.Import("foo")
	objSprite := foo.Ref("Sprite")
	typ := objSprite.Type().(*types.Named)
	//tyInt := types.Typ[types.Int]
	gameDecl := pkg.NewType("Game").InitType(pkg, types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, pkg.Types, "play", types.Typ[types.Bool], false),
	}, nil))
	spriteDecl := pkg.NewType("Sprite").InitType(pkg, types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, pkg.Types, "Sprite", typ, true),
		types.NewField(token.NoPos, pkg.Types, "Game", types.NewPointer(gameDecl.Obj().Type()), true),
	}, nil))

	cb := pkg.NewFunc(nil, "Example", nil, nil, false).BodyStart(pkg).
		NewVar(types.NewPointer(spriteDecl.Obj().Type()), "sprite").
		If().Debug(func(cb *gogen.CodeBuilder) {
		_, err = cb.VarVal("sprite").Member("play", 0, gogen.MemberFlagAutoProperty)
		if err != nil {
			t.Fatal("tbl.Member(col):", err)
		}
	}).Then().End()
	cb.End()

	domTest(t, pkg, `package test

import "foo"

type Game struct {
	play bool
}
type Sprite struct {
	foo.Sprite
	*Game
}

func Example() {
	var sprite *Sprite
	if sprite.play {
	}
}
`)
}

func TestNewParamEx(t *testing.T) {
	pkg := newMainPackage()

	regularParam := newParam(pkg, token.NoPos, "regular", types.Typ[types.String])
	nonOptionalParam := pkg.NewParam(token.NoPos, "nonOptional", types.Typ[types.Bool], false)
	optionalParam := pkg.NewParam(token.NoPos, "optional", types.Typ[types.Int], true)

	params := types.NewTuple(regularParam, nonOptionalParam, optionalParam)
	pkg.NewFunc(nil, "testFunc", params, nil, false).BodyStart(pkg).End()

	domTest(t, pkg, `package main

func testFunc(regular string, nonOptional bool, __xgo_optional_optional int) {
}
`)
}

func TestNewParamExWithBodyRef(t *testing.T) {
	pkg := newMainPackage()

	bar := pkg.NewParam(token.NoPos, "bar", types.Typ[types.Int], true)
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])

	pkg.NewFunc(nil, "foo", types.NewTuple(bar), types.NewTuple(ret), false).BodyStart(pkg).
		Val(bar).Val(1).BinaryOp(token.ADD).Return(1).
		End()

	domTest(t, pkg, `package main

func foo(__xgo_optional_bar int) int {
	return __xgo_optional_bar + 1
}
`)
}

func TestValidateParamOrderValid(t *testing.T) {
	pkg := newMainPackage()

	positional1 := newParam(pkg, token.NoPos, "a", types.Typ[types.String])
	positional2 := newParam(pkg, token.NoPos, "b", types.Typ[types.Int])
	optional1 := pkg.NewParam(token.NoPos, "c", types.Typ[types.Bool], true)
	optional2 := pkg.NewParam(token.NoPos, "d", types.Typ[types.Float64], true)

	params := types.NewTuple(positional1, positional2, optional1, optional2)
	pkg.NewFunc(nil, "validFunc", params, nil, false).BodyStart(pkg).End()

	domTest(t, pkg, `package main

func validFunc(a string, b int, __xgo_optional_c bool, __xgo_optional_d float64) {
}
`)
}

func TestValidateParamOrderValidWithVariadic(t *testing.T) {
	pkg := newMainPackage()

	positional := newParam(pkg, token.NoPos, "a", types.Typ[types.String])
	optional := pkg.NewParam(token.NoPos, "b", types.Typ[types.Int], true)
	variadic := newParam(pkg, token.NoPos, "args", types.NewSlice(types.Typ[types.String]))

	params := types.NewTuple(positional, optional, variadic)
	pkg.NewFunc(nil, "variadicFunc", params, nil, true).BodyStart(pkg).End()

	domTest(t, pkg, `package main

func variadicFunc(a string, __xgo_optional_b int, args ...string) {
}
`)
}

func TestValidateParamOrderInvalidPositionalAfterOptional(t *testing.T) {
	pkg := newMainPackage()

	positional1 := newParam(pkg, token.NoPos, "a", types.Typ[types.String])
	optional := pkg.NewParam(token.NoPos, "b", types.Typ[types.Int], true)
	positional2 := newParam(pkg, token.NoPos, "c", types.Typ[types.Bool])

	params := types.NewTuple(positional1, optional, positional2)

	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for positional parameter after optional parameter")
		} else if err, ok := r.(error); ok {
			expected := "positional parameter c must come before optional parameters"
			if !strings.Contains(err.Error(), expected) {
				t.Errorf("Expected error message to contain %q, got %q", expected, err.Error())
			}
		}
	}()

	pkg.NewFunc(nil, "invalidFunc", params, nil, false)
}

func TestValidateParamOrderOnlyOptional(t *testing.T) {
	pkg := newMainPackage()

	optional1 := pkg.NewParam(token.NoPos, "a", types.Typ[types.Int], true)
	optional2 := pkg.NewParam(token.NoPos, "b", types.Typ[types.String], true)

	params := types.NewTuple(optional1, optional2)
	pkg.NewFunc(nil, "onlyOptionalFunc", params, nil, false).BodyStart(pkg).End()

	domTest(t, pkg, `package main

func onlyOptionalFunc(__xgo_optional_a int, __xgo_optional_b string) {
}
`)
}

func TestValidateParamOrderOnlyPositional(t *testing.T) {
	pkg := newMainPackage()

	positional1 := newParam(pkg, token.NoPos, "a", types.Typ[types.Int])
	positional2 := newParam(pkg, token.NoPos, "b", types.Typ[types.String])

	params := types.NewTuple(positional1, positional2)
	pkg.NewFunc(nil, "onlyPositionalFunc", params, nil, false).BodyStart(pkg).End()

	domTest(t, pkg, `package main

func onlyPositionalFunc(a int, b string) {
}
`)
}

func TestValidateParamOrderInvalidOptionalAsVariadic(t *testing.T) {
	pkg := newMainPackage()

	positional := newParam(pkg, token.NoPos, "a", types.Typ[types.String])
	optionalVariadic := pkg.NewParam(token.NoPos, "args", types.NewSlice(types.Typ[types.String]), true)

	params := types.NewTuple(positional, optionalVariadic)

	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for optional variadic parameter")
		} else if err, ok := r.(error); ok {
			expected := "variadic parameter cannot be optional"
			if !strings.Contains(err.Error(), expected) {
				t.Errorf("Expected error message to contain %q, got %q", expected, err.Error())
			}
		}
	}()

	pkg.NewFunc(nil, "invalidFunc", params, nil, true)
}

func TestOptionalParamCallWithAllArgs(t *testing.T) {
	pkg := newMainPackage()

	x := newParam(pkg, token.NoPos, "x", types.Typ[types.Int])
	y := pkg.NewParam(token.NoPos, "y", types.Typ[types.Int], true)
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])

	params := types.NewTuple(x, y)
	results := types.NewTuple(ret)
	pkg.NewFunc(nil, "add", params, results, false).BodyStart(pkg).
		Val(x).Val(y).BinaryOp(token.ADD).Return(1).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(pkg.Types.Scope().Lookup("add")).Val(1).Val(2).Call(2).EndStmt().
		End()

	domTest(t, pkg, `package main

func add(x int, __xgo_optional_y int) int {
	return x + __xgo_optional_y
}
func main() {
	add(1, 2)
}
`)
}

func TestOptionalParamCallWithMissingOptional(t *testing.T) {
	pkg := newMainPackage()

	x := newParam(pkg, token.NoPos, "x", types.Typ[types.Int])
	y := pkg.NewParam(token.NoPos, "y", types.Typ[types.Int], true)
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])

	params := types.NewTuple(x, y)
	results := types.NewTuple(ret)
	pkg.NewFunc(nil, "add", params, results, false).BodyStart(pkg).
		Val(x).Val(y).BinaryOp(token.ADD).Return(1).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(pkg.Types.Scope().Lookup("add")).Val(5).Call(1).EndStmt().
		End()

	domTest(t, pkg, `package main

func add(x int, __xgo_optional_y int) int {
	return x + __xgo_optional_y
}
func main() {
	add(5, 0)
}
`)
}

func TestOptionalParamCallMultipleOptional(t *testing.T) {
	pkg := newMainPackage()

	x := newParam(pkg, token.NoPos, "x", types.Typ[types.Int])
	y := pkg.NewParam(token.NoPos, "y", types.Typ[types.Int], true)
	z := pkg.NewParam(token.NoPos, "z", types.Typ[types.String], true)
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.String])

	params := types.NewTuple(x, y, z)
	results := types.NewTuple(ret)
	pkg.NewFunc(nil, "format", params, results, false).BodyStart(pkg).
		Val(z).Return(1).
		End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(pkg.Types.Scope().Lookup("format")).Val(10).Call(1).EndStmt().
		End()

	domTest(t, pkg, `package main

func format(x int, __xgo_optional_y int, __xgo_optional_z string) string {
	return __xgo_optional_z
}
func main() {
	format(10, 0, "")
}
`)
}

func TestOptionalParamCallPartialOptional(t *testing.T) {
	pkg := newMainPackage()

	x := newParam(pkg, token.NoPos, "x", types.Typ[types.Int])
	y := pkg.NewParam(token.NoPos, "y", types.Typ[types.Int], true)
	z := pkg.NewParam(token.NoPos, "z", types.Typ[types.Bool], true)

	params := types.NewTuple(x, y, z)
	pkg.NewFunc(nil, "test", params, nil, false).BodyStart(pkg).End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(pkg.Types.Scope().Lookup("test")).Val(1).Val(2).Call(2).EndStmt().
		End()

	domTest(t, pkg, `package main

func test(x int, __xgo_optional_y int, __xgo_optional_z bool) {
}
func main() {
	test(1, 2, false)
}
`)
}

func TestOptionalParamCallDifferentTypes(t *testing.T) {
	pkg := newMainPackage()

	bar := pkg.Import("github.com/goplus/gogen/internal/bar")
	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(bar.Ref("CreateUser")).Val("Alice").Call(1).EndStmt().
		End()

	domTest(t, pkg, `package main

import "github.com/goplus/gogen/internal/bar"

func main() {
	bar.CreateUser("Alice", 0, false)
}
`)
}

func TestOptionalParamWithVariadic(t *testing.T) {
	pkg := newMainPackage()

	x := newParam(pkg, token.NoPos, "x", types.Typ[types.Int])
	y := pkg.NewParam(token.NoPos, "y", types.Typ[types.Int], true)
	z := newParam(pkg, token.NoPos, "z", types.NewSlice(types.Typ[types.String]))

	params := types.NewTuple(x, y, z)
	pkg.NewFunc(nil, "test", params, nil, true).BodyStart(pkg).End()

	pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
		Val(pkg.Types.Scope().Lookup("test")).Val(1).Call(1).EndStmt().
		End()

	domTest(t, pkg, `package main

func test(x int, __xgo_optional_y int, z ...string) {
}
func main() {
	test(1, 0)
}
`)
}

// ----------------------------------------------------------------------------
