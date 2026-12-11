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
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/goplus/gogen"
	xtoken "github.com/goplus/gogen/token"
)

func codeErrorTest(t *testing.T, msg string, source func(pkg *gogen.Package), disableRecover ...bool) {
	t.Run(msg, func(t *testing.T) {
		pkg := newMainPackage()
		codeErrorTestDo(t, pkg, msg, source, disableRecover...)
	})
}

func codeErrorTestEx(t *testing.T, pkg *gogen.Package, msg string, source func(pkg *gogen.Package), disableRecover ...bool) {
	t.Run(msg, func(t *testing.T) {
		codeErrorTestDo(t, pkg, msg, source, disableRecover...)
	})
}

func codeErrorTestDo(t *testing.T, pkg *gogen.Package, msg string, source func(pkg *gogen.Package), disableRecover ...bool) {
	pos2Positions = map[token.Pos]token.Position{}
	if !(disableRecover != nil && disableRecover[0]) {
		defer func() {
			if e := recover(); e != nil {
				switch err := e.(type) {
				case *gogen.CodeError, *gogen.MatchError:
					defer recover()
					pkg.CB().ResetStmt()
					if ret := err.(error).Error(); ret != msg {
						t.Fatalf("\nError: \"%s\"\nExpected: \"%s\"\n", ret, msg)
					}
				case *gogen.ImportError:
					if ret := err.Error(); ret != msg {
						t.Fatalf("\nError: \"%s\"\nExpected: \"%s\"\n", ret, msg)
					}
				case error:
					if ret := err.Error(); ret != msg {
						t.Fatalf("\nError: \"%s\"\nExpected: \"%s\"\n", ret, msg)
					}
				default:
					t.Fatalf("Unexpected error: %v (%T)\n", e, e)
				}
			} else {
				t.Fatal("no error?")
			}
		}()
	}
	source(pkg)
	var b bytes.Buffer
	gogen.WriteTo(&b, pkg, "")
}

func panicErrorTest(t *testing.T, name, msg string, source func()) {
	t.Run(name, func(t *testing.T) {
		defer func() {
			if e := recover(); e != nil {
				if ret := fmt.Sprint(e); ret != msg {
					t.Fatalf("\nError: \"%s\"\nExpected: \"%s\"\n", ret, msg)
				}
			} else {
				t.Fatal("no error?")
			}
		}()
		source()
	})
}

func newFunc(
	pkg *gogen.Package, line, column int, rline, rcolumn int,
	recv *types.Var, name string, params, results *types.Tuple, variadic bool) *gogen.Func {
	pos := position(line, column)
	fn, err := pkg.NewFuncWith(
		pos, name, types.NewSignatureType(recv, nil, nil, params, results, variadic), func() token.Pos {
			return position(rline, rcolumn)
		})
	if err != nil {
		panic(err)
	}
	return fn
}

func TestErrIf(t *testing.T) {
	codeErrorTest(t, "./foo.gop:1:3: non-boolean condition in if statement",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				If().Val(1, source("1", 1, 3)).Then(source("1", 1, 3)). // if 1
				End()
		})
}

func TestErrSwitch(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:5: cannot use 1 (type untyped int) as type string",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Switch().Val(`"x"`, source("x", 1, 3)).Then().  // switch "x"
				Case().Val(1, source("1", 2, 5)).Val(2).Then(). // case 1, 2:
				/**/ End().
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: cannot use 1 (type untyped int) as type bool",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Switch().None().Then().                         // switch
				Case().Val(1, source("1", 2, 5)).Val(2).Then(). // case 1, 2:
				/**/ End().
				End()
		})
}

func TestErrAutoLambda(t *testing.T) {
	codeErrorTest(t, `./foo.gop:5:2: can't use return/continue/break/goto in auto lambda`, func(pkg *gogen.Package) {
		cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
		sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
		cb.NewClosureWith(sig, gogen.AutoLambdaLoop).BodyStart(pkg).
			Return(0, source("foo", 5, 2)).
			End()
		cb.End()
	})
	codeErrorTest(t, `./foo.gop:6:1: can't use return/continue/break/goto in auto lambda`, func(pkg *gogen.Package) {
		cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
		sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
		cb.NewClosureWith(sig, gogen.AutoLambdaLoop).BodyStart(pkg).
			Break(nil).
			End(source("foo", 6, 1))
		cb.End()
	})
}

func TestErrTypeRedefined(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:5: foo redeclared in this block\n\tprevious declaration at ./foo.gop:1:5", func(pkg *gogen.Package) {
		typ := pkg.NewType("foo", source("foo", 1, 5))
		if typ.Inited() {
			t.Fatal("NewType failed: inited?")
		}
		pkg.NewType("foo", source("foo", 2, 5))
	})
}

func TestErrTypeSwitch(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:9: impossible type switch case: v (type interface{Bar()}) cannot have dynamic type int (missing Bar method)",
		func(pkg *gogen.Package) {
			methods := []*types.Func{
				types.NewFunc(token.NoPos, pkg.Types, "Bar", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
			}
			tyInterf := types.NewInterfaceType(methods, nil).Complete()
			v := newParam(pkg, token.NoPos, "v", tyInterf)
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				/**/ TypeSwitch("t").Val(v, source("v", 1, 5)).TypeAssertThen().
				/**/ TypeCase().Typ(types.Typ[types.Int], source("int", 2, 9)).Then().
				/**/ End().
				End()
		})
	codeErrorTest(t, "./foo.gop:2:9: 1 (type untyped int) is not a type",
		func(pkg *gogen.Package) {
			v := newParam(pkg, token.NoPos, "v", gogen.TyEmptyInterface)
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				/**/ TypeSwitch("t").Val(v).TypeAssertThen().
				/**/ TypeCase().Val(1, source("1", 2, 9)).Then().
				/**/ End().
				End()
		})
}

func TestErrAssignOp(t *testing.T) {
	codeErrorTest(t, `-: cannot use  (type untyped int) as type string in argument to `,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "a").
				VarRef(ctxRef(pkg, "a"), source("a")).Val(10).AssignOp(token.ADD_ASSIGN).
				End()
		})
}

func TestErrBinaryOp(t *testing.T) {
	codeErrorTestEx(t, newXGoMainPackage(), `-: invalid operation: / (mismatched types string and untyped int)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "s").
				VarVal("s").Val(180).BinaryOp(token.QUO).EndStmt().
				End()
		})
	codeErrorTest(t, `-: invalid operation: * (mismatched types int and float64)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				NewVar(types.Typ[types.Float64], "b").
				VarVal("a").VarVal("b").BinaryOp(token.MUL).EndStmt().
				End()
		})
	codeErrorTest(t, `./foo.gop:2:9: invalid operation: a * b (mismatched types int and float64)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				NewVar(types.Typ[types.Float64], "b").
				VarVal("a").VarVal("b").BinaryOp(token.MUL, source(`a * b`, 2, 9)).EndStmt().
				End()
		})
	codeErrorTest(t, `./foo.gop:2:9: invalid operation: v != 3 (mismatched types interface{Bar()} and untyped int)`,
		func(pkg *gogen.Package) {
			methods := []*types.Func{
				types.NewFunc(token.NoPos, pkg.Types, "Bar", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
			}
			tyInterf := types.NewInterfaceType(methods, nil).Complete()
			params := types.NewTuple(newParam(pkg, token.NoPos, "v", tyInterf))
			pkg.NewFunc(nil, "foo", params, nil, false).BodyStart(pkg).
				/**/ If().VarVal("v").Val(3).BinaryOp(token.NEQ, source(`v != 3`, 2, 9)).Then().
				/**/ End().
				End()
		})
	codeErrorTest(t, `./foo.gop:2:9: invalid operation: sl == v (mismatched types []int and interface{Bar()})`,
		func(pkg *gogen.Package) {
			methods := []*types.Func{
				types.NewFunc(token.NoPos, pkg.Types, "Bar", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
			}
			tyInterf := types.NewInterfaceType(methods, nil).Complete()
			params := types.NewTuple(newParam(pkg, token.NoPos, "v", tyInterf))
			pkg.NewFunc(nil, "foo", params, nil, false).BodyStart(pkg).
				NewVar(types.NewSlice(types.Typ[types.Int]), "sl").
				/**/ If().Val(ctxRef(pkg, "sl")).VarVal("v").BinaryOp(token.EQL, source(`sl == v`, 2, 9)).Then().
				/**/ End().
				End()
		})
	codeErrorTest(t, `./foo.gop:2:9: invalid operation: 3 == "Hi" (mismatched types untyped int and untyped string)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				/**/ If().Val(3).Val("Hi").BinaryOp(token.EQL, source(`3 == "Hi"`, 2, 9)).Then().
				/**/ End().
				End()
		})
}

func TestErrConstantComplexComparison(t *testing.T) {
	for _, tt := range []struct {
		name, expression, diagnostic string
	}{
		{"ConvertedString", "2i < string(65)", "mismatched types untyped complex and string"},
		{"ConvertedStringReversed", "string(65) >= 2i", "mismatched types string and untyped complex"},
		{"TypedString", `2i <= string("A")`, "mismatched types untyped complex and string"},
		{"NonOrderableComplex", "complex64(1) < complex64(2)", "operator < not defined on complex64"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testConstantBinaryError(t, tt.expression, tt.diagnostic)
		})
	}
}

