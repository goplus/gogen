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

package gogen

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"log"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"unicode"

	"github.com/goplus/gogen/internal"
	"github.com/goplus/gogen/internal/target/util"
	"github.com/goplus/gogen/target"
)

var (
	errTemplateRecvMethodCallUnexpected = errors.New("matchFuncCall (TemplateRecvMethod) unexpected")
)

// ----------------------------------------------------------------------------

var (
	underscore = &ast.Ident{Name: "_"}
)

var (
	identTrue  = ident("true")
	identFalse = ident("false")
	identNil   = ident("nil")
)

func ident(name string) *target.Ident {
	return &target.Ident{Name: name}
}

func boolean(v bool) *target.Ident {
	if v {
		return identTrue
	}
	return identFalse
}

func stringLit(val string) *target.BasicLit {
	return &target.BasicLit{Kind: token.STRING, Value: strconv.Quote(val)}
}

func astStringLit(val string) *ast.BasicLit {
	return &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(val)}
}

func toRecv(pkg *Package, recv *types.Var) *ast.FieldList {
	var names []*ast.Ident
	if name := recv.Name(); name != "" {
		names = []*ast.Ident{{Name: name}}
	}
	fld := &ast.Field{Names: names, Type: toRecvType(pkg, recv.Type())}
	return &ast.FieldList{List: []*ast.Field{fld}}
}

// -----------------------------------------------------------------------------
// function type

func toFieldList(pkg *Package, t *types.Tuple) []*ast.Field {
	if t == nil {
		return nil
	}
	n := t.Len()
	flds := make([]*ast.Field, n)
	for i := 0; i < n; i++ {
		item := t.At(i)
		var names []*ast.Ident
		if name := item.Name(); name != "" {
			if pkg.isParamOptional(item) {
				name = xgoOptionalPrefix + name
			}
			names = []*ast.Ident{{Name: name}}
		}
		typ := toType(pkg, item.Type())
		flds[i] = &ast.Field{Names: names, Type: typ}
	}
	return flds
}

func toFields(pkg *Package, t *types.Struct) []*ast.Field {
	n := t.NumFields()
	flds := make([]*ast.Field, n)
	for i := 0; i < n; i++ {
		item := t.Field(i)
		var names []*ast.Ident
		if !item.Embedded() {
			names = []*ast.Ident{{Name: item.Name()}}
		}
		typ := toType(pkg, item.Type())
		fld := &ast.Field{Names: names, Type: typ}
		if tag := t.Tag(i); tag != "" {
			fld.Tag = toTag(tag)
		}
		flds[i] = fld
	}
	return flds
}

func toTag(tag string) *ast.BasicLit {
	var s string
	if strings.ContainsAny(tag, "`\r\n") {
		s = strconv.Quote(tag)
	} else {
		s = "`" + tag + "`"
	}
	return &ast.BasicLit{Kind: token.STRING, Value: s}
}

func toVariadic(fld *ast.Field) {
	t, ok := fld.Type.(*ast.ArrayType)
	if !ok || t.Len != nil {
		panic("TODO: not a slice type")
	}
	fld.Type = &ast.Ellipsis{Elt: t.Elt}
}

// -----------------------------------------------------------------------------

// embedName returns the name of the embedded type.
func embedName(typ types.Type) string {
	if t, ok := typ.(*types.Pointer); ok {
		typ = t.Elem()
	}
	switch t := typ.(type) {
	case *types.Basic:
		return t.Name()
	case *types.Named:
		return t.Obj().Name()
	case *types.Alias:
		return t.Obj().Name()
	}
	return ""
}

func toType(pkg *Package, typ types.Type) ast.Expr {
	switch t := typ.(type) {
	case *types.Basic: // bool, int, etc
		return toBasicType(pkg, t)
	case *types.Pointer:
		return &ast.StarExpr{X: toType(pkg, t.Elem())}
	case *types.Named:
		return toNamedType(pkg, t)
	case *types.Interface:
		return toInterface(pkg, t)
	case *types.Slice:
		return toSliceType(pkg, t)
	case *types.Array:
		return toArrayType(pkg, t)
	case *types.Map:
		return toMapType(pkg, t)
	case *types.Struct:
		return toStructType(pkg, t)
	case *types.Chan:
		return toChanType(pkg, t)
	case *types.Signature:
		return toFuncType(pkg, t)
	case *TypeParam:
		return toObjectTypeExpr(pkg, t.Obj())
	case *Union:
		return toUnionType(pkg, t)
	case *types.Alias:
		return toAliasType(pkg, t)
	}
	log.Panicln("TODO: toType -", reflect.TypeOf(typ))
	return nil
}

func toBasicType(pkg *Package, t *types.Basic) ast.Expr {
	if t.Kind() == types.UnsafePointer {
		return toObjectTypeExpr(pkg, unsafeRef("Pointer"))
	}
	if (t.Info() & types.IsUntyped) != 0 {
		panic("unexpected: untyped type")
	}
	return &ast.Ident{Name: t.Name()}
}

func isUntyped(pkg *Package, typ types.Type) bool {
	switch t := typ.(type) {
	case *types.Basic:
		return (t.Info() & types.IsUntyped) != 0
	case *types.Named:
		switch t {
		case pkg.utBigInt, pkg.utBigRat, pkg.utBigFlt:
			return true
		}
	}
	return false
}

func toChanType(pkg *Package, t *types.Chan) ast.Expr {
	return &ast.ChanType{Value: toType(pkg, t.Elem()), Dir: chanDirs[t.Dir()]}
}

var (
	chanDirs = [...]ast.ChanDir{
		types.SendRecv: ast.SEND | ast.RECV,
		types.SendOnly: ast.SEND,
		types.RecvOnly: ast.RECV,
	}
)

func toStructType(pkg *Package, t *types.Struct) ast.Expr {
	list := toFields(pkg, t)
	return &ast.StructType{Fields: &ast.FieldList{List: list}}
}

func toArrayType(pkg *Package, t *types.Array) ast.Expr {
	var len ast.Expr
	if n := t.Len(); n < 0 {
		len = &ast.Ellipsis{}
	} else {
		len = &ast.BasicLit{Kind: token.INT, Value: strconv.FormatInt(t.Len(), 10)}
	}
	return &ast.ArrayType{Len: len, Elt: toType(pkg, t.Elem())}
}

func toSliceType(pkg *Package, t *types.Slice) ast.Expr {
	return &ast.ArrayType{Elt: toType(pkg, t.Elem())}
}

func toMapType(pkg *Package, t *types.Map) ast.Expr {
	return &ast.MapType{Key: toType(pkg, t.Key()), Value: toType(pkg, t.Elem())}
}

func toInterface(pkg *Package, t *types.Interface) ast.Expr {
	if t == TyAny {
		return ast.NewIdent("any")
	} else if interfaceIsImplicit(t) && t.NumEmbeddeds() == 1 {
		return toType(pkg, t.EmbeddedType(0))
	}
	var flds []*ast.Field
	for i, n := 0, t.NumEmbeddeds(); i < n; i++ {
		typ := toType(pkg, t.EmbeddedType(i))
		fld := &ast.Field{Type: typ}
		flds = append(flds, fld)
	}
	for i, n := 0, t.NumExplicitMethods(); i < n; i++ {
		fn := t.ExplicitMethod(i)
		name := &ast.Ident{Name: fn.Name()}
		typ := toFuncType(pkg, fn.Type().(*types.Signature))
		fld := &ast.Field{Names: []*ast.Ident{name}, Type: typ}
		flds = append(flds, fld)
	}
	return &ast.InterfaceType{Methods: &ast.FieldList{List: flds}}
}

