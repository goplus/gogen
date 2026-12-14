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

package gogen

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/goplus/gogen/internal"
	"github.com/goplus/gogen/internal/typeparams"
)

// ----------------------------------------------------------------------------

type TypeParam = types.TypeParam
type Union = types.Union
type Term = types.Term
type TypeParamList = types.TypeParamList

type inferFuncType struct {
	pkg   *Package
	fn    *internal.Elem
	typ   *types.Signature
	targs []types.Type
	src   ast.Node
}

func newInferFuncType(pkg *Package, fn *internal.Elem, typ *types.Signature, targs []types.Type, src ast.Node) *inferFuncType {
	return &inferFuncType{pkg: pkg, fn: fn, typ: typ, targs: targs, src: src}
}

func (p *inferFuncType) Type() types.Type {
	fatal("infer of type")
	return p.typ
}

func (p *inferFuncType) Underlying() types.Type {
	fatal("infer of type")
	return nil
}

func (p *inferFuncType) String() string {
	return fmt.Sprintf("inferFuncType{typ: %v, targs: %v}", p.typ, p.targs)
}

// infer instantiates a generic function, optionally using a target signature.
func (p *inferFuncType) infer(target *types.Signature) ([]types.Type, types.Type, error) {
	tp := p.typ.TypeParams()
	tparams := make([]*types.TypeParam, tp.Len())
	for i := range tparams {
		tparams[i] = tp.At(i)
	}
	var params *types.Tuple
	var args []*operand
	if target != nil {
		// Match the entire function type, including results and variadic parameters.
		sig := types.NewSignatureType(nil, nil, nil, p.typ.Params(), p.typ.Results(), p.typ.Variadic())
		params = types.NewTuple(types.NewParam(token.NoPos, nil, "", sig))
		args = []*operand{{mode: value, expr: inferenceExpr(p.fn.Val), typ: target}}
	}
	targs, _, err := infer(p.pkg, p.fn.Val, tparams, p.targs, params, args)
	if err != nil {
		return nil, nil, err
	}
	typ, err := types.Instantiate(p.pkg.cb.ctxt, p.typ, targs, true)
	return targs, typ, err
}

// instanceFunc instantiates a generic function against its target signature.
func (p *inferFuncType) instanceFunc(arg *internal.Elem, sig *types.Signature) bool {
	targs, typ, err := p.infer(sig)
	if err != nil || !types.Identical(typ, sig) {
		return false
	}
	arg.Val = p.instanceExpr(targs)
	arg.Type = typ
	return true
}

func (p *inferFuncType) Instance() *types.Signature {
	_, tyRet, err := p.infer(nil)
	if err != nil {
		pos := getSrcPos(p.src)
		end := getSrcEnd(p.src)
		p.pkg.cb.panicCodeErrorf(pos, end, "%v", err)
	}
	return tyRet.(*types.Signature)
}

func (p *inferFuncType) InstanceWithArgs(args []*internal.Elem, flags InstrFlags) *types.Signature {
	tyRet, err := InferFunc(p.pkg, &Element{Val: p.fn.Val, Src: p.src}, p.typ, p.targs, args, flags)
	if err != nil {
		panic(inferCallError(p.pkg, p.src, err))
	}
	return tyRet.(*types.Signature)
}

func isGenericType(typ types.Type) bool {
	switch t := typ.(type) {
	case *types.Named:
		return t.Obj() != nil && t.TypeArgs() == nil && t.TypeParams() != nil
	case *types.Signature:
		return t.TypeParams() != nil
	case *types.Alias:
		return t.TypeParams() != nil
	}
	return false
}

type typesContext = types.Context

func newTypesContext() *typesContext {
	return types.NewContext()
}