func TestErrShiftString(t *testing.T) {
	codeErrorTest(t, `invalid shift count: cannot convert type untyped string to type uint`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).Val("12").BinaryOp(token.SHL).EndStmt().
				End()
		})
}

func TestErrBinaryOp2(t *testing.T) {
	codeErrorTest(t, `-: invalid operation: operator <> not defined on a (int)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				NewVar(types.Typ[types.Int], "b").
				VarVal("a", source("a")).VarVal("b").BinaryOp(xtoken.BIDIARROW).EndStmt().
				End()
		})
}

func TestErrTypeAssert(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:9: impossible type assertion:\n\tstring does not implement bar (missing Bar method)",
		func(pkg *gogen.Package) {
			methods := []*types.Func{
				types.NewFunc(token.NoPos, pkg.Types, "Bar", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
			}
			tyInterf := types.NewInterfaceType(methods, nil).Complete()
			bar := pkg.NewType("bar").InitType(pkg, tyInterf)
			params := types.NewTuple(newParam(pkg, token.NoPos, "v", bar))
			pkg.NewFunc(nil, "foo", params, nil, false).BodyStart(pkg).
				DefineVarStart(0, "x").VarVal("v").
				TypeAssert(types.Typ[types.String], 0, source("v.(string)", 2, 9)).EndInit(1).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:9: invalid type assertion: v.(string) (non-interface type int on left)",
		func(pkg *gogen.Package) {
			params := types.NewTuple(newParam(pkg, token.NoPos, "v", types.Typ[types.Int]))
			pkg.NewFunc(nil, "foo", params, nil, false).BodyStart(pkg).
				DefineVarStart(0, "x").VarVal("v").
				TypeAssert(types.Typ[types.String], 0, source("v.(string)", 2, 9)).EndInit(1).
				End()
		})
}

func TestErrConst(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:9: cannot use 1 (type untyped int) as type string in assignment",
		func(pkg *gogen.Package) {
			pkg.NewConstStart(pkg.Types.Scope(), position(2, 7), types.Typ[types.String], "a").Val(1, source("1", 2, 9)).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: missing value in const declaration",
		func(pkg *gogen.Package) {
			pkg.NewConstStart(pkg.Types.Scope(), position(2, 7), nil, "a", "b").Val(1).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: extra expression in const declaration",
		func(pkg *gogen.Package) {
			pkg.NewConstStart(pkg.Types.Scope(), position(2, 7), nil, "a").Val(1).Val(2).EndInit(2)
		})
	codeErrorTest(t, "./foo.gop:2:7: a redeclared in this block\n\tprevious declaration at ./foo.gop:1:5",
		func(pkg *gogen.Package) {
			pkg.NewVarStart(position(1, 5), nil, "a").Val(1).EndInit(1)
			pkg.NewConstStart(pkg.Types.Scope(), position(2, 7), nil, "a").Val(2).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: a redeclared in this block\n\tprevious declaration at ./foo.gop:1:5",
		func(pkg *gogen.Package) {
			scope := pkg.Types.Scope()
			pkg.NewConstStart(scope, position(1, 5), nil, "a").Val(2).EndInit(1)
			pkg.NewVarDefs(scope).New(position(2, 7), types.Typ[types.Int], "a").InitStart(pkg).Val(1).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: const initializer len(a) is not a constant",
		func(pkg *gogen.Package) {
			pkg.NewVar(position(1, 5), types.NewSlice(types.Typ[types.Int]), "a")
			pkg.NewConstStart(pkg.Types.Scope(), position(2, 7), nil, "b").
				Val(ctxRef(pkg, "len")).VarVal("a").CallWith(1, 0, 0, source("len(a)", 2, 10)).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:9: a redeclared in this block\n\tprevious declaration at ./foo.gop:1:5",
		func(pkg *gogen.Package) {
			pkg.NewVarStart(position(1, 5), nil, "a").Val(1).EndInit(1)
			pkg.NewConstDefs(pkg.Types.Scope()).
				New(func(cb *gogen.CodeBuilder) int {
					cb.Val(2)
					return 1
				}, 0, position(2, 7), nil, "_").
				Next(1, position(2, 9), "a")
		})
	codeErrorTest(t, "./foo.gop:2:9: extra expression in const declaration",
		func(pkg *gogen.Package) {
			pkg.NewConstDefs(pkg.Types.Scope()).
				New(func(cb *gogen.CodeBuilder) int {
					cb.Val(2)
					cb.Val(ctxRef(pkg, "iota"))
					return 2
				}, 0, position(2, 7), nil, "a", "b").
				Next(1, position(2, 9), "c")
		})
	codeErrorTest(t, "./foo.gop:2:9: missing value in const declaration",
		func(pkg *gogen.Package) {
			pkg.NewConstDefs(pkg.Types.Scope()).
				New(func(cb *gogen.CodeBuilder) int {
					cb.Val(2)
					cb.Val(ctxRef(pkg, "iota"))
					return 2
				}, 0, position(2, 7), nil, "a", "b").
				Next(1, position(2, 9), "c", "d", "e")
		})
}

func TestErrNewVar(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:9: cannot use 1 (type untyped int) as type string in assignment",
		func(pkg *gogen.Package) {
			pkg.NewVarStart(position(2, 7), types.Typ[types.String], "a").Val(1, source("1", 2, 9)).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: assignment mismatch: 1 variables but fmt.Println returns 2 values",
		func(pkg *gogen.Package) {
			fmt := pkg.Import("fmt")
			pkg.NewVarStart(position(2, 7), nil, "a").
				Val(fmt.Ref("Println")).Val(2).CallWith(1, 0, 0, source("fmt.Println(2)", 2, 11)).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: assignment mismatch: 1 variables but 2 values",
		func(pkg *gogen.Package) {
			pkg.NewVarStart(position(2, 7), nil, "a").Val(1).Val(2).EndInit(2)
		})
	codeErrorTest(t, "./foo.gop:2:7: assignment mismatch: 2 variables but 1 values",
		func(pkg *gogen.Package) {
			pkg.NewVarStart(position(2, 7), nil, "a", "b").Val(2).EndInit(1)
		})
	codeErrorTest(t, "./foo.gop:2:7: a redeclared in this block\n\tprevious declaration at ./foo.gop:1:5",
		func(pkg *gogen.Package) {
			pkg.NewVarStart(position(1, 5), nil, "a").Val(1).EndInit(1)
			pkg.NewVarStart(position(2, 7), nil, "a").Val(2).EndInit(1)
		})
}

func TestErrDefineVar(t *testing.T) {
	handleErr = func(err error) {
		if err.Error() != "./foo.gop:2:1: no new variables on left side of :=" {
			t.Fatal("TestErrDefineVar:", err)
		}
	}
	codeErrorTest(t, `./foo.gop:2:6: cannot use "Hi" (type untyped string) as type int in assignment`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "foo").Val(1).EndInit(1).
				DefineVarStart(position(2, 1), "foo").Val("Hi", source(`"Hi"`, 2, 6)).EndInit(1).
				End()
		})
}

func TestErrForRange(t *testing.T) {
	codeErrorTest(t, `./foo.gop:1:17: cannot range over v (type *github.com/goplus/gogen/internal/foo.Foo3)`,
		func(pkg *gogen.Package) {
			foo := pkg.Import("github.com/goplus/gogen/internal/foo")
			bar := foo.Ref("Foo3").Type()
			v := newParam(pkg, token.NoPos, "v", types.NewPointer(bar))
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				ForRange("a", "b").
				Val(v, source("v", 1, 9)).
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: cannot range over v (type bool)`,
		func(pkg *gogen.Package) {
			bar := types.Typ[types.Bool]
			v := newParam(pkg, token.NoPos, "v", bar)
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				NewVar(bar, "a", "b").
				ForRange().
				VarRef("a").
				VarRef("b").
				Val(v, source("v", 1, 9)).
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: cannot range over v (type *github.com/goplus/gogen/internal/foo.Bar2)`,
		func(pkg *gogen.Package) {
			foo := pkg.Import("github.com/goplus/gogen/internal/foo")
			bar := foo.Ref("Bar2").Type()
			v := newParam(pkg, token.NoPos, "v", types.NewPointer(bar))
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				ForRange("a", "b").
				Val(v, source("v", 1, 9)).
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: cannot range over v (type *github.com/goplus/gogen/internal/foo.Bar3)`,
		func(pkg *gogen.Package) {
			foo := pkg.Import("github.com/goplus/gogen/internal/foo")
			bar := foo.Ref("Bar3").Type()
			v := newParam(pkg, token.NoPos, "v", types.NewPointer(bar))
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				ForRange("a", "b").
				Val(v, source("v", 1, 9)).
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: range over 13 permits only one iteration variable`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				ForRange("a", "b").
				Val(13, source("13", 1, 9)).
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: too many variables in range`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a", "b", "c").
				ForRange().
				VarRef(ctxRef(pkg, "a")).
				VarRef(ctxRef(pkg, "b")).
				VarRef(ctxRef(pkg, "c")).
				Val("Hello").
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: too many variables in range`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				ForRange("a", "b", "c").
				Val("Hello").
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:5: cannot assign type string to a (type int) in range`,
		func(pkg *gogen.Package) {
			tySlice := types.NewSlice(types.Typ[types.String])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "a").Val(1).EndInit(1).
				NewVar(tySlice, "b").
				ForRange().
				VarRef(nil).
				VarRef(ctxRef(pkg, "a"), source("a", 1, 5)).
				Val(ctxRef(pkg, "b"), source("b", 1, 9)).
				RangeAssignThen(token.NoPos).
				End().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:17: a redeclared in this block`,
		func(pkg *gogen.Package) {
			tyMap := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
			v := newParam(pkg, token.NoPos, "v", tyMap)
			pkg.NewFunc(nil, "foo", types.NewTuple(v), nil, false).BodyStart(pkg).
				ForRange("a", "a").
				Val(v, source("v", 1, 9)).
				RangeAssignThen(position(1, 17)).
				End().
				End()
		})
}

func TestErrAssign(t *testing.T) {
	codeErrorTest(t, "./foo.gop:1:3: assignment mismatch: 1 variables but bar returns 2 values",
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(1, 15), "", gogen.TyError)
			newFunc(pkg, 3, 5, 3, 7, nil, "bar", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				ZeroLit(types.Typ[types.Int]).ZeroLit(gogen.TyError).Return(2).End()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "x").
				VarRef(ctxRef(pkg, "x")).
				Val(ctxRef(pkg, "bar")).
				CallWith(0, 0, 0, source("bar()", 1, 5)).
				AssignWith(1, 1, source("x = bar()", 1, 3)).
				End()
		})
	codeErrorTest(t, "./foo.gop:1:3: assignment mismatch: 1 variables but 2 values",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "x").
				VarRef(ctxRef(pkg, "x")).
				Val(1).Val(2).
				AssignWith(1, 2, source("x = 1, 2", 1, 3)).
				End()
		})
}

func TestErrFunc(t *testing.T) {
	codeErrorTest(t, `./foo.gop:5:1: main redeclared in this block
	./foo.gop:1:10: other declaration of main`,
		func(pkg *gogen.Package) {
			sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
			pkg.NewFuncDecl(position(1, 10), "main", sig).BodyStart(pkg).End()
			pkg.NewFuncDecl(position(5, 1), "main", sig).BodyStart(pkg).End()
		})
}

func TestErrFuncCall(t *testing.T) {
	codeErrorTest(t, `./foo.gop:2:10: cannot call non-function a() (type int)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				VarVal("a").CallWith(0, 0, 0, source("a()", 2, 10)).
				End()
		})
	codeErrorTest(t, `./foo.gop:2:10: cannot use ... in call to non-variadic foo`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "foo", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				Val(ctxRef(pkg, "foo"), source("foo", 2, 2)).VarVal("a").CallWith(1, 0, 1, source("foo(a...)", 2, 10)).
				End()
		})
	codeErrorTest(t, `./foo.gop:3:5: cannot use a (type bool) as type int in argument to foo(a)`,
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", types.NewTuple(retInt), nil, false).BodyStart(pkg).
				End()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Debug(func(cb *gogen.CodeBuilder) {
					pkg.NewVar(position(2, 9), types.Typ[types.Bool], "a")
				}).
				Val(ctxRef(pkg, "foo")).Val(ctxRef(pkg, "a"), source("a", 3, 5)).
				CallWith(1, 0, 0, source("foo(a)", 3, 10)).
				End()
		})
	codeErrorTest(t, `./foo.gop:2:10: not enough arguments in call to foo
	have (int)
	want (int, int)`,
		func(pkg *gogen.Package) {
			argInt1 := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			argInt2 := newParam(pkg, position(1, 15), "", types.Typ[types.Int])
			pkg.NewFunc(nil, "foo", types.NewTuple(argInt1, argInt2), nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				Val(ctxRef(pkg, "foo"), source("foo", 2, 2)).VarVal("a").CallWith(1, 0, 0, source("foo(a)", 2, 10)).
				End()

		})
	codeErrorTest(t, `./foo.gop:2:10: too many arguments in call to foo
	have (int, untyped int, untyped int)
	want (int, int)`,
		func(pkg *gogen.Package) {
			argInt1 := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			argInt2 := newParam(pkg, position(1, 15), "", types.Typ[types.Int])
			pkg.NewFunc(nil, "foo", types.NewTuple(argInt1, argInt2), nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				Val(ctxRef(pkg, "foo"), source("foo", 2, 2)).VarVal("a").Val(1).Val(2).CallWith(3, 0, 0, source("foo(a, 1, 2)", 2, 10)).
				End()

		})
	codeErrorTest(t, `./foo.gop:2:10: not enough arguments in call to foo
	have (int)
	want (int, int, []int)`,
		func(pkg *gogen.Package) {
			argInt1 := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			argInt2 := newParam(pkg, position(1, 15), "", types.Typ[types.Int])
			argIntSlice3 := newParam(pkg, position(1, 20), "", types.NewSlice(types.Typ[types.Int]))
			pkg.NewFunc(nil, "foo", types.NewTuple(argInt1, argInt2, argIntSlice3), nil, true).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				Val(ctxRef(pkg, "foo"), source("foo", 2, 2)).VarVal("a").CallWith(1, 0, 0, source("foo(a)", 2, 10)).
				End()
		})
}

func TestErrReturn(t *testing.T) {
	codeErrorTest(t, `./foo.gop:2:9: cannot use "Hi" (type untyped string) as type error in return argument`,
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(1, 15), "", gogen.TyError)
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				Val(1, source("1", 2, 7)).
				Val("Hi", source(`"Hi"`, 2, 9)).
				Return(2, source(`return 1, "Hi"`, 2, 5)).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: cannot use byte value as type error in return argument",
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(1, 15), "", gogen.TyError)
			retInt2 := newParam(pkg, position(3, 10), "", types.Typ[types.Int])
			retByte := newParam(pkg, position(3, 15), "", gogen.TyByte)
			newFunc(pkg, 3, 5, 3, 7, nil, "bar", nil, types.NewTuple(retInt2, retByte), false).BodyStart(pkg).
				ZeroLit(types.Typ[types.Int]).ZeroLit(gogen.TyByte).Return(2).End()
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				Val(ctxRef(pkg, "bar")).
				CallWith(0, 0, 0, source("bar()", 2, 9)).
				Return(1, source("return bar()", 2, 5)).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: too many arguments to return\n\thave (untyped int, untyped int, untyped int)\n\twant (int, error)",
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(1, 15), "", gogen.TyError)
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				Val(1, source("1", 2, 7)).
				Val(2, source("2", 2, 9)).
				Val(3, source("3", 2, 11)).
				Return(3, source("return 1, 2, 3", 2, 5)).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: too few arguments to return\n\thave (untyped int)\n\twant (int, error)",
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(1, 15), "", gogen.TyError)
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				Val(1, source("1", 2, 7)).
				Return(1, source("return 1", 2, 5)).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: too few arguments to return\n\thave (byte)\n\twant (int, error)",
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(1, 15), "", gogen.TyError)
			ret := newParam(pkg, position(3, 10), "", gogen.TyByte)
			newFunc(pkg, 3, 5, 3, 7, nil, "bar", nil, types.NewTuple(ret), false).BodyStart(pkg).
				ZeroLit(gogen.TyByte).Return(1).End()
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				Val(ctxRef(pkg, "bar")).
				CallWith(0, 0, 0, source("bar()", 2, 9)).
				Return(1, source("return bar()", 2, 5)).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: too many arguments to return\n\thave (int, error)\n\twant (byte)",
		func(pkg *gogen.Package) {
			retInt := newParam(pkg, position(3, 10), "", types.Typ[types.Int])
			retErr := newParam(pkg, position(3, 15), "", gogen.TyError)
			newFunc(pkg, 3, 5, 3, 7, nil, "bar", nil, types.NewTuple(retInt, retErr), false).BodyStart(pkg).
				ZeroLit(types.Typ[types.Int]).ZeroLit(gogen.TyError).Return(2).End()
			ret := newParam(pkg, position(1, 10), "", gogen.TyByte)
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
				Val(ctxRef(pkg, "bar")).
				CallWith(0, 0, 0, source("bar()", 2, 9)).
				Return(1, source("return bar()", 2, 5)).
				End()
		})
	codeErrorTest(t, "./foo.gop:2:5: not enough arguments to return\n\thave ()\n\twant (byte)",
		func(pkg *gogen.Package) {
			ret := newParam(pkg, position(1, 10), "", gogen.TyByte)
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
				Return(0, source("return", 2, 5)).
				End()
		})
}