// -----------------------------------------------------------------------------
// expression

func toExpr(pkg *Package, val any, src ast.Node) *internal.Elem {
	if val == nil {
		return &internal.Elem{
			Val:  identNil,
			Type: types.Typ[types.UntypedNil],
			Src:  src,
		}
	}
	switch v := val.(type) {
	case *ast.BasicLit:
		return util.ElemFromBasicLit(v, src)
	case *types.TypeName:
		switch typ := v.Type(); typ.(type) {
		case *TyInstruction: // instruction as a type
			return toObject(pkg, v, src)
		default:
			if debugInstr {
				log.Printf("Val %v => Typ %v", v, typ)
			}
			return &internal.Elem{
				Val: util.FakeExprOf(toType(pkg, typ)), Type: NewTypeType(typ), Src: src,
			}
		}
	case *types.Builtin:
		name := v.Name()
		o := pkg.builtin.TryRef(name)
		if o == nil {
			o = pkg.unsafe_.Ref(name)
		}
		return toObject(pkg, o, src)
	case types.Object:
		if v == iotaObj {
			v := pkg.cb.iotav
			return &internal.Elem{
				Val:  newIotaExpr(v),
				Type: types.Typ[types.UntypedInt],
				CVal: constant.MakeInt64(int64(v)),
				Src:  src,
			}
		}
		return toObject(pkg, v, src)
	case *Element:
		return v
	case int:
		return &internal.Elem{
			Val:  util.IntLit(int64(v)),
			Type: types.Typ[types.UntypedInt],
			CVal: constant.MakeInt64(int64(v)),
			Src:  src,
		}
	case int64:
		return &internal.Elem{
			Val:  util.IntLit(v),
			Type: types.Typ[types.UntypedInt],
			CVal: constant.MakeInt64(v),
			Src:  src,
		}
	case string:
		return &internal.Elem{
			Val:  util.StringLit(v),
			Type: types.Typ[types.UntypedString],
			CVal: constant.MakeString(v),
			Src:  src,
		}
	case bool:
		return &internal.Elem{
			Val:  boolean(v),
			Type: types.Typ[types.UntypedBool],
			CVal: constant.MakeBool(v),
			Src:  src,
		}
	case rune:
		return &internal.Elem{
			Val:  util.RuneLit(v),
			Type: types.Typ[types.UntypedRune],
			CVal: constant.MakeInt64(int64(v)),
			Src:  src,
		}
	case float64:
		return &internal.Elem{
			Val:  util.FloatLit(v),
			Type: types.Typ[types.UntypedFloat],
			CVal: constant.MakeFloat64(v),
			Src:  src,
		}
	case *big.Int:
		return &internal.Elem{
			Val:  util.BigIntLit(v),
			Type: types.Typ[types.UntypedInt],
			CVal: constant.Make(v),
			Src:  src,
		}
	}
	panic("unexpected: unsupport value type")
}

var (
	iotaObj types.Object
)

func chgObject(pkg *Package, v types.Object, old *internal.Elem) *internal.Elem {
	ret := toObject(pkg, v, old.Src)
	if denoted := getDenoted(old.Val); denoted != nil {
		switch denoted.Data.(type) {
		case *builtinFn, *types.Builtin:
			// Builtin metadata belongs to the original object.
		default:
			setDenoted(ret.Val, denoted)
		}
	}
	return ret
}

func toObject(pkg *Package, v types.Object, src ast.Node) *internal.Elem {
	var cval constant.Value
	if cv, ok := v.(*types.Const); ok {
		cval = cv.Val()
	}
	return &internal.Elem{
		Val: toObjectExpr(pkg, v), Type: v.Type(), CVal: cval, Src: src,
	}
}

func toObjectExpr(pkg *Package, v types.Object) target.Expr {
	atPkg, name := v.Pkg(), v.Name()
	if atPkg == nil || atPkg == pkg.Types { // at universe or at this package
		if param, ok := v.(*types.Var); ok && pkg.isParamOptional(param) {
			name = xgoOptionalPrefix + name
		}
		return ident(name)
	}
	if atPkg == pkg.builtin.Types { // at builtin package
		if strings.HasPrefix(name, xgoPrefix) {
			opName := name[len(xgoPrefix):]
			if op, ok := nameToOps[opName]; ok {
				switch op.Arity {
				case 2:
					return &target.BinaryExpr{Op: op.Tok, X: &target.Ident{Name: "x"}, Y: &target.Ident{Name: "y"}}
				case 1:
					return &target.UnaryExpr{Op: op.Tok, X: &target.Ident{Name: "x"}}
				}
			}
		}
		id := ident(name)
		if fold := builtinEvaluator(v); fold != nil {
			id.Obj = &target.Object{Name: name, Data: fold}
		} else if _, ok := v.(*types.Func); ok && pkg.builtin.TryRef(name) == v {
			if builtin, ok := types.Universe.Lookup(name).(*types.Builtin); ok {
				id.Obj = &target.Object{Name: name, Data: builtin}
			}
		}
		return id
	}
	x := pkg.file.newImport(atPkg.Name(), atPkg.Path())
	return &target.SelectorExpr{
		X:   util.FakeExprOf(x),
		Sel: &target.Ident{Name: name},
	}
}

func toObjectTypeExpr(pkg *Package, v types.Object) ast.Expr {
	atPkg, name := v.Pkg(), v.Name()
	if atPkg == nil || atPkg == pkg.Types || atPkg == pkg.builtin.Types { // at universe/builtin or at this package
		return &ast.Ident{Name: name}
	}
	x := pkg.file.newImport(atPkg.Name(), atPkg.Path())
	return &ast.SelectorExpr{
		X:   x,
		Sel: &ast.Ident{Name: name},
	}
}

type operator struct {
	Tok   token.Token
	Arity int
}

var (
	nameToOps = map[string]operator{
		"Add":    {token.ADD, 2},
		"Sub":    {token.SUB, 2},
		"Mul":    {token.MUL, 2},
		"Quo":    {token.QUO, 2},
		"Rem":    {token.REM, 2},
		"Or":     {token.OR, 2},
		"Xor":    {token.XOR, 2},
		"And":    {token.AND, 2},
		"AndNot": {token.AND_NOT, 2},

		"LOr":  {token.LOR, 2},
		"LAnd": {token.LAND, 2},

		"Lsh": {token.SHL, 2},
		"Rsh": {token.SHR, 2},

		"LT": {token.LSS, 2},
		"LE": {token.LEQ, 2},
		"GT": {token.GTR, 2},
		"GE": {token.GEQ, 2},
		"EQ": {token.EQL, 2},
		"NE": {token.NEQ, 2},

		"Neg":  {token.SUB, 1},
		"Dup":  {token.ADD, 1},
		"Not":  {token.XOR, 1},
		"LNot": {token.NOT, 1},
		"Recv": {token.ARROW, 1},
		"Addr": {token.AND, 1},
	}
)

func toFuncCall(pkg *Package, fn *internal.Elem, args []*internal.Elem, flags InstrFlags) *internal.Elem {
	ret, err := matchFuncCall(pkg, fn, args, 0, flags)
	if err != nil {
		panic(err)
	}
	return ret
}

