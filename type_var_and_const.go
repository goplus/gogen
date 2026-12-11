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
	"go/ast"
	"go/token"
	"go/types"
	"log"

	"github.com/goplus/gogen/internal"
	"github.com/goplus/gogen/target"
)

// ----------------------------------------------------------------------------

// ConstStart starts a constant expression.
func (p *Package) ConstStart() *CodeBuilder {
	return &p.cb
}

// EndConst ends a constant expression.
func (p *CodeBuilder) EndConst() *Element {
	return p.stk.Pop()
}

// ----------------------------------------------------------------------------

// MethodToFunc:
//
//	(T).method
//	(*T).method
func (p *Package) MethodToFunc(typ types.Type, name string, src ...ast.Node) (ret *Element, err error) {
	cb := &p.cb
	_, err = cb.Typ(typ, src...).Member(name, 0, MemberFlagVal, src...)
	ret = cb.stk.Pop()
	return
}

// ----------------------------------------------------------------------------

type TyState int

const (
	TyStateUninited TyState = iota
	TyStateInited
	TyStateDeleted
)

// TypeDecl type
type TypeDecl struct {
	obj     *types.TypeName
	spec    *ast.TypeSpec
	tparams []*TypeParam
}

// SetComments sets associated documentation.
func (p *TypeDecl) SetComments(pkg *Package, doc *ast.CommentGroup) *TypeDecl {
	p.spec.Doc = doc
	pkg.setDoc(p.obj, doc)
	return p
}

// SetBodyComments sets the comments of the members of the type's body.
//
// fieldDocs[i] becomes the doc comment (ast.Field.Doc) of the i-th member,
// and fieldLineComments[i] becomes its trailing line comment
// (ast.Field.Comment). A nil entry means "no comment".
//
// Member order:
//   - struct: the order of the fields.
//   - interface: all embedded types first, then all methods.
//
// For interfaces, types.NewInterfaceType sorts methods and loses the
// caller's order, so it is recommended to build the interface with
// gogen.NewInterfaceType, which returns fieldDocs and fieldLineComments
// already aligned with the final member order.
//
// Neither slice needs to be as long as the member list; it may be shorter,
// in which case the remaining members have no comment. A slice longer than
// the member list is an error.
//
// SetBodyComments must be called after the type has been initialized
// (InitType). It returns the receiver so calls can be chained.
func (p *TypeDecl) SetBodyComments(pkg *Package, fieldDocs, fieldLineComments []*ast.CommentGroup) *TypeDecl {
	var flds *ast.FieldList
	switch t := p.spec.Type.(type) {
	case *ast.StructType:
		flds = t.Fields
	case *ast.InterfaceType:
		flds = t.Methods
	case nil:
		log.Panicln("SetBodyComments:", p.obj.Name(), "is not initialized (call InitType first)")
	default:
		log.Panicln("SetBodyComments:", p.obj.Name(), "is not a struct or interface type")
	}
	var list []*ast.Field
	if flds != nil {
		list = flds.List
	}
	if len(fieldDocs) > len(list) {
		log.Panicf("SetBodyComments: %s has %d members, but got %d field docs\n", p.obj.Name(), len(list), len(fieldDocs))
	}
	if len(fieldLineComments) > len(list) {
		log.Panicf("SetBodyComments: %s has %d members, but got %d field line comments\n", p.obj.Name(), len(list), len(fieldLineComments))
	}
	for i, fld := range list {
		fld.Doc, fld.Comment = nil, nil
		if i < len(fieldDocs) {
			fld.Doc = fieldDocs[i]
		}
		if i < len(fieldLineComments) {
			fld.Comment = fieldLineComments[i]
		}
	}
	return p
}

// ExplicitMethod is a method declared directly in an interface body,
// together with its comments.
type ExplicitMethod struct {
	Func         *types.Func
	Doc, Comment *ast.CommentGroup
}

// EmbeddedType is a type embedded in an interface body, together with
// its comments.
type EmbeddedType struct {
	Type         types.Type
	Doc, Comment *ast.CommentGroup
}