func TestErrInitFunc(t *testing.T) {
	codeErrorTest(t, "./foo.gop:1:5: func init must have no arguments and no return values", func(pkg *gogen.Package) {
		v := newParam(pkg, token.NoPos, "v", gogen.TyByte)
		newFunc(pkg, 1, 5, 1, 7, nil, "init", types.NewTuple(v), nil, false).BodyStart(pkg).End()
	})
}

func TestErrMissingReturn(t *testing.T) {
	// Function with return value but empty body
	codeErrorTest(t, "./foo.gop:3:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
		newFunc(pkg, 1, 5, 3, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			NewVar(types.Typ[types.Int], "x").
			End(source("}", 3, 1))
	})
	// Function with return value, has if but no else
	codeErrorTest(t, "./foo.gop:6:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
		newFunc(pkg, 1, 5, 6, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			If().Val(true).Then().
			/**/ Val(1).Return(1).
			/**/ End().
			End(source("}", 6, 1))
	})
	// Switch without default case
	codeErrorTest(t, "./foo.gop:8:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
		newFunc(pkg, 1, 5, 8, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			Switch().Val(1).Then().
			/**/ Case().Val(1).Then().Val(1).Return(1).End().
			/**/ End().
			End(source("}", 8, 1))
	})
	// For loop with condition (not infinite)
	codeErrorTest(t, "./foo.gop:5:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, position(1, 10), "", types.Typ[types.Int])
		newFunc(pkg, 1, 5, 5, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			For().Val(true).Then().
			/**/ Val(1).Return(1).
			/**/ End().
			End(source("}", 5, 1))
	})
}

