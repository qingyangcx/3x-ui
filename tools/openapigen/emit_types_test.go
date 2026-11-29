package main

import "testing"

// `number | null[]` parses as number OR an array of nulls; an array element
// that is a union must be parenthesised.
func TestTSTypeExprArrayOfUnion(t *testing.T) {
	nullableNumber := TypeRef{Kind: KindRef, Name: "nullable", Inner: &TypeRef{Kind: KindNumber}}
	tests := []struct {
		name string
		typ  TypeRef
		want string
	}{
		{"array of nullable", TypeRef{Kind: KindArray, Element: &nullableNumber}, "(number | null)[]"},
		{"array of union", TypeRef{Kind: KindArray, Element: &TypeRef{Kind: KindUnion, Variants: []TypeRef{{Kind: KindString}, {Kind: KindNumber}}}}, "(string | number)[]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tsTypeExpr(tc.typ); got != tc.want {
				t.Fatalf("tsTypeExpr = %q, want %q", got, tc.want)
			}
		})
	}
}
