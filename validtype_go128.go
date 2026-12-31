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
)

// ValidType verifies that typ does not contain a recursive type cycle.
// Go 1.28 no longer exposes Checker.validType to linkname, so this keeps the
// equivalent package-local check using the public go/types graph API.
func (pkg *Package) ValidType(typ *types.Named) {
	var path []*types.Named
	var visit func(types.Type) bool
	visit = func(t types.Type) bool {
		t = types.Unalias(t)
		switch t := t.(type) {
		case *types.Array:
			return visit(t.Elem())
		case *types.Struct:
			for i := 0; i < t.NumFields(); i++ {
				if !visit(t.Field(i).Type()) {
					return false
				}
			}
		case *types.Interface:
			for i := 0; i < t.NumEmbeddeds(); i++ {
				if !visit(t.EmbeddedType(i)) {
					return false
				}
			}
		case *types.Named:
			for _, p := range path {
				if types.Identical(p, t) {
					pkg.conf.HandleErr(fmt.Errorf("invalid recursive type: %s", t))
					return false
				}
			}
			path = append(path, t)
			ok := visit(t.Underlying())
			path = path[:len(path)-1]
			return ok
		}
		return true
	}
	visit(typ)
}