// NewInterfaceType is a replacement for types.NewInterfaceType that keeps
// comments attached to their members.
//
// It returns the interface along with the doc comments and line comments
// laid out in the interface's final member order (all embedded types
// first, then the methods in the order go/types gives them). The two
// slices can be passed directly to TypeDecl.SetBodyComments.
func NewInterfaceType(methods []ExplicitMethod, embeddeds []EmbeddedType) (
	iface *types.Interface, fieldDocs, fieldComments []*ast.CommentGroup) {
	funcs := make([]*types.Func, len(methods))
	for i, m := range methods {
		funcs[i] = m.Func
	}
	embeds := make([]types.Type, len(embeddeds))
	for i, e := range embeddeds {
		embeds[i] = e.Type
	}
	iface = types.NewInterfaceType(funcs, embeds).Complete()

	// go/types keeps embedded types in input order but sorts the methods,
	// so rebuild the comment slices in the interface's final member order:
	// all embedded types first, then all explicit methods. See toInterface
	// in ast.go, which lays out the ast.Field list the same way.
	n := iface.NumEmbeddeds() + iface.NumExplicitMethods()
	fieldDocs = make([]*ast.CommentGroup, n)
	fieldComments = make([]*ast.CommentGroup, n)
	idx := 0
	for i, ne := 0, iface.NumEmbeddeds(); i < ne; i, idx = i+1, idx+1 {
		// Embeddeds keep their input order, so embeddeds[i] matches.
		fieldDocs[idx] = embeddeds[i].Doc
		fieldComments[idx] = embeddeds[i].Comment
	}
	for i, nm := 0, iface.NumExplicitMethods(); i < nm; i, idx = i+1, idx+1 {
		// Methods are reordered, so match by the *types.Func pointer.
		fn := iface.ExplicitMethod(i)
		for _, m := range methods {
			if m.Func == fn {
				fieldDocs[idx] = m.Doc
				fieldComments[idx] = m.Comment
				break
			}
		}
	}
	return
}

// Type returns the named type of this type declaration. Don't call this method
// if the type is a type alias.
func (p *TypeDecl) Type() *types.Named {
	return p.EnsureNamed()
}

// EnsureNamed ensures that the type of this type declaration is a named type and
// returns it. If the type is not yet a named type, it will initialize it as a named
// type.
func (p *TypeDecl) EnsureNamed() *types.Named {
	t := p.obj.Type()
	if t == nil {
		named := types.NewNamed(p.obj, nil, nil)
		if len(p.tparams) != 0 {
			named.SetTypeParams(p.tparams)
		}
		return named
	}
	return t.(*types.Named)
}

// State checkes state of this type.
// If Delete is called, it returns TyStateDeleted.
// If InitType is called (but not deleted), it returns TyStateInited.
// Otherwise it returns TyStateUninited.
func (p *TypeDecl) State() TyState {
	spec := p.spec
	if spec.Name != nil {
		if spec.Type != nil {
			return TyStateInited
		}
		return TyStateUninited
	}
	return TyStateDeleted
}

// Delete deletes this type.
// NOTE: It panics if you call InitType after Delete.
func (p *TypeDecl) Delete() {
	p.spec.Name = nil
}

// Inited checkes if InitType is called or not.
// Will panic if this type is deleted (please use State to check).
func (p *TypeDecl) Inited() bool {
	return p.spec.Type != nil
}

// InitType initializes an uncompleted (named) type.
//
// The type parameters, if any, are bound when the TypeDecl is created by
// NewType, so InitType only needs the underlying type. See NewType.
func (p *TypeDecl) InitType(pkg *Package, typ types.Type) *types.Named {
	if debugInstr {
		log.Println("InitType", p.obj.Name(), typ)
	}
	spec := p.spec
	if spec.Type != nil {
		log.Panicln("TODO: type already defined -", typ)
	}
	var named *types.Named
	pkg.cb.atScope(p.obj.Parent(), func() {
		spec.Type = toType(pkg, typ)
		switch t := typ.(type) {
		case *types.Named:
			typ = pkg.cb.getUnderlying(t)
		case *types.Alias:
			typ = t.Underlying()
		}
		named = p.Type()
		named.SetUnderlying(typ)
		if len(p.tparams) != 0 {
			spec.TypeParams = toTypeParamsFieldList(pkg, p.tparams)
		}
	})
	return named
}