func unaryOp(pkg *Package, tok token.Token, args []*internal.Elem) constant.Value {
	if len(args) == 1 {
		if a := args[0].CVal; a != nil {
			var prec uint
			if isUnsigned(args[0].Type) {
				prec = uint(pkg.Sizeof(args[0].Type) * 8)
			}
			return constant.UnaryOp(tok, a, prec)
		}
	}
	return nil
}

func isUnsigned(typ types.Type) bool {
retry:
	switch t := typ.(type) {
	case *types.Basic:
		return (t.Info() & types.IsUnsigned) != 0
	case *types.Named:
		typ = t.Underlying()
		goto retry
	case *types.Alias:
		typ = types.Unalias(t)
		goto retry
	}
	return false
}

// binaryOp evaluates a constant binary operation after converting untyped operands.
func binaryOp(cb *CodeBuilder, tok token.Token, args []*internal.Elem) (constant.Value, error) {
	if len(args) == 2 {
		if a, b := args[0].CVal, args[1].CVal; a != nil && b != nil {
			if binaryOpKinds[tok] != binaryOpShift {
				untyped0 := isUntyped(cb.pkg, types.Unalias(args[0].Type))
				untyped1 := isUntyped(cb.pkg, types.Unalias(args[1].Type))
				if untyped0 != untyped1 {
					i := 1
					if untyped0 {
						i = 0
					}
					typ := args[1-i].Type
					if isNumeric(cb, typ) && types.AssignableTo(args[i].Type, typ) {
						value, err := convertConst(cb.pkg, typ, args[i])
						if err != nil {
							return nil, err
						}
						arg := *args[i]
						arg.Type, arg.CVal = typ, value
						operands := [2]*internal.Elem{args[0], args[1]}
						operands[i] = &arg
						args = operands[:]
						a, b = args[0].CVal, args[1].CVal
					}
				}
			}
			switch tok {
			case token.QUO:
				if err := divisionByZeroError(cb, args[0], args[1], nil); err != nil {
					return nil, err
				}
				if isNormalInt(cb, args[0]) && isNormalInt(cb, args[1]) {
					tok = token.QUO_ASSIGN // issue #805
				}
			case token.ADD:
				if a.Kind() != constant.String && b.Kind() != constant.String {
					break
				}
				fallthrough
			case token.LSS, token.LEQ, token.GTR, token.GEQ:
				if err := checkOrderedConstants(cb, tok, args); err != nil {
					return nil, err
				}
			}
			return doBinaryOp(a, tok, b, args), nil
		}
	}
	return nil, nil
}

// checkOrderedConstants validates constant operands for ordering or string concatenation.
func checkOrderedConstants(cb *CodeBuilder, tok token.Token, args []*internal.Elem) error {
	a, b := args[0], args[1]
	// XGo's untyped numbers are named types in go/types.
	bothUntyped := isUntyped(cb.pkg, types.Unalias(a.Type)) && isUntyped(cb.pkg, types.Unalias(b.Type))
	if (a.CVal.Kind() == constant.String) != (b.CVal.Kind() == constant.String) ||
		!bothUntyped && !types.AssignableTo(a.Type, b.Type) && !types.AssignableTo(b.Type, a.Type) {
		return cb.newCodeErrorf(getSrcPos(b.Src), getSrcEnd(b.Src),
			"invalid operation: %s (mismatched types %v and %v)", tok, a.Type, b.Type)
	}
	for _, arg := range args {
		if !isOrderable(arg.CVal) {
			return cb.newCodeErrorf(getSrcPos(arg.Src), getSrcEnd(arg.Src),
				"invalid operation: operator %s not defined on %v", tok, arg.Type)
		}
	}
	return nil
}

func isBool(cb *CodeBuilder, arg *internal.Elem) bool { // is bool
	return isBasicKind(cb, arg, types.IsBoolean)
}

func isNormalInt(cb *CodeBuilder, arg *internal.Elem) bool { // is integer but not bigint
	return isBasicKind(cb, arg, types.IsInteger)
}

func isBasicKind(cb *CodeBuilder, arg *internal.Elem, kind types.BasicInfo) bool {
	argType := arg.Type
retry:
	switch t := argType.(type) {
	case *types.Basic:
		return (t.Info() & kind) != 0
	case *types.Named:
		argType = cb.getUnderlying(t)
		goto retry
	case *types.Alias:
		argType = types.Unalias(t)
		goto retry
	}
	return false
}

func doBinaryOp(a constant.Value, tok token.Token, b constant.Value, ctx []*internal.Elem) constant.Value {
	switch binaryOpKinds[tok] {
	case binaryOpNormal:
		return constant.BinaryOp(a, tok, b)
	case binaryOpCompare:
		return constant.MakeBool(constant.Compare(a, tok, b))
	default:
		a, b = constant.ToInt(a), constant.ToInt(b)
		if b.Kind() == constant.Unknown {
			panic(fmt.Errorf("invalid shift count: cannot convert type %v to type uint", ctx[1].Type))
		}
		if s, exact := constant.Int64Val(b); exact {
			return constant.Shift(a, tok, uint(s))
		}
		panic(errors.New("shift count too large (overflow)"))
	}
}

const (
	binaryOpNormal = iota
	binaryOpCompare
	binaryOpShift
)

var (
	binaryOpKinds = [...]int{
		token.ADD: 0, // +
		token.SUB: 0, // -
		token.MUL: 0, // *
		token.QUO: 0, // /
		token.REM: 0, // %

		token.AND:     0,             // &
		token.OR:      0,             // |
		token.XOR:     0,             // ^
		token.AND_NOT: 0,             // &^
		token.SHL:     binaryOpShift, // <<
		token.SHR:     binaryOpShift, // >>

		token.LAND: 0, // &&
		token.LOR:  0, // ||

		token.LSS: binaryOpCompare,
		token.LEQ: binaryOpCompare,
		token.GTR: binaryOpCompare,
		token.GEQ: binaryOpCompare,
		token.EQL: binaryOpCompare,
		token.NEQ: binaryOpCompare,
	}
)

func getParamLen(sig *types.Signature) int {
	n := sig.Params().Len()
	if sig.Recv() != nil {
		n++
	}
	return n
}

func getParam(sig *types.Signature, i int) *types.Var {
	if sig.Recv() != nil {
		i--
	}
	if i < 0 {
		return sig.Recv()
	}
	return sig.Params().At(i)
}

func getParam1st(sig *types.Signature) int {
	if sig.Recv() != nil {
		return 1
	}
	return 0
}

// constantEvalError marks a constant evaluation error that must stop overload resolution.
type constantEvalError struct {
	error
}

// matchFuncCall matches a call and returns the original diagnostic on failure.
func matchFuncCall(pkg *Package, fn *internal.Elem, args []*internal.Elem, lhs int, flags InstrFlags) (ret *internal.Elem, err error) {
	ret, err = matchFuncCandidate(pkg, fn, args, lhs, flags)
	if opErr, ok := err.(constantEvalError); ok {
		err = opErr.error
	}
	return
}