func TestMissingReturnValid(t *testing.T) {
	// Function with return statement - should not error
	pkg := newMainPackage()
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	newFunc(pkg, 1, 5, 3, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		Val(1).Return(1).
		End()

	// Function with if-else both returning - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	newFunc(pkg, 1, 5, 6, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		If().Val(true).Then().
		/**/ Val(1).Return(1).
		/**/ Else().
		/**/ Val(2).Return(1).
		/**/ End().
		End()

	// Switch with default and all cases returning - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	newFunc(pkg, 1, 5, 10, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		Switch().Val(1).Then().
		/**/ Case().Val(1).Then().Val(1).Return(1).End().
		/**/ Case().Then().Val(2).Return(1).End(). // default case
		/**/ End().
		End()

	// Infinite for loop (no condition) - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	newFunc(pkg, 1, 5, 5, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		For().None().Then().
		/**/ Val(1).Return(1).
		/**/ End().
		End()

	// Function with no return value - should not error
	pkg = newMainPackage()
	newFunc(pkg, 1, 5, 3, 1, nil, "foo", nil, nil, false).BodyStart(pkg).
		NewVar(types.Typ[types.Int], "x").
		End()

	// Closure with return - should not error
	pkg = newMainPackage()
	cb := pkg.CB()
	retType := types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.Int]))
	sig := types.NewSignatureType(nil, nil, nil, nil, retType, false)
	cb.NewClosureWith(sig).BodyStart(pkg).
		Val(42).Return(1).
		End()

	// Function with panic - should not error (panic is a terminating statement)
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		Val(pkg.Builtin().Ref("panic")).Val("err").Call(1).EndStmt().
		End()

	// Function with if-else both panic - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		If().Val(true).Then().
		/**/ Val(pkg.Builtin().Ref("panic")).Val("1").Call(1).EndStmt().
		/**/ Else().
		/**/ Val(pkg.Builtin().Ref("panic")).Val("2").Call(1).EndStmt().
		/**/ End().
		End()

	// Function with switch all cases panic - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		Switch().Val(1).Then().
		/**/ Case().Val(1).Then().
		/****/ Val(pkg.Builtin().Ref("panic")).Val("1").Call(1).EndStmt().
		/**/ End().
		/**/ Case().Then(). // default
		/****/ Val(pkg.Builtin().Ref("panic")).Val("2").Call(1).EndStmt().
		/**/ End().
		End().
		End()

	// Function with select all cases panic - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	chType := types.NewChan(types.SendRecv, types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		NewVar(chType, "ch").
		Select().
		/**/ CommCase().VarVal("ch").UnaryOp(token.ARROW).EndStmt().Then().
		/****/ Val(pkg.Builtin().Ref("panic")).Val("1").Call(1).EndStmt().
		/**/ End().
		/**/ CommDefaultThen().
		/****/ Val(pkg.Builtin().Ref("panic")).Val("2").Call(1).EndStmt().
		/**/ End().
		End().
		End()

	// Function with type switch all cases panic - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		NewVar(types.NewInterfaceType(nil, nil), "x").
		TypeSwitch("t").VarVal("x").TypeAssertThen().
		/**/ TypeCase().Typ(types.Typ[types.Int]).Then().
		/****/ Val(pkg.Builtin().Ref("panic")).Val("1").Call(1).EndStmt().
		/**/ End().
		/**/ TypeCase().Then(). // default
		/****/ Val(pkg.Builtin().Ref("panic")).Val("2").Call(1).EndStmt().
		/**/ End().
		End().
		End()

	// Function with for loop containing break - should error (break exits the loop)
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:6:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     for {
		//         break
		//     }
		// }
		newFunc(pkg, 1, 1, 6, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			For().None().Then().
			/**/ Break(nil).
			/**/ End().
			End(source("}", 6, 1))
	})

	// Function with infinite for loop without break - should not error
	pkg = newMainPackage()
	ret = newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	pkg.NewFunc(nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
		For().None().Then().
		/**/ Val(pkg.Builtin().Ref("panic")).Val("err").Call(1).EndStmt().
		/**/ End().
		End()

	// Function with labeled for loop and break to label - should error
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:7:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		// L:
		//     for {
		//         break L
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 7, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			For().None().Then().
			/**/ Break(l).
			/**/ End().
			End(source("}", 7, 1))
	})

	// Function with switch containing break inside if - tests hasBreak for IfStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:10:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     switch 1 {
		//     default:
		//         if true {
		//             break
		//         }
		//     }
		// }
		newFunc(pkg, 1, 1, 10, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			Switch().Val(1).Then().
			/**/ Case().Then(). // default
			/****/ If().Val(true).Then().
			/******/ Break(nil).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 10, 1))
	})

	// Function with labeled switch and break to label - tests hasBreak for SwitchStmt with label
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:9:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		// L:
		//     switch 1 {
		//     default:
		//         for {
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 9, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			Switch().Val(1).Then().
			/**/ Case().Then(). // default
			/****/ For().None().Then().
			/******/ Break(l).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 9, 1))
	})

	// Function with labeled type switch and break to label - tests hasBreak for TypeSwitchStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:10:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		// L:
		//     switch x.(type) {
		//     default:
		//         for {
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 10, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		cb.NewVar(types.NewInterfaceType(nil, nil), "x")
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			TypeSwitch("t").VarVal("x").TypeAssertThen().
			/**/ TypeCase().Then(). // default
			/****/ For().None().Then().
			/******/ Break(l).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 10, 1))
	})

	// Function with labeled select and break to label - tests hasBreak for SelectStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:11:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		chType := types.NewChan(types.SendRecv, types.Typ[types.Int])
		// func foo() int {
		//     var ch chan int
		// L:
		//     select {
		//     default:
		//         for {
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 11, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		cb.NewVar(chType, "ch")
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			Select().
			/**/ CommDefaultThen().
			/****/ For().None().Then().
			/******/ Break(l).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 11, 1))
	})

	// Function with labeled for and break to label from nested for - tests hasBreak for ForStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:9:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		// L:
		//     for {
		//         for {
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 9, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			For().None().Then().
			/**/ For().None().Then().
			/****/ Break(l).
			/**/ End().
			End().
			End(source("}", 9, 1))
	})

	// Function with labeled for range and break to label - tests hasBreak for RangeStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:10:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     var s []int
		// L:
		//     for range s {
		//         for {
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 10, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		cb.NewVar(types.NewSlice(types.Typ[types.Int]), "s")
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			ForRange().VarVal("s").RangeAssignThen(token.NoPos).
			/**/ For().None().Then().
			/****/ Break(l).
			/**/ End().
			End().
			End(source("}", 10, 1))
	})

	// Test hasBreak for IfStmt with else branch
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:10:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     for {
		//         if true {
		//             panic("a")
		//         } else {
		//             break
		//         }
		//     }
		// }
		newFunc(pkg, 1, 1, 10, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			For().None().Then().
			/**/ If().Val(true).Then().
			/****/ Val(pkg.Builtin().Ref("panic")).Val("a").Call(1).EndStmt().
			/****/ Else().
			/****/ Break(nil).
			/**/ End().
			End().
			End(source("}", 10, 1))
	})

	// Test select with break inside case - tests hasBreak for CommClause via hasBreakList
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:9:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		chType := types.NewChan(types.SendRecv, types.Typ[types.Int])
		// func foo() int {
		//     var ch chan int
		//     select {
		//     case <-ch:
		//         break
		//     default:
		//         panic("x")
		//     }
		// }
		newFunc(pkg, 1, 1, 9, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			NewVar(chType, "ch").
			Select().
			/**/ CommCase().VarVal("ch").UnaryOp(token.ARROW).EndStmt().Then().
			/****/ Break(nil).
			/**/ End().
			/**/ CommDefaultThen().
			/****/ Val(pkg.Builtin().Ref("panic")).Val("x").Call(1).EndStmt().
			/**/ End().
			End().
			End(source("}", 9, 1))
	})

	// Test hasBreak for nested switch inside labeled for - tests hasBreak for SwitchStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:10:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		// L:
		//     for {
		//         switch 1 {
		//         default:
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 10, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			For().None().Then().
			/**/ Switch().Val(1).Then().
			/****/ Case().Then(). // default
			/******/ Break(l).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 10, 1))
	})

	// Test hasBreak for nested type switch inside labeled for - tests hasBreak for TypeSwitchStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:11:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     var x interface{}
		// L:
		//     for {
		//         switch x.(type) {
		//         default:
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 11, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		cb.NewVar(types.NewInterfaceType(nil, nil), "x")
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			For().None().Then().
			/**/ TypeSwitch("t").VarVal("x").TypeAssertThen().
			/****/ TypeCase().Then(). // default
			/******/ Break(l).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 11, 1))
	})

	// Test hasBreak for nested select inside labeled for - tests hasBreak for SelectStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:12:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		chType := types.NewChan(types.SendRecv, types.Typ[types.Int])
		// func foo() int {
		//     var ch chan int
		// L:
		//     for {
		//         select {
		//         default:
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 12, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		cb.NewVar(chType, "ch")
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			For().None().Then().
			/**/ Select().
			/****/ CommDefaultThen().
			/******/ Break(l).
			/****/ End().
			/**/ End().
			End().
			End(source("}", 12, 1))
	})

	// Test hasBreak for nested for range inside labeled for - tests hasBreak for RangeStmt
	pkg = newMainPackage()
	codeErrorTestEx(t, pkg, "./foo.gop:12:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     var s []int
		// L:
		//     for {
		//         for range s {
		//             break L
		//         }
		//     }
		// }
		cb := newFunc(pkg, 1, 1, 12, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg)
		cb.NewVar(types.NewSlice(types.Typ[types.Int]), "s")
		l := cb.NewLabel(token.NoPos, token.NoPos, "L")
		cb.Label(l).
			For().None().Then().
			/**/ ForRange().VarVal("s").RangeAssignThen(token.NoPos).
			/****/ Break(l).
			/**/ End().
			End().
			End(source("}", 12, 1))
	})
}