// AliasType turns this type declaration into a type alias of typ (e.g.
// `type Foo[T any] = Bar[T]`). The type parameters, if any, are bound when the
// TypeDecl is created by NewType, mirroring InitType. See NewType.
func (p *TypeDecl) AliasType(pkg *Package, typ types.Type) *types.Alias {
	if debugInstr {
		log.Println("AliasType", p.obj.Name(), typ)
	}
	spec := p.spec
	if spec.Type != nil {
		log.Panicln("TODO: type already defined -", typ)
	}
	spec.Assign = 1 // mark the TypeSpec as an alias (`type Name = typ`)
	var ret *types.Alias
	pkg.cb.atScope(p.obj.Parent(), func() {
		spec.Type = toType(pkg, typ)
		ret = types.NewAlias(p.obj, typ)
		if len(p.tparams) != 0 {
			ret.SetTypeParams(p.tparams)
			spec.TypeParams = toTypeParamsFieldList(pkg, p.tparams)
		}
	})
	return ret
}

// ----------------------------------------------------------------------------

// TypeDefs represents a type declaration block.
type TypeDefs struct {
	decl  *typeDecl
	scope *types.Scope
	pkg   *Package
}

// Pkg returns the package instance.
func (p *TypeDefs) Pkg() *Package {
	return p.pkg
}

// SetComments sets associated documentation.
func (p *TypeDefs) SetComments(doc *ast.CommentGroup) *TypeDefs {
	p.decl.Doc = doc
	return p
}

// NewType creates a new type (which need to call InitType or AliasType later).
//
// The type parameters (if any) are bound to the type up front, so by the time
// the member/underlying type is built the declared type already carries its
// type parameters. This lets a definition refer back to itself with type
// arguments (e.g. a CRTP-style base `type T[P any] struct { Base[T[P]] }`).
func (p *TypeDefs) NewType(name string, tparams []*TypeParam, src ...ast.Node) *TypeDecl {
	if debugInstr {
		log.Println("NewType", name, tparams)
	}
	return p.pkg.doNewType(p, getPos(src), getEnd(src), name, tparams)
}

// Complete checks type declarations & marks completed.
func (p *TypeDefs) Complete() {
	decl := p.decl
	specs := decl.Specs
	if len(specs) == 1 && decl.Doc == nil {
		if spec := specs[0].(*ast.TypeSpec); spec.Doc != nil {
			decl.Doc, spec.Doc = spec.Doc, nil
		}
	}
	for i, spec := range specs {
		v := spec.(*ast.TypeSpec)
		if v.Name == nil || v.Type == nil {
			for j := i + 1; j < len(specs); j++ {
				v = specs[j].(*ast.TypeSpec)
				if v.Name != nil && v.Type != nil {
					specs[i] = v
					i++
				}
			}
			decl.Specs = specs[:i]
			return
		}
	}
}

// ----------------------------------------------------------------------------

// NewType creates a new type (which need to call InitType later).
//
// Deprecated: use NewTypeDefs instead.
func (p *Package) NewType(name string, src ...ast.Node) *TypeDecl {
	return p.NewTypeDefs().NewType(name, nil, src...)
}

// NewTypeDefs starts a type declaration block.
func (p *Package) NewTypeDefs() *TypeDefs {
	decl := &typeDecl{}
	decl.Tok = token.TYPE
	p.file.appendTypeDecl(decl)
	return &TypeDefs{decl: decl, scope: p.Types.Scope(), pkg: p}
}

// NewTypeDefs starts a type declaration block.
func (p *CodeBuilder) NewTypeDefs() *TypeDefs {
	ret, defineHere := p.NewTypeDecls()
	defineHere()
	return ret
}

// NewTypeDecls starts a type declaration block but delay to define it.
func (p *CodeBuilder) NewTypeDecls() (ret *TypeDefs, defineHere func()) {
	pkg, scope := p.pkg, p.current.scope
	decl := &typeDecl{}
	decl.Tok = token.TYPE
	return &TypeDefs{decl: decl, scope: scope, pkg: pkg}, func() {
		if scope == pkg.Types.Scope() {
			pkg.file.appendTypeDecl(decl)
		} else {
			emitTypeDeclStmt(p, decl)
		}
	}
}