// matchFuncCandidate keeps constant evaluation errors distinct from candidate mismatches.
// TODO: check if fn.recv != nil
func matchFuncCandidate(pkg *Package, fn *internal.Elem, args []*internal.Elem, lhs int, flags InstrFlags) (ret *internal.Elem, err error) {
	fnType := fn.Type
	if debugMatch {
		ft := fnType
		if t, ok := fnType.(*types.Signature); ok {
			if ftex, ok := CheckSigFuncEx(t); ok {
				ft = ftex
			}
		}
		log.Println("==> MatchFuncCall", ft, "args:", len(args), "lhs:", lhs, "flags:", flags)
	}
	var sig *types.Signature
	var cval constant.Value
retry:
	switch t := fnType.(type) {
	case *types.Signature:
		if t.TypeParams() != nil {
			if (flags & instrFlagXGoxFunc) == 0 {
				rt, err := InferFunc(pkg, fn, t, nil, args, flags)
				if err != nil {
					return nil, inferCallError(pkg, fn.Src, err)
				}
				sig = rt.(*types.Signature)
				if debugMatch {
					log.Println("==> InferFunc", sig)
				}
			} else {
				fn, sig, args, err = boundTypeParams(pkg, fn, t, args, flags)
				if err != nil {
					return
				}
				flags &= ^instrFlagXGoxFunc
			}
			break
		}
		if fex, ok := CheckFuncEx(t); ok {
			switch ft := fex.(type) {
			case *TyOverloadFunc:
				backup := backupArgs(args)
				for _, o := range ft.Funcs {
					if ret, err = matchFuncCandidate(pkg, chgObject(pkg, o, fn), args, lhs, flags); err == nil {
						if ret.CVal == nil && isUntyped(pkg, ret.Type) {
							ret.CVal = tryBuiltinCall(fn, args)
						}
						if pkg.cb.rec != nil {
							pkg.cb.rec.Call(fn.Src, o)
						}
						return
					}
					restoreArgs(args, backup)
					if _, ok := err.(constantEvalError); ok {
						return
					}
				}
				return
			case *TyOverloadMethod:
				backup := backupArgs(args)
				for _, o := range ft.Methods {
					mfn := *fn
					if (flags & instrFlagBinaryOp) != 0 { // from cb.BinaryOp
						mfn.Type = methodToFuncSig(pkg, o, &mfn)
					} else {
						mfn.Val.(*target.SelectorExpr).Sel = ident(o.Name())
						mfn.Type = methodCallSig(o.Type())
					}
					if ret, err = matchFuncCall(pkg, &mfn, args, lhs, flags); err == nil {
						fn.Val, fn.Type = mfn.Val, mfn.Type
						if pkg.cb.rec != nil {
							pkg.cb.rec.Call(fn.Src, o)
						}
						return
					}
					restoreArgs(args, backup)
				}
				return
			case *TyTemplateRecvMethod:
				err = errTemplateRecvMethodCallUnexpected
				if denoted := getDenoted(fn.Val); denoted != nil {
					if recv, ok := denoted.Data.(*Element); ok {
						backup := backupArgs(args)
						for i := 0; i < 2; i++ {
							tfn := toObject(pkg, ft.Func, fn.Src)
							targs := make([]*internal.Elem, len(args)+1)
							targ0 := *recv
							if i == 1 {
								targ0.Val = util.AddrOf(targ0.Val)
								targ0.Type = types.NewPointer(targ0.Type)
							}
							targs[0] = &targ0
							for j, arg := range args {
								targs[j+1] = arg
							}
							if ret, err = matchFuncCall(pkg, tfn, targs, lhs, flags|instrFlagXGotFunc); err == nil {
								if pkg.cb.rec != nil {
									if _, ok := CheckFuncEx(ft.Func.Type().(*types.Signature)); !ok {
										pkg.cb.rec.Call(fn.Src, ft.Func)
									}
								}
								return
							}
							if isPointer(targ0.Type) {
								break
							}
							restoreArgs(args, backup)
						}
					}
				}
				return
			case *TyTypeAsParams:
				return matchFuncCall(pkg, chgObject(pkg, ft.obj, fn), args, lhs, flags|instrFlagXGoxFunc)
			}
		} else {
			sig = t
		}
	case *TemplateSignature: // template function
		if flags&InstrFlagEllipsis != 0 && t.noEllipsis {
			caller, pos, end := getFunExpr(fn)
			return nil, pkg.cb.newCodeErrorf(pos, end, "invalid use of ... with built-in %s", caller)
		}
		if t.isUnaryOp() {
			cval = unaryOp(pkg, t.tok(), args)
		} else if t.isOp() {
			cval, err = binaryOp(&pkg.cb, t.tok(), args)
			if err != nil {
				return nil, constantEvalError{err}
			}
			if binaryOpKinds[t.tok()] == binaryOpShift && isUntyped(pkg, args[0].Type) {
				flags |= instrFlagUntyped
			}
		} else if ret, err := foldMinMax(pkg, fn, args); ret != nil || err != nil {
			return ret, err
		}
		if cval != nil {
			typedNumeric := false
			for _, arg := range args {
				if !isUntyped(pkg, types.Unalias(arg.Type)) && isNumeric(&pkg.cb, arg.Type) {
					typedNumeric = true
					break
				}
			}
			if !typedNumeric || t.isOp() && binaryOpKinds[t.tok()] == binaryOpCompare {
				flags |= instrFlagUntyped
			}
		}
		if t.hasApproxType() {
			flags |= instrFlagApproxType
		}
		if debugMatch {
			log.Println("==> Infer TemplateSignature", t.sig)
		}
		sig, err = t.instantiate(pkg, fn, args, flags)
		if err != nil {
			return nil, err
		}
	case *TyInstruction:
		return t.instr.Call(pkg, args, lhs, flags, fn.Src)
	case *TypeType: // type convert
		if on, ok := CheckOverloadNamed(t.typ); ok {
			return matchOverloadNamedTypeCast(pkg, on.Obj, fn.Src, args, lhs, flags)
		}
		return matchTypeCast(pkg, t.typ, fn, args, lhs, flags)
	case *types.Named:
		fnType = pkg.cb.getUnderlying(t)
		goto retry
	case *inferFuncType:
		sig = t.InstanceWithArgs(args, flags)
		if debugMatch {
			log.Println("==> InferFunc", sig)
		}
	default:
		src, pos, end := pkg.cb.loadExpr(fn.Src)
		pkg.cb.panicCodeErrorf(pos, end, "cannot call non-function %s (type %v)", src, fn.Type)
	}

	// Fill in zero values for missing optional parameters
	nreq := getParamLen(sig)
	if sig.Variadic() {
		// For variadic functions, don't include the variadic parameter in the count
		nreq--
	}
	// A sole multi-valued call must remain the only argument.
	if len(args) < nreq && soleCallResults(args, flags) == nil {
		n := len(args)
		allOptional := true
		for i := n; i < nreq; i++ {
			param := getParam(sig, i)
			if !isParamOptional(pkg, param) {
				allOptional = false
				break
			}
		}
		if allOptional {
			newArgs := make([]*internal.Elem, nreq)
			copy(newArgs, args)
			for i := n; i < nreq; i++ {
				param := getParam(sig, i)
				newArgs[i] = pkg.Zero(param.Type())
			}
			args = newArgs
		}
	}
	if flags&instrFlagUntyped == 0 && cval == nil {
		if err = matchFuncType(pkg, args, lhs, flags, sig, fn); err != nil {
			return
		}
	}
	if cval != nil && flags&instrFlagUntyped == 0 {
		for i, arg := range args {
			if isUntyped(pkg, types.Unalias(arg.Type)) {
				last := getParamLen(sig) - 1
				typ := getParam(sig, min(i, last)).Type()
				if sig.Variadic() && i >= last {
					typ = typ.(*types.Slice).Elem()
				}
				if _, err = convertConst(pkg, typ, arg); err != nil {
					return nil, err
				}
			}
		}
	}
	tyRet := toRetType(sig.Results())
	if tyRet != nil && flags&instrFlagUntyped != 0 {
		switch typ := tyRet.Underlying().(type) {
		case *types.Basic:
			if typ.Info()&types.IsBoolean != 0 {
				tyRet = types.Typ[types.UntypedBool]
			} else if typ.Info()&types.IsInteger != 0 {
				tyRet = types.Typ[types.UntypedInt]
			} else if typ.Info()&types.IsFloat != 0 {
				tyRet = types.Typ[types.UntypedFloat]
			} else if typ.Info()&types.IsComplex != 0 {
				tyRet = types.Typ[types.UntypedComplex]
			} else if typ.Info()&types.IsString != 0 {
				tyRet = types.Typ[types.UntypedString]
			}
		default:
			if tyRet == pkg.utBigInt && cval != nil {
				if v, ok := constant.Val(cval).(*big.Int); ok && v.IsUint64() {
					tyRet = types.Typ[types.UntypedInt]
				}
			}
		}
	}
	if cval != nil {
		src := fn.Src
		if src == nil && len(args) != 0 {
			src = args[0].Src
		}
		cval, err = convertConst(pkg, tyRet, &internal.Elem{Type: tyRet, CVal: cval, Src: src})
		if err != nil {
			return nil, constantEvalError{err}
		}
		if ret, ok := untypeBig(pkg, cval, tyRet); ok {
			return ret, nil
		}
	}
	switch t := fn.Val.(type) {
	case *target.BinaryExpr:
		t.X, t.Y = checkParenExpr(args[0].Val), checkParenExpr(args[1].Val)
		return &internal.Elem{Val: t, Type: tyRet, CVal: cval}, nil
	case *target.UnaryExpr:
		t.X = args[0].Val
		return &internal.Elem{Val: t, Type: tyRet, CVal: cval}, nil
	}
	var valArgs []target.Expr
	var recv = getParam1st(sig)
	if n := len(args); n > recv { // for method, args[0] is already in fn.Val
		valArgs = make([]target.Expr, n-recv)
		for i := recv; i < n; i++ {
			valArgs[i-recv] = args[i].Val
		}
	}

	return &internal.Elem{
		Type: tyRet, CVal: cval,
		Val: &target.CallExpr{
			Fun: fn.Val, Args: valArgs, Ellipsis: token.Pos(flags & InstrFlagEllipsis)},
	}, nil
}