func toRecvType(pkg *Package, typ types.Type) ast.Expr {
	var tobj *types.TypeName
	var tparams *types.TypeParamList
	var star bool
	if t, ok := typ.(*types.Pointer); ok {
		typ = t.Elem()
		star = true
	}
	switch t := typ.(type) {
	case *types.Named:
		tobj, tparams = t.Obj(), t.TypeParams()
	case *types.Alias:
		tobj, tparams = t.Obj(), t.TypeParams()
	default:
		panic("unexpected: recv type must types.Named or types.Alias")
	}
	expr := toObjectTypeExpr(pkg, tobj)
	if tparams != nil {
		n := tparams.Len()
		indices := make([]ast.Expr, n)
		for i := 0; i < n; i++ {
			indices[i] = toObjectTypeExpr(pkg, tparams.At(i).Obj())
		}
		if n == 1 {
			expr = &ast.IndexExpr{
				X:     expr,
				Index: indices[0],
			}
		} else {
			expr = &ast.IndexListExpr{
				X:       expr,
				Indices: indices,
			}
		}
	}
	if star {
		expr = &ast.StarExpr{X: expr}
	}
	return expr
}

func toTypeArgs(pkg *Package, expr ast.Expr, targs *types.TypeList) ast.Expr {
	if targs != nil {
		n := targs.Len()
		indices := make([]ast.Expr, n)
		for i := 0; i < n; i++ {
			indices[i] = toType(pkg, targs.At(i))
		}
		if n == 1 {
			expr = &ast.IndexExpr{
				X:     expr,
				Index: indices[0],
			}
		} else {
			expr = &ast.IndexListExpr{
				X:       expr,
				Indices: indices,
			}
		}
	}
	return expr
}

func toNamedType(pkg *Package, t *types.Named) ast.Expr {
	expr := toObjectTypeExpr(pkg, t.Obj())
	return toTypeArgs(pkg, expr, t.TypeArgs())
}

func toAliasType(pkg *Package, t *types.Alias) ast.Expr {
	expr := toObjectTypeExpr(pkg, t.Obj())
	return toTypeArgs(pkg, expr, t.TypeArgs())
}

type operandMode byte

type builtinId int

type operand struct {
	mode operandMode
	expr ast.Expr
	typ  types.Type
	val  constant.Value
	id   builtinId
}

type positioner interface {
	Pos() token.Pos
}

func getParamsTypes(tuple *types.Tuple, variadic bool) string {
	n := tuple.Len()
	if n == 0 {
		return ""
	}
	typs := make([]string, n)
	for i := 0; i < n; i++ {
		typs[i] = tuple.At(i).Type().String()
	}
	if variadic {
		typs[n-1] = "..." + tuple.At(n-1).Type().(*types.Slice).Elem().String()
	}
	return strings.Join(typs, ", ")
}

// inferCallError preserves argument errors that already carry a source range.
func inferCallError(pkg *Package, src ast.Node, err error) error {
	if _, ok := err.(*CodeError); ok {
		return err
	}
	return pkg.cb.newCodeError(getSrcPos(src), getSrcEnd(src), err.Error())
}

// InferFunc attempts to infer and instantiates the generic function instantiation with given func and args.
func InferFunc(pkg *Package, fn *Element, sig *types.Signature, targs []types.Type, args []*Element, flags InstrFlags) (types.Type, error) {
	_, typ, err := inferFunc(pkg, fn, sig, targs, args, flags)
	return typ, err
}

func toFieldListX(pkg *Package, t *types.TypeParamList) *ast.FieldList {
	if t == nil {
		return nil
	}
	n := t.Len()
	flds := make([]*ast.Field, n)
	for i := 0; i < n; i++ {
		item := t.At(i)
		names := []*ast.Ident{ast.NewIdent(item.Obj().Name())}
		typ := toType(pkg, item.Constraint())
		flds[i] = &ast.Field{Names: names, Type: typ}
	}
	return &ast.FieldList{
		List: flds,
	}
}

func toFuncType(pkg *Package, sig *types.Signature) *ast.FuncType {
	params := toFieldList(pkg, sig.Params())
	results := toFieldList(pkg, sig.Results())
	if sig.Variadic() {
		n := len(params)
		if n == 0 {
			panic("TODO: toFuncType error")
		}
		toVariadic(params[n-1])
	}
	return &ast.FuncType{
		TypeParams: toFieldListX(pkg, sig.TypeParams()),
		Params:     &ast.FieldList{List: params},
		Results:    &ast.FieldList{List: results},
	}
}