func (p *Package) doNewType(tdecl *TypeDefs, pos, end token.Pos, name string, tparams []*TypeParam) *TypeDecl {
	scope := tdecl.scope
	// Create the type name with no type yet: whether this declaration becomes a
	// named type or a type alias is decided later by InitType/AliasType, which
	// bind the type name accordingly. The named type (and its type parameters)
	// is created lazily by TypeDecl.typeNamed. See NewType.
	typName := types.NewTypeName(pos, p.Types, name, nil)
	if old := scope.Insert(typName); old != nil {
		oldPos := p.cb.fset.Position(old.Pos())
		p.cb.panicCodeErrorf(
			pos, end, "%s redeclared in this block\n\tprevious declaration at %v", name, oldPos)
	}
	decl := tdecl.decl
	spec := &ast.TypeSpec{Name: &ast.Ident{Name: name}}
	decl.Specs = append(decl.Specs, spec)
	if scope != p.Types.Scope() {
		if p.file.localTypeSpecs == nil {
			p.file.localTypeSpecs = make(map[*types.TypeName]*ast.TypeSpec)
		}
		p.file.localTypeSpecs[typName] = spec
	}
	p.useName(name)
	return &TypeDecl{obj: typName, spec: spec, tparams: tparams}
}

// ----------------------------------------------------------------------------

// ValueDecl type
type ValueDecl struct {
	names []string
	typ   types.Type
	old   codeBlock
	oldv  *ValueDecl
	scope *types.Scope
	vals  *[]target.Expr
	tok   token.Token
	pos   token.Pos
	at    int // commitStmt(at)

	deferredVars bool
	setTyper
}

// Inited checkes if `InitStart` is called or not.
func (p *ValueDecl) Inited() bool {
	return p.oldv != nil
}

// InitStart initializes a uninitialized variable or constant.
func (p *ValueDecl) InitStart(pkg *Package) *CodeBuilder {
	p.oldv, pkg.cb.valDecl = pkg.cb.valDecl, p
	p.old = pkg.cb.startInitExpr(p)
	return &pkg.cb
}

func (p *ValueDecl) Ref(name string) Ref {
	return p.scope.Lookup(name)
}

// End is provided for internal usage.
// Don't call it at any time. Please use (*CodeBuilder).EndInit instead.
func (p *ValueDecl) End(cb *CodeBuilder, src ast.Node) {
	fatal("don't call End(), please use EndInit() instead")
}

func (p *ValueDecl) resetInit(cb *CodeBuilder) *ValueDecl {
	cb.endInitExpr(p.old)
	if p.at >= 0 {
		cb.commitStmt(p.at) // to support inline call, we must emitStmt at ResetInit stage
	}
	p.finishVarScope(cb.pkg, false)
	return p.oldv
}

func checkTuple(t **types.Tuple, typ types.Type) (ok bool) {
	*t, ok = typ.(*types.Tuple)
	return
}