// isParamOptional checks if a parameter is marked as optional.
// If the parameter is from another package, it checks if its name
// has the prefix xgoOptionalPrefix.
func isParamOptional(pkg *Package, param *types.Var) bool {
	if param.Pkg() == pkg.Types {
		return pkg.isParamOptional(param)
	}
	return strings.HasPrefix(param.Name(), xgoOptionalPrefix)
}

func matchOverloadNamedTypeCast(pkg *Package, t *types.TypeName, src ast.Node, args []*internal.Elem, lhs int, flags InstrFlags) (ret *internal.Elem, err error) {
	cast := xgoxPrefix + t.Name() + "_Cast"
	o := t.Pkg().Scope().Lookup(cast)
	if o == nil {
		err := pkg.cb.newCodeErrorf(getSrcPos(src), getSrcEnd(src), "typecast %v not found", t.Type())
		return nil, err
	}
	fn := toObject(pkg, o, src)
	return matchFuncCall(pkg, fn, args, lhs, flags|instrFlagXGoxFunc)
}

func matchTypeCast(pkg *Package, typ types.Type, fn *internal.Elem, args []*internal.Elem, lhs int, flags InstrFlags) (ret *internal.Elem, err error) {
	fnVal := fn.Val
	switch typ.(type) {
	case *types.Pointer, *types.Chan:
		fnVal = &target.ParenExpr{X: fnVal}
	}
	if len(args) == 1 && ConvertibleTo(pkg, args[0].Type, typ) {
		if args[0].CVal != nil {
			if t, ok := typ.(*types.Named); ok {
				o := t.Obj()
				if at := o.Pkg(); at != nil {
					tname := o.Name()
					if checkUntypedOverflows(at.Scope(), tname, args[0]) {
						src, pos, end := pkg.cb.loadExpr(args[0].Src)
						err = pkg.cb.newCodeError(pos, end, fmt.Sprintf("cannot convert %v (untyped int constant %v) to type %v", src, args[0].CVal, tname))
						return
					}
				}
			}
		}
		goto finish
	}

	switch t := typ.(type) {
	case *types.Basic:
		if len(args) == 1 {
			if ret, ok := CastFromBool(&pkg.cb, typ, args[0]); ok {
				return ret, nil
			}
		}
	case *types.Named:
		o := t.Obj()
		if at := o.Pkg(); at != nil {
			tname := o.Name()
			scope := at.Scope()
			name := tname + "_Cast"
			if cast := scope.Lookup(name); cast != nil {
				if len(args) == 1 && args[0].CVal != nil {
					if checkUntypedOverflows(scope, tname, args[0]) {
						src, pos, end := pkg.cb.loadExpr(args[0].Src)
						err = pkg.cb.newCodeError(pos, end, fmt.Sprintf("cannot convert %v (untyped int constant %v) to type %v", src, args[0].CVal, tname))
						return
					}
				}
				castFn := &internal.Elem{Val: toObjectExpr(pkg, cast), Type: cast.Type()}
				if ret, err = matchFuncCall(pkg, castFn, args, lhs, flags); err == nil {
					if ret.CVal == nil && len(args) == 1 && checkUntypedType(scope, tname) {
						ret.CVal = args[0].CVal
					}
					return
				}
			} else if tuple := checkTupleType(o.Type()); tuple != nil {
				for _, arg := range args {
					pkg.cb.stk.Push(arg)
				}
				return pkg.cb.StructLit(t, len(args), false).stk.Pop(), nil
			}
		}
	}

	switch len(args) {
	case 1:
		arg := args[0]
		switch t := arg.Type.(type) {
		case *types.Named:
			if m := lookupMethod(t, "XGo_Rcast"); m != nil {
				switch mt := m.Type().(type) {
				case *types.Signature:
					if funcs, ok := CheckOverloadMethod(mt); ok {
						for _, o := range funcs {
							if ret, err = matchRcast(pkg, arg, o, typ, lhs, flags); err == nil {
								return
							}
						}
					} else if ret, err = matchRcast(pkg, arg, m, typ, lhs, flags); err == nil {
						return
					}
				}
			}
		}
	case 0:
		// T() means to return zero value of T
		return pkg.cb.ZeroLit(typ).stk.Pop(), nil
	}

finish:
	valArgs := make([]target.Expr, len(args))
	for i, v := range args { // TODO(xsw): type check
		valArgs[i] = v.Val
	}
	ret = &internal.Elem{
		Val:  &target.CallExpr{Fun: fnVal, Args: valArgs, Ellipsis: token.Pos(flags & InstrFlagEllipsis)},
		Type: typ,
	}
	if len(args) == 1 {
		ret.CVal, err = convertConst(pkg, typ, args[0])
	}
	return
}

