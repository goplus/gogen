//go:build go1.28
// +build go1.28

/*
 Copyright 2024 The XGo Authors (xgo.dev)
 Licensed under the Apache License, Version 2.0 (the "License");
*/

package gogen

import (
	"fmt"
	"go/types"
	"strings"
)

// ValidType verifies that typ does not expand indefinitely when its in-memory
// representation is followed. Go 1.28 no longer exposes Checker.validType to
// linkname, so this is the public-API equivalent of go/types' validation pass.
func (pkg *Package) ValidType(typ *types.Named) {
	if typ == nil {
		return
	}
	var path, nest []*types.Named
	pkg.validType128(typ, &nest, &path)
}

func (pkg *Package) validType128(typ types.Type, nest, path *[]*types.Named) bool {
	typ = types.Unalias(typ)
	if typ == nil {
		return true
	}

	switch t := typ.(type) {
	case *types.Array:
		return pkg.validType128(t.Elem(), nest, path)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if !pkg.validType128(t.Field(i).Type(), nest, path) {
				return false
			}
		}
	case *types.Union:
		for i := 0; i < t.Len(); i++ {
			if !pkg.validType128(t.Term(i).Type(), nest, path) {
				return false
			}
		}
	case *types.Interface:
		for i := 0; i < t.NumEmbeddeds(); i++ {
			if !pkg.validType128(t.EmbeddedType(i), nest, path) {
				return false
			}
		}
	case *types.Named:
		for _, enclosing := range *nest {
			if types.Identical(enclosing, t) {
				pkg.reportInvalidRecursiveType(t, *path)
				return false
			}
		}

		origin := t.Origin()
		*nest = append(*nest, t)
		*path = append(*path, t)
		ok := pkg.validType128(origin.Underlying(), nest, path)
		*nest = (*nest)[:len(*nest)-1]
		*path = (*path)[:len(*path)-1]
		return ok
	case *types.TypeParam:
		if len(*nest) == 0 {
			return true
		}
		inst := (*nest)[len(*nest)-1]
		params, args := inst.TypeParams(), inst.TypeArgs()
		if params == nil || args == nil {
			return true
		}
		for i := 0; i < params.Len() && i < args.Len(); i++ {
			if t == params.At(i) {
				// The argument is checked in the enclosing nest. Keeping the
				// current path preserves the complete cycle in the diagnostic.
				outer := (*nest)[:len(*nest)-1]
				ok := pkg.validType128(args.At(i), &outer, path)
				return ok
			}
		}
	}
	return true
}

func (pkg *Package) reportInvalidRecursiveType(t *types.Named, path []*types.Named) {
	start := len(path) - 1
	for i, p := range path {
		if types.Identical(p, t) {
			start = i
			break
		}
	}
	cycle := path[start:]
	parts := make([]string, 0, len(cycle))
	for _, p := range cycle {
		parts = append(parts, p.Obj().Name())
	}
	if len(parts) == 1 {
		parts = append(parts, parts[0])
	}
	msg := fmt.Sprintf("invalid recursive type: %s", strings.Join(parts, " refers to "))
	if pkg != nil && pkg.conf != nil && pkg.conf.HandleErr != nil {
		pkg.conf.HandleErr(fmt.Errorf("%s", msg))
	}
}