func (p *ValueDecl) endInit(cb *CodeBuilder, arity int) *ValueDecl {
	n := len(p.names)
	/* NOTE(xsw): Remove auto-unpacking (https://github.com/goplus/xgo/issues/2538)
	if arity == 1 && n > 1 {
		arity = cb.tryUnpackTuple(n)
	} */
	rets := cb.stk.GetArgs(arity)
	initialized := false
	defer func() {
		cb.stk.PopN(arity)
		cb.endInitExpr(p.old)
		if p.at >= 0 {
			commitAssignStmt(cb, p) // to support inline call, we must emitStmt at EndInit stage
		}
		p.finishVarScope(cb.pkg, initialized)
	}()
	var t *types.Tuple
	var values []target.Expr
	if arity == 1 && checkTuple(&t, rets[0].Type) {
		if n != t.Len() {
			caller := getCaller(rets[0])
			cb.panicCodeErrorf(
				p.pos, p.pos, "assignment mismatch: %d variables but %s returns %d values", n, caller, t.Len())
		}
		*p.vals = []target.Expr{rets[0].Val}
		rets = make([]*internal.Elem, n)
		for i := 0; i < n; i++ {
			rets[i] = &internal.Elem{Type: t.At(i).Type()}
		}
	} else if n != arity {
		if p.tok == token.CONST {
			if n > arity {
				cb.panicCodeError(p.pos, p.pos, "missing value in const declaration")
			}
			cb.panicCodeError(p.pos, p.pos, "extra expression in const declaration")
		}
		cb.panicCodeErrorf(p.pos, p.pos, "assignment mismatch: %d variables but %d values", n, arity)
	} else {
		values = make([]target.Expr, arity)
		for i, ret := range rets {
			values[i] = ret.Val
		}
		*p.vals = values
	}
	pkg, typ := cb.pkg, p.typ
	if typ != nil {
		for i, ret := range rets {
			if err := matchType(pkg, ret, typ, "assignment"); err != nil {
				panic(err)
			}
			if values != nil { // ret.Val may be changed
				values[i] = ret.Val
			}
		}
	}
	for i, name := range p.names {
		if name == "_" && p.tok != token.CONST {
			continue
		}
		if name != "_" {
			pkg.useName(name)
		}
		if p.tok == token.CONST {
			tv := rets[i]
			tvType := typ
			if tvType == nil {
				tvType = tv.Type
			}
			cval := tv.CVal
			if isNumeric(cb, tvType) {
				var err error
				if cval, err = convertConst(pkg, tvType, tv); err != nil {
					panic(err)
				}
			}
			if cval == nil {
				src, _, _ := cb.loadExpr(tv.Src)
				cb.panicCodeErrorf(
					p.pos, p.pos, "const initializer %s is not a constant", src)
			}
			if name == "_" {
				continue
			}
			if old := p.scope.Insert(types.NewConst(p.pos, pkg.Types, name, tvType, cval)); old != nil {
				oldpos := cb.fset.Position(old.Pos())
				cb.panicCodeErrorf(
					p.pos, p.pos, "%s redeclared in this block\n\tprevious declaration at %v", name, oldpos)
			}
		} else if typ == nil {
			var retType = rets[i].Type
			var parg *Element
			if values != nil {
				parg = &Element{Type: retType, Val: values[i]}
			}
			retType = DefaultConv(pkg, retType, parg)
			if values != nil {
				values[i] = parg.Val
			}
			p.setType(i, name, retType)
			if old := p.scope.Insert(types.NewVar(p.pos, pkg.Types, name, retType)); old != nil {
				if p.tok != token.DEFINE {
					oldpos := cb.fset.Position(old.Pos())
					cb.panicCodeErrorf(
						p.pos, p.pos, "%s redeclared in this block\n\tprevious declaration at %v", name, oldpos)
				}
				if err := matchType(pkg, rets[i], old.Type(), "assignment"); err != nil {
					panic(err)
				}
			}
		}
	}
	initialized = true
	return p.oldv
}

// VarDecl type
type VarDecl = ValueDecl

// finishVarScope makes typed local variables visible after their initializer.
// During recovery, conflicting names keep their existing bindings.
func (p *ValueDecl) finishVarScope(pkg *Package, reportRedecl bool) {
	if p.deferredVars {
		p.deferredVars = false
		p.declareTypedVars(pkg, reportRedecl)
	}
}

// declareTypedVars inserts variables with an explicit type into their scope.
func (p *ValueDecl) declareTypedVars(pkg *Package, reportRedecl bool) {
	for _, name := range p.names {
		if name == "_" {
			continue
		}
		if old := p.scope.Insert(types.NewVar(p.pos, pkg.Types, name, p.typ)); old != nil && reportRedecl {
			allowRedecl := pkg.allowRedecl && p.scope == pkg.Types.Scope()
			if !(allowRedecl && types.Identical(old.Type(), p.typ)) { // for c2go
				pkg.cb.panicVarRedecl(name, p.pos, old.Pos())
			}
		}
	}
}

// checkLocalVarNames diagnoses redeclarations before compiling an initializer.
func (p *CodeBuilder) checkLocalVarNames(scope *types.Scope, pos token.Pos, names []string) {
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "_" {
			continue
		}
		if old := scope.Lookup(name); old != nil {
			p.panicVarRedecl(name, pos, old.Pos())
		}
		if _, ok := seen[name]; ok {
			p.panicVarRedecl(name, pos, pos)
		}
		seen[name] = struct{}{}
	}
}

// panicVarRedecl reports two variable declarations in the same scope.
func (p *CodeBuilder) panicVarRedecl(name string, pos, prev token.Pos) {
	p.panicCodeErrorf(pos, pos, "%s redeclared in this block\n\tprevious declaration at %v", name, p.fset.Position(prev))
}