// convertConst computes a conversion's constant value, or nil for non-constant
// results. It rounds numeric values to the destination precision and preserves
// XGo untyped numeric values.
func convertConst(pkg *Package, typ types.Type, arg *internal.Elem) (constant.Value, error) {
	v := arg.CVal
	if v == nil || isUntyped(pkg, types.Unalias(typ)) {
		return v, nil
	}
	t, ok := getUnderlying(pkg, typ).(*types.Basic)
	if !ok {
		return nil, nil
	}
	switch {
	case t.Info()&types.IsNumeric != 0:
		if isNumeric(&pkg.cb, arg.Type) {
			v = convertNumericConst(t, v)
		} else {
			v = constant.MakeUnknown()
		}
	case t.Info()&types.IsString != 0:
		switch {
		case isBasicKind(&pkg.cb, arg, types.IsString):
		case isNormalInt(&pkg.cb, arg):
			v = constant.ToInt(v)
			if v.Kind() == constant.Int {
				codepoint := unicode.ReplacementChar
				if i, ok := constant.Uint64Val(v); ok && i <= unicode.MaxRune {
					codepoint = rune(i)
				}
				v = constant.MakeString(string(codepoint))
			}
		default:
			v = constant.MakeUnknown()
		}
	case t.Info()&types.IsBoolean != 0:
		if !isBasicKind(&pkg.cb, arg, types.IsBoolean) {
			v = constant.MakeUnknown()
		}
	default:
		return nil, nil
	}
	if v.Kind() == constant.Unknown {
		return nil, pkg.cb.newCodeErrorf(getSrcPos(arg.Src), getSrcEnd(arg.Src),
			"cannot convert constant %v to type %v", arg.CVal, typ)
	}
	return v, nil
}

// convertNumericConst converts v to a typed numeric basic type.
func convertNumericConst(typ *types.Basic, v constant.Value) constant.Value {
	switch {
	case typ.Info()&types.IsInteger != 0:
		v = constant.ToInt(v)
		if v.Kind() == constant.Int && outOfRange(typ.Kind(), v) {
			return constant.MakeUnknown()
		}
		return v
	case typ.Info()&types.IsFloat != 0:
		return roundFloatConst(v, typ.Kind() == types.Float32)
	default:
		v = constant.ToComplex(v)
		if v.Kind() == constant.Unknown {
			return v
		}
		is32 := typ.Kind() == types.Complex64
		re := roundFloatConst(constant.Real(v), is32)
		im := roundFloatConst(constant.Imag(v), is32)
		return constant.BinaryOp(re, token.ADD, constant.MakeImag(im))
	}
}

// roundFloatConst rounds v to the precision of float32 or float64.
func roundFloatConst(v constant.Value, is32 bool) constant.Value {
	v = constant.ToFloat(v)
	if v.Kind() == constant.Unknown {
		return v
	}
	if is32 {
		f, _ := constant.Float32Val(v)
		return constant.MakeFloat64(float64(f))
	}
	f, _ := constant.Float64Val(v)
	return constant.MakeFloat64(f)
}

func matchRcast(pkg *Package, fn *internal.Elem, m types.Object, typ types.Type, lhs int, flags InstrFlags) (ret *internal.Elem, err error) {
	sig := m.Type().(*types.Signature)
	if sig.Params().Len() != 0 {
		log.Panicf("TODO: method %v should haven't no arguments\n", m)
	}
	n := 1
	if lhs == 2 { // TODO(xsw): check this
		n = 2
	}
	results := sig.Results()
	if results.Len() != n {
		return nil, fmt.Errorf("TODO: %v should return %d results", m, n)
	}
	if types.Identical(results.At(0).Type(), typ) {
		return pkg.cb.Val(fn).MemberVal(m.Name(), 0).CallWith(0, lhs, flags).stk.Pop(), nil
	}
	return nil, &MatchError{
		Src: fn.Src, Arg: fn.Type, Param: typ, At: "XGo_Rcast",
		Fset: pkg.cb.fset, intr: pkg.cb.interp,
	}
}

// CastFromBool tries to cast a bool expression into integer. typ must be an integer type.
func CastFromBool(cb *CodeBuilder, typ types.Type, v *Element) (ret *Element, ok bool) {
	if ok = isBool(cb, v); ok {
		if v.CVal != nil { // untyped bool
			var val int
			if constant.BoolVal(v.CVal) {
				val = 1
			}
			return toExpr(nil, val, v.Src), true
		}
		pkg := cb.pkg
		results := types.NewTuple(types.NewParam(token.NoPos, pkg.Types, "", typ))
		ret = cb.NewClosure(nil, results, false).BodyStart(pkg).
			If().Val(v).Then().Val(1).Return(1).
			Else().Val(0).Return(1).
			End().
			End().Call(0).
			stk.Pop()
	}
	return
}

func isPointer(typ types.Type) bool {
	_, ok := typ.(*types.Pointer)
	return ok
}

// unparen returns the expression with any enclosing parentheses removed.
func unparen(x target.Expr) target.Expr {
	for {
		p, ok := x.(*target.ParenExpr)
		if !ok {
			return x
		}
		x = p.X
	}
}

func checkParenExpr(x target.Expr) target.Expr {
	return util.CheckParenExpr(x)
}

type backupElem struct {
	typ types.Type
	val target.Expr
}

func backupArgs(args []*internal.Elem) []backupElem {
	backup := make([]backupElem, len(args))
	for i, arg := range args {
		backup[i].typ, backup[i].val = arg.Type, arg.Val
	}
	return backup
}

func restoreArgs(args []*internal.Elem, backup []backupElem) {
	for i, arg := range args {
		arg.Type, arg.Val = backup[i].typ, backup[i].val
	}
}

/*
func copyArgs(args []*internal.Elem) []*internal.Elem {
	backup := make([]*internal.Elem, len(args))
	copy(backup, args)
	return backup
}
*/

func untypeBig(pkg *Package, cval constant.Value, tyRet types.Type) (*internal.Elem, bool) {
	switch tyRet {
	case pkg.utBigInt:
		var val *big.Int
		switch v := constant.Val(cval).(type) {
		case int64:
			val = big.NewInt(v)
		case *big.Int:
			val = v
		case *big.Rat:
			return pkg.cb.UntypedBigRat(v).stk.Pop(), true
		default:
			panic("unexpected constant")
		}
		return pkg.cb.UntypedBigInt(val).stk.Pop(), true
	case pkg.utBigRat:
		var val *big.Rat
		switch v := constant.Val(cval).(type) {
		case int64:
			val = big.NewRat(v, 1)
		case *big.Rat:
			val = v
		case *big.Int:
			val = new(big.Rat).SetInt(v)
		default:
			panic("unexpected constant")
		}
		return pkg.cb.UntypedBigRat(val).stk.Pop(), true
	case types.Typ[types.UntypedBool], types.Typ[types.Bool]:
		return &internal.Elem{
			Val: boolean(constant.BoolVal(cval)), Type: tyRet, CVal: cval,
		}, true
	}
	return nil, false
}

func toRetType(t *types.Tuple) types.Type {
	switch t.Len() {
	case 0:
		return nil
	case 1:
		return t.At(0).Type()
	default:
		return t
	}
}

// soleCallResults returns the tuple of a multi-valued call used as the only argument.
func soleCallResults(args []*internal.Elem, flags InstrFlags) *types.Tuple {
	if len(args) != 1 || flags&InstrFlagEllipsis != 0 {
		return nil
	}
	results, ok := args[0].Type.(*types.Tuple)
	if !ok {
		return nil
	}
	// Comma-ok expressions also have tuple types, but only calls expand into arguments.
	if _, ok := unparen(args[0].Val).(*target.CallExpr); !ok {
		return nil
	}
	return results
}