func toUnionType(pkg *Package, t *types.Union) ast.Expr {
	var v ast.Expr
	n := t.Len()
	for i := 0; i < n; i++ {
		term := t.Term(i)
		typ := toType(pkg, term.Type())
		if term.Tilde() {
			typ = &ast.UnaryExpr{
				Op: token.TILDE,
				X:  typ,
			}
		}
		if n == 1 {
			return typ
		}
		if i == 0 {
			v = typ
		} else {
			v = &ast.BinaryExpr{
				X:  v,
				Op: token.OR,
				Y:  typ,
			}
		}
	}
	return v
}

type typeParamsSetter interface {
	SetTypeParams(tparams []*TypeParam)
}

func setTypeParams[T typeParamsSetter](pkg *Package, typ T, spec *ast.TypeSpec, tparams []*TypeParam) {
	typ.SetTypeParams(tparams)
	spec.TypeParams = toTypeParamsFieldList(pkg, tparams)
}

func toTypeParamsFieldList(pkg *Package, tparams []*TypeParam) *ast.FieldList {
	n := len(tparams)
	if n == 0 {
		return nil
	}
	flds := make([]*ast.Field, n)
	for i := 0; i < n; i++ {
		item := tparams[i]
		names := []*ast.Ident{ast.NewIdent(item.Obj().Name())}
		typ := toType(pkg, item.Constraint())
		flds[i] = &ast.Field{Names: names, Type: typ}
	}
	return &ast.FieldList{List: flds}
}

func interfaceIsImplicit(t *types.Interface) bool {
	return t.IsImplicit()
}

// ----------------------------------------------------------------------------

func (p *Package) Instantiate(orig types.Type, targs []types.Type, src ...ast.Node) types.Type {
	p.cb.ensureLoaded(orig)
	for _, targ := range targs {
		p.cb.ensureLoaded(targ)
	}
	ctxt := p.cb.ctxt
	if on, ok := CheckOverloadNamed(orig); ok {
		var first error
		for _, t := range on.Types {
			ret, err := types.Instantiate(ctxt, t, targs, true)
			if err == nil {
				return ret
			}
			if first == nil {
				first = err
			}
		}
		p.cb.handleCodeError(getPos(src), getEnd(src), first.Error())
		return types.Typ[types.Invalid]
	}
	if !isGenericType(orig) {
		p.cb.handleCodeErrorf(getPos(src), getEnd(src), "%v is not a generic type", orig)
		return types.Typ[types.Invalid]
	}
	ret, err := types.Instantiate(ctxt, orig, targs, true)
	if err != nil {
		p.cb.handleCodeError(getPos(src), getEnd(src), err.Error())
	}
	return ret
}