// newVarDecl creates a variable declaration and handles when typed names enter its scope.
func (p *Package) newVarDecl(
	spec ValueAt, scope *types.Scope, pos token.Pos, typ types.Type, hasInit bool, names ...string) *VarDecl {
	deferred := typ != nil && hasInit && scope != p.Types.Scope()
	if deferred {
		p.cb.checkLocalVarNames(scope, pos, names)
	}
	decl := p.newValueDecl(spec, scope, pos, token.VAR, typ, names...)
	decl.deferredVars = deferred
	if typ != nil && !deferred {
		decl.declareTypedVars(p, true)
	}
	return decl
}

func (p *Package) newValueDecl(
	spec ValueAt, scope *types.Scope, pos token.Pos, tok token.Token, typ types.Type, names ...string) *ValueDecl {
	n := len(names)
	if tok == token.DEFINE { // a, b := expr
		noNewVar := true
		nameIdents := make([]target.Expr, n)
		for i, name := range names {
			nameIdents[i] = ident(name)
			if noNewVar && scope.Lookup(name) == nil {
				noNewVar = false
			}
		}
		if noNewVar {
			p.cb.handleCodeError(pos, pos, "no new variables on left side of :=")
		}
		stmt := &target.AssignStmt{Tok: token.DEFINE, Lhs: nameIdents}
		at := p.cb.startStmtAt(stmt)
		return &ValueDecl{names: names, tok: tok, pos: pos, scope: scope, vals: &stmt.Rhs, at: at}
	} else if tok == token.CONST && len(names) == 1 && isXGooConst(names[0]) { // XGoo_XXX
		p.isXGoPkg = true
	}
	// var a, b = expr
	// const a, b = expr
	if typ != nil {
		p.cb.atScope(scope, func() {
			spec.Type = toType(p, typ)
		})
	}
	nameIdents := make([]*ast.Ident, n)
	for i, name := range names {
		nameIdents[i] = &ast.Ident{Name: name}
	}
	spec.Names = nameIdents
	return &ValueDecl{
		typ: typ, names: names, tok: tok, pos: pos, scope: scope, vals: &spec.Values, at: spec.at, setTyper: spec.setTyper}
}

func (p *Package) newValueDefs(scope *types.Scope, tok token.Token) *valueDefs {
	at := -1
	decl := &valDecl{}
	decl.Tok = tok
	if scope == p.Types.Scope() {
		p.file.appendValDecl(decl)
	} else {
		at = startValDeclStmtAt(&p.cb, decl)
	}
	return &valueDefs{pkg: p, scope: scope, decl: decl, at: at}
}

func (p *CodeBuilder) valueDefs(tok token.Token) *valueDefs {
	at := -1
	decl := &valDecl{}
	decl.Tok = tok
	pkg, scope := p.pkg, p.current.scope
	if scope == pkg.Types.Scope() {
		pkg.file.appendValDecl(decl)
	} else {
		at = startValDeclStmtAt(p, decl)
	}
	return &valueDefs{pkg: pkg, scope: scope, decl: decl, at: at}
}

// NewConstStart creates constants with names.
//
// Deprecated: Use NewConstDefs instead.
func (p *Package) NewConstStart(scope *types.Scope, pos token.Pos, typ types.Type, names ...string) *CodeBuilder {
	if debugInstr {
		log.Println("NewConst", names)
	}
	at := p.newValueDefs(scope, token.CONST).NewPos()
	return p.newValueDecl(at, scope, pos, token.CONST, typ, names...).InitStart(p)
}

// NewConstDefs starts a constant declaration block.
func (p *Package) NewConstDefs(scope *types.Scope) *ConstDefs {
	if debugInstr {
		log.Println("NewConstDefs")
	}
	return &ConstDefs{valueDefs: *p.newValueDefs(scope, token.CONST)}
}

// NewVar starts a var declaration block and creates uninitialized variables with
// specified `typ` (can be nil) and `names`.
//
// Deprecated: This is a shortcut for creating variables. `NewVarDefs` is more powerful and
// more recommended.
func (p *Package) NewVar(pos token.Pos, typ types.Type, names ...string) *VarDecl {
	return p.NewVarEx(p.Types.Scope(), pos, typ, names...)
}