// expandCallArgs returns type-only operands for a sole multi-valued argument.
func expandCallArgs(args []*internal.Elem, flags InstrFlags) []*internal.Elem {
	results := soleCallResults(args, flags)
	if results == nil {
		return nil
	}
	src := args[0].Src
	expanded := make([]*internal.Elem, results.Len())
	for i := range expanded {
		expanded[i] = &internal.Elem{Type: results.At(i).Type(), Src: src}
	}
	return expanded
}

func matchFuncType(
	pkg *Package, args []*internal.Elem, lhs int, flags InstrFlags, sig *types.Signature, fn *internal.Elem) error {
	if lhs == 2 {
		if n := sig.Results().Len(); n != 2 {
			caller, pos, end := getFunExpr(fn)
			return pkg.cb.newCodeErrorf(pos, end, "assignment mismatch: 2 variables but %v returns %v values", caller, n)
		}
	}
	if expanded := expandCallArgs(args, flags); expanded != nil {
		args = expanded
	} else if (flags&instrFlagApproxType) != 0 && len(args) > 0 {
		if typ, ok := args[0].Type.(*types.Named); ok {
			switch t := pkg.cb.getUnderlying(typ).(type) {
			case *types.Slice, *types.Map, *types.Chan:
				args[0].Type = t
			}
		}
	}
	n := len(args)
	var at any
	if fn == nil {
		at = "closure argument" // fn = nil means it is a closure
	} else {
		at = func() string {
			src, _, _ := pkg.cb.loadExpr(fn.Src)
			return "argument to " + src
		}
	}
	if sig.Variadic() {
		if (flags & InstrFlagEllipsis) == 0 {
			n1 := getParamLen(sig) - 1
			if n < n1 {
				caller, pos, end := getFunExpr(fn)
				return pkg.cb.newCodeErrorf(pos, end, "not enough arguments in call to %v\n\thave (%v)\n\twant %v",
					caller, getTypes(args), sig.Params())
			}
			tyVariadic, ok := getParam(sig, n1).Type().(*types.Slice)
			if !ok {
				return errors.New("TODO: tyVariadic not a slice")
			}
			if err := matchFuncArgs(pkg, args[:n1], sig, at); err != nil {
				return err
			}
			return matchVariadicArgs(pkg, args[n1:], tyVariadic.Elem(), at)
		}
	} else if (flags & InstrFlagEllipsis) != 0 {
		caller, pos, end := getFunExpr(fn)
		return pkg.cb.newCodeErrorf(pos, end, "cannot use ... in call to non-variadic %v", caller)
	}
	if nreq := getParamLen(sig); nreq != n {
		fewOrMany := "not enough"
		if n > nreq {
			fewOrMany = "too many"
		}
		caller, pos, end := getFunExpr(fn)
		return pkg.cb.newCodeErrorf(pos, end,
			"%s arguments in call to %s\n\thave (%v)\n\twant %v", fewOrMany, caller, getTypes(args), sig.Params())
	}
	return matchFuncArgs(pkg, args, sig, at)
}

func matchVariadicArgs(pkg *Package, vals []*internal.Elem, elt types.Type, at any) error {
	for _, val := range vals {
		if err := matchArgType(pkg, val, elt, at); err != nil {
			return err
		}
	}
	return nil
}

func matchFuncArgs(
	pkg *Package, args []*internal.Elem, sig *types.Signature, at any) error {
	for i, arg := range args {
		if err := matchArgType(pkg, arg, getParam(sig, i).Type(), at); err != nil {
			return err
		}
	}
	return nil
}

// checkCallArg rejects argument forms that cannot supply a single value.
func checkCallArg(pkg *Package, arg *internal.Elem) error {
	switch t := arg.Type.(type) {
	case nil:
		return noValueError(pkg, arg)
	case *types.Tuple:
		return pkg.cb.newCodeErrorf(getSrcPos(arg.Src), getSrcEnd(arg.Src),
			"multiple values of type %v in single-value argument", t)
	case *TyInstruction, *TemplateSignature:
		return pkg.cb.newCodeErrorf(getSrcPos(arg.Src), getSrcEnd(arg.Src),
			"use of %v outside a function call", exprString(arg.Val))
	}
	return nil
}

// matchArgType checks and matches one argument to its target type.
func matchArgType(pkg *Package, arg *internal.Elem, param types.Type, at any) error {
	if err := checkCallArg(pkg, arg); err != nil {
		return err
	}
	if typ, ok := arg.Type.(*TypeType); ok {
		if !isReflectType(param) {
			return pkg.cb.newCodeErrorf(getSrcPos(arg.Src), getSrcEnd(arg.Src), "type %v is not an expression", typ.typ)
		}
		arg.Val = buildTypeForCallExpr(pkg, typ.typ)
		arg.Type = param
		return nil
	}
	err := matchType(pkg, arg, param, at)
	if e, ok := err.(*MatchError); ok && arg.Src != nil {
		// Expanded arguments still have the original call as their source.
		e.fstmt = false
	}
	return err
}

func isReflectType(t types.Type) bool {
	if named, ok := types.Unalias(t).(*types.Named); ok {
		obj := named.Obj()
		return obj.Name() == "Type" && obj.Pkg() != nil && obj.Pkg().Path() == "reflect"
	}
	return false
}

func checkFuncResults(pkg *Package, rets []*internal.Elem, results *types.Tuple, src ast.Node) {
	n := len(rets)
	need := results.Len()
	switch n {
	case 0:
		if need > 0 && isUnnamedParams(results) {
			pos := getSrcPos(src)
			end := getSrcEnd(src)
			pkg.cb.panicCodeErrorf(
				pos, end, "not enough arguments to return\n\thave ()\n\twant %v", results)
		}
		return
	case 1:
		if t, ok := rets[0].Type.(*types.Tuple); ok {
			if n1 := t.Len(); n1 != need {
				fewOrMany := "few"
				if n1 > need {
					fewOrMany = "many"
				}
				pos := getSrcPos(src)
				end := getSrcEnd(src)
				pkg.cb.panicCodeErrorf(
					pos, end, "too %s arguments to return\n\thave %v\n\twant %v", fewOrMany, t, results)
			}
			for i := 0; i < need; i++ {
				arg := &internal.Elem{Type: t.At(i).Type(), Src: src}
				if err := matchType(pkg, arg, results.At(i).Type(), "return argument"); err != nil {
					panic(err)
				}
			}
			return
		}
	}
	if n == need {
		for i := 0; i < need; i++ {
			if err := matchType(pkg, rets[i], results.At(i).Type(), "return argument"); err != nil {
				panic(err)
			}
		}
		return
	}
	fewOrMany := "few"
	if n > need {
		fewOrMany = "many"
	}
	pos := getSrcPos(src)
	end := getSrcEnd(src)
	pkg.cb.panicCodeErrorf(
		pos, end, "too %s arguments to return\n\thave (%v)\n\twant %v", fewOrMany, getTypes(rets), results)
}

// getFunExpr returns the callee text and source range for a call diagnostic.
func getFunExpr(fn *internal.Elem) (caller string, pos, end token.Pos) {
	if fn == nil {
		return "the closure call", token.NoPos, token.NoPos
	}
	return exprString(fn.Val), getSrcPos(fn.Src), getSrcEnd(fn.Src)
}

func getTypes(rets []*internal.Elem) string {
	typs := make([]string, len(rets))
	for i, ret := range rets {
		if ret.Type == nil {
			typs[i] = "no value"
		} else {
			typs[i] = ret.Type.String()
		}
	}
	return strings.Join(typs, ", ")
}