func TestReturnErrorNoMissingReturn(t *testing.T) {
	// Return with invalid argument, recover and call End - should not produce
	// "missing return" (return statement is added to AST before validation).
	//
	// func foo() int {
	//     return "hello"
	// }
	pkg := newMainPackage()
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	fn := newFunc(pkg, 1, 5, 3, 1, nil, "foo", nil, types.NewTuple(ret), false)
	fn.BodyStart(pkg)
	pkg.CB().Val("hello")
	func() {
		defer func() { recover() }()
		pkg.CB().Return(1)
	}()
	pkg.CB().ResetStmt()
	fn.End(pkg.CB(), nil)
}

func TestReturnInsufficientArgsNoMissingReturn(t *testing.T) {
	// Return with fewer arguments on stack than expected, should not produce
	// "missing return" (return statement is added to AST before checking args).
	//
	// This simulates the case where return argument compilation failed and
	// nothing was pushed onto the stack.
	//
	// func foo() int {
	//     return <invalid>
	// }
	pkg := newMainPackage()
	ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
	fn := newFunc(pkg, 1, 5, 3, 1, nil, "foo", nil, types.NewTuple(ret), false)
	fn.BodyStart(pkg)
	pkg.CB().Return(1)
	fn.End(pkg.CB(), nil)
}

func TestMissingReturnShadowedPanic(t *testing.T) {
	// When panic is shadowed, it should NOT be recognized as a terminating statement
	codeErrorTest(t, "./foo.gop:4:1: missing return", func(pkg *gogen.Package) {
		ret := newParam(pkg, token.NoPos, "", types.Typ[types.Int])
		// func foo() int {
		//     panic := func(s string) {}
		//     panic("err")
		// }
		newFunc(pkg, 1, 1, 4, 1, nil, "foo", nil, types.NewTuple(ret), false).BodyStart(pkg).
			DefineVarStart(token.NoPos, "panic").
			NewClosure(
				types.NewTuple(newParam(pkg, token.NoPos, "s", types.Typ[types.String])),
				nil,
				false,
			).BodyStart(pkg).End().
			EndInit(1).
			VarVal("panic").Val("err").Call(1).EndStmt().
			End(source("}", 4, 1))
	})
}

func TestErrRecv(t *testing.T) {
	tySlice := types.NewSlice(gogen.TyByte)
	codeErrorTest(t, "./foo.gop:1:9: invalid receiver type []byte (*types.Slice is not a defined type)", func(pkg *gogen.Package) {
		recv := newParam(pkg, position(1, 7), "p", tySlice)
		newFunc(pkg, 1, 5, 1, 9, recv, "foo", nil, nil, false).BodyStart(pkg).End()
	})
	codeErrorTest(t, "./foo.gop:2:9: invalid receiver type []byte (*types.Slice is not a defined type)", func(pkg *gogen.Package) {
		recv := newParam(pkg, position(2, 7), "p", types.NewPointer(tySlice))
		newFunc(pkg, 2, 6, 2, 9, recv, "foo", nil, nil, false).BodyStart(pkg).End()
	})
	codeErrorTest(t, "./foo.gop:3:10: invalid receiver type error (error is an interface type)", func(pkg *gogen.Package) {
		recv := newParam(pkg, position(3, 9), "p", gogen.TyError)
		newFunc(pkg, 3, 7, 3, 10, recv, "foo", nil, nil, false).BodyStart(pkg).End()
	})
	codeErrorTest(t, "./foo.gop:3:10: invalid receiver type recv (recv is a pointer type)", func(pkg *gogen.Package) {
		t := pkg.NewType("recv").InitType(pkg, types.NewPointer(gogen.TyByte))
		recv := newParam(pkg, position(3, 9), "p", t)
		newFunc(pkg, 3, 7, 3, 10, recv, "foo", nil, nil, false).BodyStart(pkg).End()
	})
}

func TestErrLabel(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:1: label foo already defined at ./foo.gop:1:1", func(pkg *gogen.Package) {
		cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
		l := cb.NewLabel(position(1, 1), position(1, 1), "foo")
		cb.NewLabel(position(2, 1), position(2, 1), "foo")
		cb.Goto(l)
		cb.End()
	})
	codeErrorTest(t, "./foo.gop:1:1: label foo defined and not used", func(pkg *gogen.Package) {
		cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
		cb.NewLabel(position(1, 1), position(1, 1), "foo")
		cb.End()
	})
	codeErrorTest(t, "./foo.gop:1:1: syntax error: non-declaration statement outside function body", func(pkg *gogen.Package) {
		pkg.CB().NewLabel(position(1, 1), position(1, 1), "foo")
	})
	/*	codeErrorTest(t, "./foo.gop:1:1: label foo is not defined", func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Goto("foo", source("goto foo", 1, 1)).
				End()
		})
	*/
}

func TestErrStructLit(t *testing.T) {
	codeErrorTest(t, `./foo.gop:1:7: too many values in struct{x int; y string}{...}`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			tyStruc := types.NewStruct(fields, nil)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source(`1`, 1, 1)).
				Val("1", source(`"1"`, 1, 5)).
				Val(1, source(`1`, 1, 7)).
				StructLit(tyStruc, 3, false).
				EndStmt().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:1: too few values in struct{x int; y string}{...}`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			tyStruc := types.NewStruct(fields, nil)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source(`1`, 1, 1)).
				StructLit(tyStruc, 1, false).
				EndStmt().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:5: cannot use 1 (type untyped int) as type string in value of field y`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			tyStruc := types.NewStruct(fields, nil)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).
				Val(1, source(`1`, 1, 5)).
				StructLit(tyStruc, 2, true).
				EndStmt().
				End()
		})
	codeErrorTest(t, `./foo.gop:1:1: cannot use "1" (type untyped string) as type int in value of field x`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			tyStruc := types.NewStruct(fields, nil)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("1", source(`"1"`, 1, 1)).
				Val(1, source(`1`, 1, 5)).
				StructLit(tyStruc, 2, false).
				EndStmt().
				End()
		})
}

func TestErrMapLit(t *testing.T) {
	codeErrorTest(t, "./foo.gop:2:6: cannot use 1+2 (type untyped int) as type string in map key",
		func(pkg *gogen.Package) {
			tyMap := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
			cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				DefineVarStart(0, "x")
			cb.ResetInit()
			cb.Val(1, source("1")).
				Val(2, source("2")).
				BinaryOp(token.ADD, source("1+2", 2, 6)).
				Val(3).
				MapLit(tyMap, 2).
				End()
		})
	codeErrorTest(t, `./foo.gop:1:5: cannot use "Hi" + "!" (type untyped string) as type int in map value`,
		func(pkg *gogen.Package) {
			tyMap := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("1").
				Val("Hi", source(`"Hi"`)).
				Val("!", source(`"!"`)).
				BinaryOp(token.ADD, source(`"Hi" + "!"`, 1, 5)).
				MapLit(tyMap, 2).
				EndStmt().
				End()
		})
}