// NewVarEx starts a var declaration block and creates uninitialized variables with
// specified `typ` (can be nil) and `names`.
//
// Deprecated: This is a shortcut for creating variables. `NewVarDefs` is more powerful and
// more recommended.
func (p *Package) NewVarEx(scope *types.Scope, pos token.Pos, typ types.Type, names ...string) *VarDecl {
	if debugInstr {
		log.Println("NewVar", names)
	}
	at := p.newValueDefs(scope, token.VAR).NewPos()
	return p.newVarDecl(at, scope, pos, typ, false, names...)
}

// NewVarStart creates variables with specified `typ` (can be nil) and `names` and starts
// to initialize them. You should call `CodeBuilder.EndInit` to end initialization.
//
// Deprecated: This is a shortcut for creating variables. `NewVarDefs` is more powerful and more
// recommended.
func (p *Package) NewVarStart(pos token.Pos, typ types.Type, names ...string) *CodeBuilder {
	return p.NewVar(pos, typ, names...).InitStart(p)
}

// NewVarDefs starts a var declaration block.
func (p *Package) NewVarDefs(scope *types.Scope) *VarDefs {
	if debugInstr {
		log.Println("NewVarDefs")
	}
	return &VarDefs{*p.newValueDefs(scope, token.VAR)}
}

// ----------------------------------------------------------------------------

// ClassDefs represents a classfile fields declaration block. It manages field
// definitions and optionally generates an XGo_Init method for field initialization.
// Use Package.ClassDefsStart to create a ClassDefs instance and call End() when done.
type ClassDefs struct {
	addFld func(idx int, name string, typ types.Type, embed bool)
	recv   *types.Var
	pkg    *Package
	cb     *CodeBuilder // not nil if XGo_Init exists
}

func callInitExpr(cb *CodeBuilder, fn F) {
	var n int
	defer func() {
		if n == 0 {
			cb.ResetInit()
		}
	}()
	n = fn(cb)
	cb.EndInit(n)
}

// End ends a classfile fields declaration block.
func (p *ClassDefs) End(src ...ast.Node) {
	if cb := p.cb; cb != nil {
		p.cb = nil
		if debugInstr {
			log.Println("ClassDefsEnd")
		}
		cb.Val(p.recv).Return(1).
			End(src...)
	}
}

// ClassDefsStart starts a classfile fields declaration block.
//
// The addFld callback is invoked for each field added via NewAndInit:
//   - idx: field index within the current NewAndInit call
//   - name: field name (or type name for embedded fields)
//   - typ: field type
//   - embed: true if this is an embedded field
//
// recv is the receiver variable for the generated XGo_Init method.
//
// Should call (*ClassDefs).End() to end it.
func (p *Package) ClassDefsStart(
	recv *types.Var,
	addFld func(idx int, name string, typ types.Type, embed bool),
) *ClassDefs {
	if debugInstr {
		log.Println("ClassDefsStart")
	}
	return &ClassDefs{addFld: addFld, recv: recv, pkg: p}
}

// ----------------------------------------------------------------------------

type ValueAt struct {
	*valueSpec
	setTyper
	at int
}

type valueDefs struct {
	decl  *valDecl
	scope *types.Scope
	pkg   *Package
	at    int
}

func (p *valueDefs) NewPos() ValueAt {
	spec, setter := newValueSpec(p.pkg, p.decl)
	return ValueAt{spec, setter, p.at}
}

// VarDefs represents a var declaration block.
type VarDefs struct {
	valueDefs
}

// SetComments sets associated documentation.
func (p *VarDefs) SetComments(doc *ast.CommentGroup) *VarDefs {
	p.decl.Doc = doc
	return p
}

// New creates uninitialized variables with specified `typ` (can be nil) and `names`.
func (p *VarDefs) New(pos token.Pos, typ types.Type, names ...string) *VarDecl {
	return p.NewAt(p.NewPos(), pos, typ, names...)
}

// NewAt creates uninitialized variables with specified `typ` (can be nil) and `names`.
func (p *VarDefs) NewAt(at ValueAt, pos token.Pos, typ types.Type, names ...string) *VarDecl {
	if debugInstr {
		log.Println("NewVar", names)
	}
	return p.pkg.newVarDecl(at, p.scope, pos, typ, false, names...)
}

