// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestComputeEdgeState(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cutoff := 5 * time.Minute
	recent := now.Add(-time.Minute)
	old := now.Add(-6 * time.Minute)

	tests := []struct {
		name           string
		desired        string
		applied        string
		appliedAt      time.Time
		verifiedAt     time.Time
		verifyMismatch bool
		lastErr        string
		now            time.Time
		cutoff         time.Duration
		want           EdgeState
	}{
		{
			name:       "verified within cutoff",
			desired:    "hash-a",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateVerified,
		},
		{
			name:           "last error wins over mismatch",
			desired:        "hash-a",
			applied:        "hash-a",
			appliedAt:      recent,
			verifiedAt:     recent,
			verifyMismatch: true,
			lastErr:        "read-back failed",
			now:            now,
			cutoff:         cutoff,
			want:           EdgeStateFailed,
		},
		{
			name:      "last error wins over stale",
			desired:   "hash-b",
			applied:   "hash-a",
			appliedAt: recent,
			lastErr:   "apply failed",
			now:       now,
			cutoff:    cutoff,
			want:      EdgeStateFailed,
		},
		{
			name:           "mismatch without error drifts",
			desired:        "hash-a",
			applied:        "hash-a",
			appliedAt:      recent,
			verifiedAt:     recent,
			verifyMismatch: true,
			now:            now,
			cutoff:         cutoff,
			want:           EdgeStateDrifted,
		},
		{
			name:           "mismatch outranks stale",
			desired:        "hash-b",
			applied:        "hash-a",
			appliedAt:      recent,
			verifiedAt:     recent,
			verifyMismatch: true,
			now:            now,
			cutoff:         cutoff,
			want:           EdgeStateDrifted,
		},
		{
			name:       "desired differs from applied is stale",
			desired:    "hash-b",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateStale,
		},
		{
			name:       "stale outranks missing applied time",
			desired:    "hash-b",
			applied:    "hash-a",
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateStale,
		},
		{
			name:       "missing applied time is unknown",
			desired:    "hash-a",
			applied:    "hash-a",
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateUnknown,
		},
		{
			name:      "missing verified time is never verified",
			desired:   "hash-a",
			applied:   "hash-a",
			appliedAt: recent,
			now:       now,
			cutoff:    cutoff,
			want:      EdgeStateUnknown,
		},
		{
			name:       "verification past cutoff is unknown",
			desired:    "hash-a",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: old,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateUnknown,
		},
		{
			name:       "verification at cutoff is still verified",
			desired:    "hash-a",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: now.Add(-cutoff),
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateVerified,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeEdgeState(
				tc.desired, tc.applied, tc.appliedAt, tc.verifiedAt,
				tc.verifyMismatch, tc.lastErr, tc.now, tc.cutoff,
			)
			if got != tc.want {
				t.Fatalf("computeEdgeState() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestEdgeStateClosedSet pins the five edge state words. The wire encoding
// depends on these exact strings, so an added, removed, or renamed value must
// be a deliberate edit here, not an accident at a call site. The test reads
// the constant declarations from the package source so a sixth EdgeState
// constant fails even when this file is not edited.
func TestEdgeStateClosedSet(t *testing.T) {
	want := map[string]string{
		"EdgeStateFailed":   "failed",
		"EdgeStateDrifted":  "drifted",
		"EdgeStateStale":    "stale",
		"EdgeStateUnknown":  "unknown",
		"EdgeStateVerified": "verified",
	}

	declared := declaredEdgeStates(t)

	if len(declared) != len(want) {
		t.Fatalf("EdgeState has %d declared values, want exactly %d: %v", len(declared), len(want), declared)
	}
	for name, wire := range want {
		got, ok := declared[name]
		if !ok {
			t.Errorf("EdgeState constant %s is missing", name)
			continue
		}
		if got != wire {
			t.Errorf("EdgeState %s has wire value %q, want %q", name, got, wire)
		}
	}
	for name := range declared {
		if _, ok := want[name]; !ok {
			t.Errorf("EdgeState constant %s is not in the closed set", name)
		}
	}
}

func declaredEdgeStates(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	declared := map[string]string{}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if !isPackageGoFile(entry) {
			continue
		}
		name := entry.Name()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		collectFileEdgeStates(t, file, declared)
	}
	return declared
}

func isPackageGoFile(entry os.DirEntry) bool {
	name := entry.Name()
	return !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

func collectFileEdgeStates(t *testing.T, file *ast.File, declared map[string]string) {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		currentType := ""
		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			currentType = valueSpecTypeName(valueSpec, currentType)
			if currentType != "EdgeState" {
				continue
			}
			collectValueSpecEdgeStates(t, valueSpec, declared)
		}
	}
}

func valueSpecTypeName(spec *ast.ValueSpec, inherited string) string {
	if spec.Type == nil {
		return inherited
	}
	if ident, ok := spec.Type.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func collectValueSpecEdgeStates(t *testing.T, spec *ast.ValueSpec, declared map[string]string) {
	t.Helper()
	for i, ident := range spec.Names {
		if i >= len(spec.Values) {
			t.Errorf("EdgeState constant %s has no literal value", ident.Name)
			continue
		}
		lit, ok := spec.Values[i].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			t.Errorf("EdgeState constant %s must have a string literal value", ident.Name)
			continue
		}
		wire, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Errorf("EdgeState constant %s has invalid string literal: %v", ident.Name, err)
			continue
		}
		declared[ident.Name] = wire
	}
}