func TestErrMapLit2(t *testing.T) {
	codeErrorTest(t, "-: MapLit: invalid arity, can't be odd - 1",
		func(pkg *gogen.Package) {
			tyMap := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("1").
				MapLit(tyMap, 1).
				EndStmt().
				End()
		})
	codeErrorTest(t, "-: type string isn't a map",
		func(pkg *gogen.Package) {
			tyMap := types.Typ[types.String]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("1").
				Val("Hi", source(`"Hi"`)).
				Val("!", source(`"!"`)).
				BinaryOp(token.ADD, source(`"Hi" + "!"`, 1, 5)).
				MapLit(tyMap, 2).
				EndStmt().
				End()
		})
}

func TestErrLitKeyValArity(t *testing.T) {
	codeErrorTest(t, "./foo.gop:1:5: SliceLit: invalid arity, can't be odd in keyVal mode - 1",
		func(pkg *gogen.Package) {
			tySlice := types.NewSlice(types.Typ[types.Int])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source("1", 1, 5)).
				SliceLitEx(tySlice, 1, true, source("[]int{1}", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: ArrayLit: invalid arity, can't be odd in keyVal mode - 1",
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.Int], 10)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source("1", 1, 5)).
				ArrayLitEx(tyArray, 1, true, source("[10]int{1}", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: StructLit: invalid arity, can't be odd in keyVal mode - 1",
		func(pkg *gogen.Package) {
			tyStruct := types.NewStruct([]*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
			}, nil)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source("1", 1, 5)).
				StructLit(tyStruct, 1, true, source("T{1}", 1, 5)).
				EndStmt().
				End()
		})
}

func TestErrMinMaxEllipsis(t *testing.T) {
	for _, tt := range []struct {
		name         string
		builtin      string
		constantArgs bool
	}{
		{name: "Min", builtin: "min"},
		{name: "Max", builtin: "max"},
		{name: "MinConstants", builtin: "min", constantArgs: true},
		{name: "MaxConstants", builtin: "max", constantArgs: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkg := newMainPackage()
			cb := pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg)
			builtin := pkg.Builtin().Ref(tt.builtin)
			args := "x, xs..."
			if tt.constantArgs {
				args = "1, 2..."
				cb.Val(builtin).Val(1).Val(2)
			} else {
				cb.NewVar(types.Typ[types.Int], "x").
					NewVar(types.NewSlice(types.Typ[types.Int]), "xs").
					Val(builtin).VarVal("x").VarVal("xs")
			}
			src := source(tt.builtin+"("+args+")", 2, 10)
			err := cb.CallWithEx(2, 1, gogen.InstrFlagEllipsis, src)
			codeErr, ok := err.(*gogen.CodeError)
			if !ok {
				t.Fatalf("CallWithEx error = %v (%T), want *gogen.CodeError", err, err)
			}
			if want := "invalid use of ... with built-in " + tt.builtin; codeErr.Msg != want {
				t.Errorf("error message = %q, want %q", codeErr.Msg, want)
			}
			if codeErr.Pos != src.Pos() || codeErr.End != src.End() {
				t.Errorf("error range = [%d, %d), want [%d, %d)", codeErr.Pos, codeErr.End, src.Pos(), src.End())
			}
		})
	}
}

func TestErrMinMaxConstantArgs(t *testing.T) {
	for _, tt := range []struct {
		name, expression, diagnostic string
	}{
		{"MixedString", `min(string(65), "B", 1)`, "mismatched types string and untyped int"},
		{"MixedTypedNumbers", "max(int8(1), int8(2), uint8(3))", "mismatched types int8 and uint8"},
		{"OverflowingTail", "min(int8(1), int8(2), 256)", "cannot convert constant 256 to type int8"},
		{"OverflowingHead", "min(256, 1, uint8(2))", "cannot convert constant 256 to type uint8"},
		{"NonOrderable", "min(float32(1), 0i)", "cannot be ordered"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			expr, err := parser.ParseExpr(tt.expression)
			if err != nil {
				t.Fatal(err)
			}
			call, ok := expr.(*ast.CallExpr)
			if !ok {
				t.Fatalf("want a call expression, got %T", expr)
			}
			pkg := newMainPackage()
			src := source(tt.expression, 2, 5)
			defer checkConstantCodeError(t, src, tt.diagnostic)
			cb := pkg.NewConstStart(pkg.Types.Scope(), token.NoPos, nil, "value")
			emitConstExpr(t, pkg, call.Fun)
			for _, arg := range call.Args {
				emitConstExpr(t, pkg, arg)
			}
			cb.CallWith(len(call.Args), 0, 0, src).EndInit(1)
		})
	}
}

func TestErrMakeLenCap(t *testing.T) {
	tyStruct := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "x", types.Typ[types.Int], false),
	}, nil)
	codeErrorTest(t, "./foo.gop:2:10: invalid argument: cannot call len() on struct{x int}",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(tyStruct, "a").
				Val(pkg.Builtin().Ref("len")).
				VarVal("a").
				CallWith(1, 0, 0, source("len(a)", 2, 10)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:2:10: invalid argument: cannot call cap() on struct{x int}",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(tyStruct, "a").
				Val(pkg.Builtin().Ref("cap")).
				VarVal("a").
				CallWith(1, 0, 0, source("cap(a)", 2, 10)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: invalid argument: cannot make int: type must be slice, map, or channel",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(pkg.Builtin().Ref("make")).
				Typ(types.Typ[types.Int], source("int", 1, 5)).
				CallWith(1, 0, 0, source("make(int)", 1, 5)).
				EndStmt().
				End()
		})
}

func TestErrArrayLit(t *testing.T) {
	codeErrorTest(t, "./foo.gop:1:5: cannot use 32 (type untyped int) as type string in array literal",
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.String], 10)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source("1")).
				Val(32, source("32", 1, 5)).
				ArrayLit(tyArray, 2, true).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: cannot use 1+2 (type untyped int) as type string in array literal",
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.String], 10)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source("1")).
				Val(2, source("2")).
				BinaryOp(token.ADD, source("1+2", 1, 5)).
				ArrayLit(tyArray, 1).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:2:10: array index 1 out of bounds [0:1]`,
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.String], 1)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("Hi", source(`"Hi"`, 1, 5)).
				Val("!", source(`"!"`, 2, 10)).
				ArrayLit(tyArray, 2, false).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: array index 12 (value 12) out of bounds [0:10]`,
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.String], 10)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(12, source(`12`, 1, 5)).
				Val("!", source(`"!"`)).
				ArrayLit(tyArray, 2, true).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:2:10: array index 10 out of bounds [0:10]`,
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.String], 10)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(9, source(`9`, 1, 5)).
				Val("!", source(`"!"`)).
				None().
				Val("!!", source(`"!!"`, 2, 10)).
				ArrayLit(tyArray, 4, true).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: cannot use "Hi" + "!" as index which must be non-negative integer constant`,
		func(pkg *gogen.Package) {
			tyArray := types.NewArray(types.Typ[types.String], 100)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("Hi", source(`"Hi"`)).
				Val("!", source(`"!"`)).
				BinaryOp(token.ADD, source(`"Hi" + "!"`, 1, 5)).
				Val("Hi", source(`"Hi"`)).
				ArrayLit(tyArray, 2, true).
				EndStmt().
				End()
		})
}

func TestErrSliceLit(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: cannot use "10" as index which must be non-negative integer constant`,
		func(pkg *gogen.Package) {
			tySlice := types.NewSlice(types.Typ[types.String])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val("10", source(`"10"`, 1, 5)).
				Val("Hi", source(`"Hi"`)).
				SliceLit(tySlice, 2, true).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: cannot use 32 (type untyped int) as type string in slice literal",
		func(pkg *gogen.Package) {
			tySlice := types.NewSlice(types.Typ[types.String])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(10, source("10")).
				Val(32, source("32", 1, 5)).
				SliceLit(tySlice, 2, true).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: cannot use 1+2 (type untyped int) as type string in slice literal",
		func(pkg *gogen.Package) {
			tySlice := types.NewSlice(types.Typ[types.String])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1, source("1")).
				Val(2, source("2")).
				BinaryOp(token.ADD, source("1+2", 1, 5)).
				SliceLit(tySlice, 1).
				EndStmt().
				End()
		})
}

func TestErrSlice(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: cannot slice true (type untyped bool)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(types.Universe.Lookup("true"), source("true", 1, 5)).
				Val(1).
				Val(3).
				Val(5).
				Slice(true, source("true[1:3:5]", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:1: cannot slice x (type *byte)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.NewPointer(gogen.TyByte), "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 1)).
				Val(1).
				Val(3).
				Val(5).
				Slice(true, source("x[1:3:5]", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: invalid operation x[1:3:5] (3-index slice of string)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x")).
				Val(1).
				Val(3).
				Val(5).
				Slice(true, source("x[1:3:5]", 1, 5)).
				EndStmt().
				End()
		})

	for _, tt := range []struct {
		name  string
		alias bool
	}{
		{"DefinedString", false},
		{"AliasString", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			codeErrorTest(t,
				"./foo.gop:1:5: invalid operation x[1:3:5] (3-index slice of string)",
				func(pkg *gogen.Package) {
					var typ types.Type = pkg.NewType("Text").InitType(pkg, types.Typ[types.String])
					if tt.alias {
						typ = aliasType(pkg, "Alias", typ)
					}
					pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
						NewVar(typ, "x").Val(ctxRef(pkg, "x")).Val(1).Val(3).Val(5).
						Slice(true, source("x[1:3:5]", 1, 5)).EndStmt().End()
				})
		})
	}
}

func TestErrIndex(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: invalid operation: true[1] (type untyped bool does not support indexing)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(types.Universe.Lookup("true"), source("true", 1, 5)).
				Val(1).
				Index(1, 2, source("true[1]", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: assignment mismatch: 2 variables but 1 values`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x")).
				Val(1).
				Index(1, 2, source("x[1]", 1, 5)).
				EndStmt().
				End()
		})
}