func inferFunc(pkg *Package, fn *internal.Elem, sig *types.Signature, targs []types.Type, args []*Element, flags InstrFlags) ([]types.Type, types.Type, error) {
	var tupleArg *Element
	if expanded := expandCallArgs(args, flags); expanded != nil {
		tupleArg, args = args[0], expanded
	}
	params, err := inferCallParams(pkg, fn, sig, args, flags)
	if err != nil {
		return nil, nil, err
	}
	params, args = inferValueArgs(params, args)
	tp := sig.TypeParams()
	n := tp.Len()
	tparams := make([]*types.TypeParam, n)
	for i := 0; i < n; i++ {
		tparams[i] = tp.At(i)
	}
	// Only separate arguments can be implicitly cast after inference.
	// When several typed arguments depend on one type parameter, infer from the first.
	if tupleArg == nil && pkg.implicitCast != nil && len(tparams) == 1 && len(args) > 1 {
		var index []int
		for i := 0; i < params.Len(); i++ {
			if typeparams.IsParameterized(tparams, params.At(i).Type()) && !isUntyped(pkg, args[i].Type) {
				index = append(index, i)
			}
		}
		if len(index) > 1 {
			params = types.NewTuple(params.At(index[0]))
			args = []*Element{args[index[0]]}
		}
	}
	var tupleExpr ast.Expr
	if tupleArg != nil {
		tupleExpr = inferenceExpr(tupleArg.Val)
	}
	xlist := make([]*operand, len(args))
	for i, arg := range args {
		expr := tupleExpr
		if tupleArg == nil {
			expr = inferenceExpr(arg.Val)
		}
		tt := arg.Type
		xlist[i] = &operand{
			mode: value,
			expr: expr,
			typ:  tt,
			val:  arg.CVal,
		}
	retry:
		switch t := tt.(type) {
		case *types.Slice:
			tt = t.Elem()
			goto retry
		case *inferFuncType:
			xlist[i].typ = t.typ
			if tp := t.typ.TypeParams(); tp != nil {
				for i := 0; i < tp.Len(); i++ {
					tparams = append(tparams, tp.At(i))
				}
			}
		case *types.Signature:
			if tp := t.TypeParams(); tp != nil {
				for i := 0; i < tp.Len(); i++ {
					tparams = append(tparams, tp.At(i))
				}
			}
		}
	}
	inferred, argErr, err := infer(pkg, fn.Val, tparams, targs, params, xlist)
	var typ types.Type
	if err == nil {
		typ, err = types.Instantiate(pkg.cb.ctxt, sig, inferred[:n], true)
	}
	if err != nil && tupleArg != nil {
		src := fn.Src
		if argErr && getSrcPos(tupleArg.Src).IsValid() {
			src = tupleArg.Src
		}
		err = inferCallError(pkg, src, err)
	}
	return inferred, typ, err
}

// inferValueArgs omits type expressions from inference. The instantiated signature
// determines whether each such expression can supply a reflect.Type value.
func inferValueArgs(params *types.Tuple, args []*Element) (*types.Tuple, []*Element) {
	for _, arg := range args {
		if _, ok := arg.Type.(*TypeType); ok {
			vars := make([]*types.Var, 0, len(args)-1)
			values := make([]*Element, 0, len(args)-1)
			for i, value := range args {
				if _, ok := value.Type.(*TypeType); !ok {
					vars = append(vars, params.At(i))
					values = append(values, value)
				}
			}
			return types.NewTuple(vars...), values
		}
	}
	return params, args
}

// inferCallParams matches one parameter to each inference operand.
func inferCallParams(pkg *Package, fn *internal.Elem, sig *types.Signature, args []*internal.Elem, flags InstrFlags) (*types.Tuple, error) {
	params := sig.Params()
	nargs, required := len(args), params.Len()
	ellipsis := flags&InstrFlagEllipsis != 0
	if ellipsis && !sig.Variadic() {
		return nil, fmt.Errorf("cannot use ... in call to non-variadic %s", exprString(fn.Val))
	}
	variadic := sig.Variadic() && !ellipsis
	if variadic {
		required--
	}
	if nargs < required || !variadic && nargs > required {
		fewOrMany := "not enough"
		if nargs > required {
			fewOrMany = "too many"
		}
		return nil, fmt.Errorf(
			"%s arguments in call to %s\n\thave (%v)\n\twant (%v)",
			fewOrMany, exprString(fn.Val), getTypes(args), getParamsTypes(params, sig.Variadic()))
	}
	for _, arg := range args {
		if err := checkCallArg(pkg, arg); err != nil {
			return nil, err
		}
	}
	if !variadic {
		return params, nil
	}

	last := params.At(required)
	elem := last.Type().(*types.Slice).Elem()
	variadicParam := types.NewParam(last.Pos(), last.Pkg(), last.Name(), elem)
	vars := make([]*types.Var, nargs)
	for i := range required {
		vars[i] = params.At(i)
	}
	for i := required; i < nargs; i++ {
		vars[i] = variadicParam
	}
	return types.NewTuple(vars...), nil
}

// ----------------------------------------------------------------------------