// NewAndInit creates variables with specified `typ` (can be nil) and `names`, and
// initializes them by `fn` (can be nil).
func (p *VarDefs) NewAndInit(fn F, pos token.Pos, typ types.Type, names ...string) {
	if debugInstr {
		log.Println("NewAndInit", names)
	}
	decl := p.pkg.newVarDecl(p.NewPos(), p.scope, pos, typ, fn != nil, names...)
	if fn != nil {
		cb := decl.InitStart(p.pkg)
		callInitExpr(cb, fn)
	}
}

// Delete deletes an uninitialized variable who was created by `New`.
// If the variable is initialized, it fails to delete and returns `syscall.EACCES`.
// If the variable is not found, it returns `syscall.ENOENT`.
func (p *VarDefs) Delete(name string) error {
	return deleteValueSpec(p.decl, name)
}

// ----------------------------------------------------------------------------

// F represents an initialization callback for constants/variables.
type F = func(cb *CodeBuilder) int

// ConstDefs represents a const declaration block.
type ConstDefs struct {
	valueDefs
	typ types.Type
	F   F
}

func constInitFn(cb *CodeBuilder, iotav int, fn F) int {
	oldv := cb.iotav
	cb.iotav = iotav
	defer func() {
		cb.iotav = oldv
	}()
	return fn(cb)
}

// SetComments sets associated documentation.
func (p *ConstDefs) SetComments(doc *ast.CommentGroup) *ConstDefs {
	p.decl.Doc = doc
	return p
}

// New creates constants with specified `typ` (can be nil) and `names`.
// The values of the constants are given by the callback `fn`.
func (p *ConstDefs) New(fn F, iotav int, pos token.Pos, typ types.Type, names ...string) *ConstDefs {
	return p.NewAt(p.NewPos(), fn, iotav, pos, typ, names...)
}

// NewAt creates constants with specified `typ` (can be nil) and `names`.
// The values of the constants are given by the callback `fn`.
func (p *ConstDefs) NewAt(at ValueAt, fn F, iotav int, pos token.Pos, typ types.Type, names ...string) *ConstDefs {
	if debugInstr {
		log.Println("NewConst", names, iotav)
	}
	pkg := p.pkg
	cb := pkg.newValueDecl(at, p.scope, pos, token.CONST, typ, names...).InitStart(pkg)
	n := constInitFn(cb, iotav, fn)
	cb.EndInit(n)
	p.F, p.typ = fn, typ
	return p
}

// Next creates constants with specified `names`.
// The values of the constants are given by the callback `fn` which is
// specified by the last call to `New`.
func (p *ConstDefs) Next(iotav int, pos token.Pos, names ...string) *ConstDefs {
	return p.NextAt(p.NewPos(), p.F, iotav, pos, names...)
}

// NextAt creates constants with specified `names`.
// The values of the constants are given by the callback `fn`.
func (p *ConstDefs) NextAt(at ValueAt, fn F, iotav int, pos token.Pos, names ...string) *ConstDefs {
	pkg := p.pkg
	cb := pkg.CB()
	n := constInitFn(cb, iotav, fn)
	if len(names) != n {
		if len(names) < n {
			cb.panicCodeError(pos, pos, "extra expression in const declaration")
		}
		cb.panicCodeError(pos, pos, "missing value in const declaration")
	}

	ret := cb.stk.GetArgs(n)
	defer cb.stk.PopN(n)

	idents := make([]*ast.Ident, n)
	for i, name := range names {
		typ := p.typ
		if typ == nil {
			typ = ret[i].Type
		}
		cval := ret[i].CVal
		if isNumeric(cb, typ) {
			var err error
			if cval, err = convertConst(pkg, typ, ret[i]); err != nil {
				panic(err)
			}
		}
		if cval == nil {
			src, _, _ := cb.loadExpr(ret[i].Src)
			cb.panicCodeErrorf(pos, pos, "const initializer %s is not a constant", src)
		}
		if name != "_" {
			if old := p.scope.Insert(types.NewConst(pos, pkg.Types, name, typ, cval)); old != nil {
				oldpos := cb.fset.Position(old.Pos())
				cb.panicCodeErrorf(
					pos, pos, "%s redeclared in this block\n\tprevious declaration at %v", name, oldpos)
			}
		}
		idents[i] = &ast.Ident{Name: name}
	}
	at.Names = idents
	return p
}

// ----------------------------------------------------------------------------