func TestErrIndexRef(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: cannot assign to x[1] (strings are immutable)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x")).
				Val(1).
				IndexRef(1, source("x[1]", 1, 5)).
				EndStmt().
				End()
		})
}

func TestErrStar(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: invalid indirect of x (type string)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				ElemRef(source("*x", 1, 4)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: invalid indirect of x (type string)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				Elem(source("*x", 1, 4)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: invalid indirect of x (type string)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				Star(source("*x", 1, 4)).
				EndStmt().
				End()
		})
}

func TestErrMember(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: T.x undefined (type T has no method x)`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			pkg.NewType("T").InitType(pkg, types.NewStruct(fields, nil))
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(ctxRef(pkg, "T")).
				Debug(func(cb *gogen.CodeBuilder) {
					_, err := cb.Member("x", 0, gogen.MemberFlagVal, source("T.x", 1, 5))
					if err != nil {
						panic(err)
					}
				}).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:7: x.y undefined (type string has no field or method y)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				Debug(func(cb *gogen.CodeBuilder) {
					_, err := cb.Member("y", 0, gogen.MemberFlagVal, source("x.y", 1, 7))
					if err != nil {
						panic(err)
					}
				}).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: x.y undefined (type string has no field or method y)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				Debug(func(cb *gogen.CodeBuilder) {
					_, err := cb.Member("y", 0, gogen.MemberFlagVal, source("x.y", 1, 5))
					if err != nil {
						panic(err)
					}
				}).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: x.y undefined (type map[int]int has no field or method y)`,
		func(pkg *gogen.Package) {
			typ := types.NewMap(types.Typ[types.Int], types.Typ[types.Int])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				Debug(func(cb *gogen.CodeBuilder) {
					_, err := cb.Member("y", 0, gogen.MemberFlagVal, source("x.y", 1, 5))
					if err != nil {
						panic(err)
					}
				}).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: x.y undefined (type map[int]int has no field or method y)`,
		func(pkg *gogen.Package) {
			typ := types.NewMap(types.Typ[types.Int], types.Typ[types.Int])
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				Debug(func(cb *gogen.CodeBuilder) {
					_, err := cb.Member("y", 0, gogen.MemberFlagRef, source("x.y", 1, 5))
					if err != nil {
						panic(err)
					}
				}).
				EndStmt().
				End()
		})
}

func TestErrMemberRef(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:7: x.y undefined (type string has no field or method y)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.String], "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				MemberRef("y", source("x.y", 1, 7)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:7: x.y undefined (type aaa has no field or method y)`,
		func(pkg *gogen.Package) {
			t := pkg.NewType("aaa").InitType(pkg, gogen.TyByte)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(t, "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				MemberRef("y", source("x.y", 1, 7)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:7: x.z undefined (type struct{x int; y string} has no field or method z)`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			t := types.NewStruct(fields, nil)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(t, "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				MemberRef("z", source("x.z", 1, 7)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:7: x.z undefined (type aaa has no field or method z)`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			tyStruc := types.NewStruct(fields, nil)
			t := pkg.NewType("aaa").InitType(pkg, tyStruc)
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(t, "x").
				Val(ctxRef(pkg, "x"), source("x", 1, 5)).
				MemberRef("z", source("x.z", 1, 7)).
				EndStmt().
				End()
		})
}

func TestErrStaticMember(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:5: int.name undefined (type int has no method name)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Typ(types.Typ[types.Int]).MemberVal("name", 0, source("int.name", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:5: T.name is not a variable`,
		func(pkg *gogen.Package) {
			scope := pkg.Types.Scope()
			typ := pkg.NewType("T").InitType(pkg, types.Typ[types.Int])
			pkg.NewConstStart(scope, token.NoPos, nil, "XGos_T_name").
				Val("xgo").EndInit(1)
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", scope.Lookup("XGos_T_name"))
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Typ(typ).MemberRef("name", source("T.name", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:7: v.name undefined (type T has no field or method name)`,
		func(pkg *gogen.Package) {
			scope := pkg.Types.Scope()
			typ := pkg.NewType("T").InitType(pkg, types.Typ[types.Int])
			pkg.NewConstStart(scope, token.NoPos, nil, "XGos_T_name").
				Val("xgo").EndInit(1)
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", scope.Lookup("XGos_T_name"))
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "v").
				VarVal("v").MemberVal("name", 0, source("v.name", 1, 7)).
				EndStmt().
				End()
		})
	fooPkg := types.NewPackage("foo", "foo")
	typ := types.NewNamed(types.NewTypeName(token.NoPos, fooPkg, "T", nil), types.Typ[types.Int], nil)
	gogen.NewStaticMember(typ, token.NoPos, fooPkg, "name",
		types.NewVar(token.NoPos, fooPkg, "xgos_T_name", types.Typ[types.String]))
	codeErrorTest(t,
		`./foo.gop:1:5: T.name undefined (type foo.T has no method name)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Typ(typ).MemberVal("name", 0, source("T.name", 1, 5)).
				EndStmt().
				End()
		})
}

func TestErrStaticMemberConflict(t *testing.T) {
	newType := func() (*gogen.Package, *types.Named) {
		pkg := newMainPackage()
		return pkg, pkg.NewType("T").InitType(pkg, types.Typ[types.Int])
	}
	newMethod := func(pkg *gogen.Package, name string) *types.Func {
		return types.NewFunc(token.NoPos, pkg.Types, name,
			types.NewSignatureType(nil, nil, nil, nil, nil, false))
	}
	newValue := func(pkg *gogen.Package, name string) *types.Var {
		return types.NewVar(token.NoPos, pkg.Types, name, types.Typ[types.String])
	}

	pkg, typ := newType()
	gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newMethod(pkg, "XGos_T_name"))
	panicErrorTest(t, "method then value",
		fmt.Sprintf("NewStaticMember: %v.%s conflicts with existing static method\n", typ, "name"),
		func() {
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newValue(pkg, "XGos_T_name"))
		})

	pkg, typ = newType()
	gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newValue(pkg, "XGos_T_name"))
	panicErrorTest(t, "value then method",
		fmt.Sprintf("NewStaticMember: %v.%s conflicts with existing static value member\n", typ, "name"),
		func() {
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newMethod(pkg, "XGos_T_name"))
		})

	pkg, typ = newType()
	gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newValue(pkg, "XGos_T_name"))
	panicErrorTest(t, "duplicate value",
		fmt.Sprintf("NewStaticMember: %v.%s redeclared as static value member\n", typ, "name"),
		func() {
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newValue(pkg, "XGos_T_name2"))
		})

	pkg, typ = newType()
	gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newMethod(pkg, "XGos_T_name"))
	panicErrorTest(t, "duplicate method",
		fmt.Sprintf("NewStaticMember: %v.%s redeclared as static method\n", typ, "name"),
		func() {
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newMethod(pkg, "XGos_T_name2"))
		})

	pkg, typ = newType()
	recv := newParam(pkg, token.NoPos, "t", typ)
	pkg.NewFunc(recv, "name", nil, nil, false).BodyStart(pkg).End()
	panicErrorTest(t, "method then static member",
		fmt.Sprintf("NewStaticMember: %v.%s conflicts with existing method\n", typ, "name"),
		func() {
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newValue(pkg, "XGos_T_name"))
		})
	codeErrorTest(t,
		"./foo.gop:1:5: method name conflicts with existing static value member",
		func(pkg *gogen.Package) {
			typ := pkg.NewType("T").InitType(pkg, types.Typ[types.Int])
			gogen.NewStaticMember(typ, token.NoPos, pkg.Types, "name", newValue(pkg, "XGos_T_name"))
			recv := newParam(pkg, token.NoPos, "t", typ)
			newFunc(pkg, 1, 5, 1, 10, recv, "name", nil, nil, false).BodyStart(pkg).End()
		})
}

