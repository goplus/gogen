//go:build go1.28
// +build go1.28

package gogen

import (
	"go/token"
	"go/types"
	"strings"
	"testing"
)

func TestValidTypeGo128UnionAndGenericCycles(t *testing.T) {
	var errs []error
	conf := &Config{HandleErr: func(err error) { errs = append(errs, err) }}
	pkg := NewPackage("", "validtype", conf)

	// Exercise the union branch through a named type's in-memory graph.
	a := types.NewNamed(types.NewTypeName(token.NoPos, pkg.Types, "A", nil), nil, nil)
	b := types.NewNamed(types.NewTypeName(token.NoPos, pkg.Types, "B", nil), nil, nil)
	a.SetUnderlying(types.NewUnion([]*types.Term{types.NewTerm(false, b)}))
	b.SetUnderlying(types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, pkg.Types, "A", a, true),
	}, nil))
	pkg.ValidType(a)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "A refers to B") {
		t.Fatalf("union cycle error = %v", errs)
	}

	// An instantiated generic type must resolve its type parameters while it
	// walks the origin's underlying type.
	p := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "P", nil), types.NewInterfaceType(nil, nil))
	g := types.NewNamed(types.NewTypeName(token.NoPos, pkg.Types, "G", nil), nil, nil)
	g.SetTypeParams([]*types.TypeParam{p})
	g.SetUnderlying(types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, pkg.Types, "Value", p, false),
	}, nil))
	inst, err := types.Instantiate(nil, g, []types.Type{types.Typ[types.Int]}, true)
	if err != nil {
		t.Fatal(err)
	}
	before := len(errs)
	pkg.ValidType(inst.(*types.Named))
	if len(errs) != before {
		t.Fatalf("valid generic instance reported errors: %v", errs[before:])
	}

	// A generic origin that embeds itself is recursive for every instance.
	r := types.NewNamed(types.NewTypeName(token.NoPos, pkg.Types, "R", nil), nil, nil)
	rp := types.NewTypeParam(types.NewTypeName(token.NoPos, pkg.Types, "P", nil), types.NewInterfaceType(nil, nil))
	r.SetTypeParams([]*types.TypeParam{rp})
	r.SetUnderlying(types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, pkg.Types, "Next", r, false),
	}, nil))
	rinst, err := types.Instantiate(nil, r, []types.Type{types.Typ[types.Int]}, true)
	if err != nil {
		t.Fatal(err)
	}
	before = len(errs)
	pkg.ValidType(rinst.(*types.Named))
	if len(errs) != before+1 {
		t.Fatalf("generic cycle errors = %v", errs[before:])
	}
}

func TestValidTypeGo128Diagnostic(t *testing.T) {
	for _, mode := range []string{"default", "callback"} {
		t.Run(mode, func(t *testing.T) {
			var reports []any
			var conf *Config
			if mode == "callback" {
				conf = &Config{HandleErr: func(err error) { reports = append(reports, err) }}
			}
			pkg := NewPackage("", "p", conf)
			pos := pkg.Fset.AddFile("cycle.go", -1, 16).Pos(5)
			a := types.NewNamed(types.NewTypeName(pos, pkg.Types, "A", nil), nil, nil)
			a.SetUnderlying(types.NewArray(a, 1))
			if mode == "default" {
				func() {
					defer func() { reports = append(reports, recover()) }()
					pkg.ValidType(a)
				}()
			} else {
				pkg.ValidType(a)
			}
			if len(reports) != 1 {
				t.Fatalf("got %d diagnostics, want 1", len(reports))
			}
			e, ok := reports[0].(types.Error)
			if !ok || e.Fset != pkg.Fset || e.Pos != pos || e.Msg != "invalid recursive type: A refers to itself" {
				t.Fatalf("unexpected diagnostic: %#v", reports[0])
			}
		})
	}
}