func isUnnamedParams(t *types.Tuple) bool {
	if t == nil {
		return true
	}
	for i, n := 0, t.Len(); i < n; i++ {
		if t.At(i).Name() == "" {
			return true
		}
	}
	return false
}

func checkAssignType(pkg *Package, varRef types.Type, val *internal.Elem) {
	if rt, ok := varRef.(*refType); ok {
		if err := matchType(pkg, val, rt.typ, "assignment"); err != nil {
			panic(err)
		}
	} else if varRef == nil { // underscore
		// do nothing
		if t, ok := val.Type.(*inferFuncType); ok {
			t.Instance()
		}
	} else {
		panic("TODO: unassignable")
	}
}

func checkAssign(pkg *Package, ref *internal.Elem, val types.Type, at string) {
	if rt, ok := ref.Type.(*refType); ok {
		elem := &internal.Elem{Type: val}
		if err := matchType(pkg, elem, rt.typ, at); err != nil {
			src, pos, end := pkg.cb.loadExpr(ref.Src)
			pkg.cb.panicCodeErrorf(
				pos, end, "cannot assign type %v to %s (type %v) in %s", val, src, rt.typ, at)
		}
	} else if ref.Type == nil { // underscore
		// do nothing
	} else {
		panic("TODO: unassignable")
	}
}

type MatchError struct {
	Fset  dbgPositioner
	Src   ast.Node
	Arg   types.Type
	Param types.Type
	At    any

	intr  NodeInterpreter
	fstmt bool
}

func strval(at any) string {
	switch v := at.(type) {
	case string:
		return v
	case func() string:
		return v()
	default:
		panic("strval unexpected: unknown type")
	}
}

func (p *MatchError) Message(fileLine string) string {
	if p.fstmt {
		return fmt.Sprintf(
			"%scannot use %v value as type %v in %s", fileLine, p.Arg, p.Param, strval(p.At))
	}
	src := ""
	if p.Src != nil {
		src = p.intr.LoadExpr(p.Src)
	}
	return fmt.Sprintf(
		"%scannot use %s (type %v) as type %v in %s", fileLine, src, p.Arg, p.Param, strval(p.At))
}

func (p *MatchError) Pos() token.Pos {
	return getSrcPos(p.Src)
}

func (p *MatchError) Error() string {
	pos := p.Fset.Position(p.Pos())
	return p.Message(pos.String() + ": ")
}

// newMatchError reports a type mismatch at an argument or assignment.
func newMatchError(pkg *Package, arg *internal.Elem, param types.Type, at any) *MatchError {
	return &MatchError{
		Src: arg.Src, Arg: arg.Type, Param: param, At: at, fstmt: arg.Val == nil,
		Fset: pkg.cb.fset, intr: pkg.cb.interp,
	}
}

// noValueError reports an expression that cannot supply a value.
func noValueError(pkg *Package, arg *internal.Elem) error {
	src, pos, end := pkg.cb.loadExpr(arg.Src)
	return pkg.cb.newCodeErrorf(pos, end, "%v (no value) used as value", src)
}

// TODO(xsw): matchType vs. AssignableConv
func matchType(pkg *Package, arg *internal.Elem, param types.Type, at any) error {
	if debugMatch {
		cval := ""
		if arg.CVal != nil {
			cval = fmt.Sprintf(" (%v)", arg.CVal)
		}
		log.Printf("==> MatchType %v%s, %v\n", arg.Type, cval, param)
	}
	if arg.Type == nil {
		return noValueError(pkg, arg)
	}
	if arg.Val == nil {
		// Type-only operands must be directly assignable.
		pkg.cb.ensureLoaded(arg.Type)
		pkg.cb.ensureLoaded(param)
		if types.AssignableTo(arg.Type, param) {
			return nil
		}
		return newMatchError(pkg, arg, param, at)
	}
	// check untyped big int/rat/flt => interface
	switch arg.Type {
	case pkg.utBigInt, pkg.utBigRat, pkg.utBigFlt:
		typ := param
	retry:
		switch t := typ.(type) {
		case *types.Interface:
			arg.Type = DefaultConv(pkg, arg.Type, arg)
			if t.NumMethods() == 0 {
				return nil
			}
		case *types.Named:
			typ = t.Underlying()
			goto retry
		case *types.Alias:
			typ = types.Unalias(t)
			goto retry
		}
	}
	if psig, ok := param.(*types.Signature); ok {
		var fn *inferFuncType
		switch t := arg.Type.(type) {
		case *inferFuncType:
			fn = t
		case *types.Signature:
			if t.TypeParams() != nil {
				fn = newInferFuncType(pkg, arg, t, nil, arg.Src)
			}
		}
		if fn != nil && fn.instanceFunc(arg, psig) {
			return nil
		}
	}
	switch t := param.(type) {
	case *types.Named:
		if t2, ok := arg.Type.(*types.Basic); ok {
			if t == pkg.utBigInt {
				switch t2.Kind() {
				case types.UntypedInt:
					val, _ := new(big.Int).SetString(arg.CVal.ExactString(), 10)
					arg.Val = pkg.cb.UntypedBigInt(val).stk.Pop().Val
					return nil
				case types.UntypedFloat:
					val, ok := new(big.Int).SetString(arg.CVal.ExactString(), 10)
					if !ok {
						code, pos, end := pkg.cb.loadExpr(arg.Src)
						pkg.cb.panicCodeErrorf(pos, end, "cannot convert %v (untyped float constant) to %v", code, t)
					}
					arg.Val = pkg.cb.UntypedBigInt(val).stk.Pop().Val
					return nil
				}
			}
		}
	}
	if AssignableConv(pkg, arg.Type, param, arg) {
		return nil
	}
	return newMatchError(pkg, arg, param, at)
}

// -----------------------------------------------------------------------------

func boundElementType(pkg *Package, elts []*internal.Elem, base, max, step int) types.Type {
	var tBound types.Type
	for i := base; i < max; i += step {
		e := elts[i]
		if tBound == e.Type {
			// nothing to do
		} else if tBound == nil || AssignableTo(pkg, tBound, e.Type) {
			tBound = e.Type
		} else if !AssignableTo(pkg, e.Type, tBound) {
			return TyEmptyInterface
		}
	}
	return tBound
}

func constantToBigInt(v constant.Value) (*big.Int, bool) {
	if v.Kind() == constant.Int {
		return new(big.Int).SetString(v.String(), 10)
	}
	return new(big.Int).SetString(v.ExactString(), 10)
}

func checkUntypedType(scope *types.Scope, tname string) bool {
	c, ok := scope.Lookup(tname + "_IsUntyped").(*types.Const)
	if ok {
		if val := c.Val(); val != nil && val.Kind() == constant.Bool {
			return constant.BoolVal(val)
		}
	}
	return false
}

func checkUntypedOverflows(scope *types.Scope, tname string, arg *internal.Elem) bool {
	cmax, ok1 := scope.Lookup(tname + "_Max").(*types.Const)
	cmin, ok2 := scope.Lookup(tname + "_Min").(*types.Const)
	if ok1 || ok2 {
		cv, ok := constantToBigInt(arg.CVal)
		if ok {
			if ok1 {
				if max, ok := constantToBigInt(cmax.Val()); ok {
					if cv.Cmp(max) > 0 {
						return true
					}
				}
			}
			if ok2 {
				if min, ok := constantToBigInt(cmin.Val()); ok {
					if cv.Cmp(min) < 0 {
						return true
					}
				}
			}
		}
	}
	return false
}

// -----------------------------------------------------------------------------