func TestErrUnsafe(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:6:15: missing argument to function call: unsafe.Sizeof()`,
		func(pkg *gogen.Package) {
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(builtin.Ref("Sizeof")).CallWith(0, 0, 0, source("unsafe.Sizeof()", 6, 2)).EndStmt().
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:6:15: too many arguments to function call: unsafe.Sizeof(1, 2)`,
		func(pkg *gogen.Package) {
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(builtin.Ref("Sizeof")).Val(1).Val(2).CallWith(2, 0, 0, source("unsafe.Sizeof(1, 2)", 6, 2)).EndStmt().
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:6:17: invalid expression unsafe.Offsetof(1)`,
		func(pkg *gogen.Package) {
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(builtin.Ref("Offsetof")).Val(1).CallWith(1, 0, 0, source("unsafe.Offsetof(1)", 6, 2)).EndStmt().
				EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:14:17: invalid expression unsafe.Offsetof(a.Bar): argument is a method value`,
		func(pkg *gogen.Package) {
			fields := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
			}
			typ := types.NewStruct(fields, nil)
			foo := pkg.NewType("foo").InitType(pkg, typ)
			recv := newParam(pkg, token.NoPos, "a", foo)
			pkg.NewFunc(recv, "Bar", nil, nil, false).BodyStart(pkg).End()
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(foo, "a").
				Val(builtin.Ref("Offsetof")).VarVal("a").MemberVal("Bar", 0).CallWith(1, 0, 0, source("unsafe.Offsetof(a.Bar)", 14, 2)).EndStmt().
				EndStmt().
				End()
		})
	codeErrorTest(t, `./foo.gop:17:26: invalid expression unsafe.Offsetof(t.M.m): selector implies indirection of embedded t.M`,
		func(pkg *gogen.Package) {
			builtin := pkg.Unsafe()
			fieldsM := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "m", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "n", types.Typ[types.String], false),
			}
			typM := types.NewStruct(fieldsM, nil)
			tyM := pkg.NewType("M").InitType(pkg, typM)
			fieldsT := []*types.Var{
				types.NewField(token.NoPos, pkg.Types, "x", types.Typ[types.Int], false),
				types.NewField(token.NoPos, pkg.Types, "y", types.Typ[types.String], false),
				types.NewField(token.NoPos, pkg.Types, "", types.NewPointer(tyM), true),
			}
			typT := types.NewStruct(fieldsT, nil)
			tyT := pkg.NewType("T").InitType(pkg, typT)
			pkg.CB().NewVar(tyT, "t")
			pkg.CB().NewConstStart(nil, "c").
				Val(builtin.Ref("Offsetof")).Val(ctxRef(pkg, "t"), source("t", 17, 27)).MemberVal("m", 0).CallWith(1, 0, 0, source("unsafe.Offsetof(t.m)", 17, 11)).EndInit(1)
		})
	codeErrorTest(t,
		`./foo.gop:7:12: cannot use a (type int) as type unsafe.Pointer in argument to unsafe.Add`,
		func(pkg *gogen.Package) {
			tyInt := types.Typ[types.Int]
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(tyInt, "a").
				Val(builtin.Ref("Add")).Val(ctxRef(pkg, "a"), source("a", 7, 14)).Val(10).CallWith(2, 0, 0, source("unsafe.Add(a, 10)", 7, 2)).EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:7:12: cannot use "hello" (type untyped string) as type int`,
		func(pkg *gogen.Package) {
			tyUP := types.Typ[types.UnsafePointer]
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(tyUP, "a").
				Val(builtin.Ref("Add")).Val(ctxRef(pkg, "a"), source("a", 7, 14)).Val("hello", source(`"hello"`, 7, 16)).CallWith(2, 0, 0, source("unsafe.Add(a, 10)", 7, 2)).EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:7:14: first argument to unsafe.Slice must be pointer; have int`,
		func(pkg *gogen.Package) {
			tyInt := types.Typ[types.Int]
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(tyInt, "a").
				Val(builtin.Ref("Slice")).VarVal("a").Val(10).CallWith(2, 0, 0, source(`unsafe.Slice(a, 10)`, 7, 2)).EndStmt().
				End()
		})
	codeErrorTest(t,
		`./foo.gop:7:14: non-integer len argument in unsafe.Slice - untyped string`,
		func(pkg *gogen.Package) {
			tyInt := types.Typ[types.Int]
			builtin := pkg.Unsafe()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVarStart(nil, "ar").
				Val(1).Val(2).Val(3).ArrayLit(types.NewArray(tyInt, 3), 3).EndInit(1).
				Val(builtin.Ref("Slice")).Val(ctxRef(pkg, "ar")).Val(0).Index(1, 0).UnaryOp(token.AND).Val("hello").CallWith(2, 0, 0, source(`unsafe.Slice(&a[0],"hello")`, 7, 2)).EndStmt().
				End()
		})
}

func TestImportPkgError(t *testing.T) {
	where := "GOROOT"
	ver := runtime.Version()[:6]
	if ver >= "go1.21" {
		where = "std"
	}
	codeErrorTest(t,
		fmt.Sprintf(`./foo.gop:1:7: package bar2 is not in `+where+` (%v)
`, filepath.Join(runtime.GOROOT(), "src", "bar2")),
		func(pkg *gogen.Package) {
			spec := &ast.ImportSpec{
				Path: &ast.BasicLit{ValuePos: position(1, 7), Kind: token.STRING, Value: strconv.Quote("bar")},
			}
			pkg.Import("bar2", spec)
		})
}

func TestDivisionByZero(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).Val(0, source("0", 1, 3)).BinaryOp(token.QUO).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1.1).Val(0.0, source("0.0", 1, 3)).BinaryOp(token.QUO).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(&ast.BasicLit{Kind: token.IMAG, Value: "1i"}).Val(&ast.BasicLit{Kind: token.IMAG, Value: "0i"}, source("0i", 1, 3)).BinaryOp(token.QUO).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			typ := types.Typ[types.Int]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "a").
				VarVal("a").Val(0, source("0", 1, 3)).BinaryOp(token.QUO).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			typ := types.Typ[types.Int]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "a").
				VarVal("a").Val(0.0, source("0.0", 1, 3)).BinaryOp(token.QUO).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			typ := types.Typ[types.Int]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "a").
				VarVal("a").Val(&ast.BasicLit{Kind: token.IMAG, Value: "0i"}, source("0i", 1, 3)).BinaryOp(token.QUO).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			typ := types.Typ[types.Int]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "a").
				VarRef(ctxRef(pkg, "a")).Val(0, source("0", 1, 3)).AssignOp(token.QUO_ASSIGN).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			typ := types.Typ[types.Int]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "a").
				VarRef(ctxRef(pkg, "a")).Val(0.0, source("0.0", 1, 3)).AssignOp(token.QUO_ASSIGN).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:1:3: invalid operation: division by zero`,
		func(pkg *gogen.Package) {
			typ := types.Typ[types.Int]
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(typ, "a").
				VarRef(ctxRef(pkg, "a")).Val(&ast.BasicLit{Kind: token.IMAG, Value: "0i"}, source("0i", 1, 3)).AssignOp(token.QUO_ASSIGN).
				End()
		})
}

func TestErrUsedNoValue(t *testing.T) {
	codeErrorTest(t,
		`./foo.gop:3:10: foo() (no value) used as value`,
		func(pkg *gogen.Package) {
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, nil, false).BodyStart(pkg).
				End()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVarStart(types.Typ[types.Int], "a").
				Val(ctxRef(pkg, "foo")).CallWith(0, 0, 0, source("foo()", 3, 10)).EndInit(1).
				End()
		})
	codeErrorTest(t,
		`./foo.gop:3:10: foo() (no value) used as value`,
		func(pkg *gogen.Package) {
			newFunc(pkg, 1, 5, 1, 7, nil, "foo", nil, nil, false).BodyStart(pkg).
				End()
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(types.Typ[types.Int], "a").
				VarRef(ctxRef(pkg, "a")).Val(ctxRef(pkg, "foo")).CallWith(0, 0, 0, source("foo()", 3, 10)).Assign(1, 1).
				End()
		})
}

func TestErrFieldAccess(t *testing.T) {
	const src = `package foo

type M struct {
	x int
	y int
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

	codeErrorTestEx(t, pkg, `./foo.gop:3:10: m.x undefined (type foo.M has no field or method x)`,
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				NewVar(tyM, "m").
				VarVal("println").VarVal("m").
				MemberVal("x", 0, source("m.x", 3, 10)).Call(1).EndStmt().
				End()
		})
}

func TestErrorLit(t *testing.T) {
	codeErrorTest(t, "./foo.gop:1:5: type int isn't a map",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).Val(2).
				MapLit(types.Typ[types.Int], 2, source("int{1:2}", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: type int isn't a array",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).Val(2).
				ArrayLitEx(types.Typ[types.Int], 2, true, source("int{1,2}", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: type int isn't a slice",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).Val(2).
				SliceLitEx(types.Typ[types.Int], 2, true, source("int{1,2}", 1, 5)).
				EndStmt().
				End()
		})
	codeErrorTest(t, "./foo.gop:1:5: type int isn't a struct",
		func(pkg *gogen.Package) {
			pkg.NewFunc(nil, "main", nil, nil, false).BodyStart(pkg).
				Val(1).Val(2).
				StructLit(types.Typ[types.Int], 2, false, source("int{1,2}", 1, 5)).
				EndStmt().
				End()
		})
}
