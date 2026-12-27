// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateContractGolden = flag.Bool("update", false, "rewrite the contract registry golden file from the current table")

// TestContractRegistryGolden pins the whole contract vocabulary: each
// contract's name, secrets, value flags, and SatisfiedBy list. A change to any
// of them fails until the golden is regenerated and reviewed.
func TestContractRegistryGolden(t *testing.T) {
	path := filepath.Join("testdata", "contracts.golden")
	got, err := json.MarshalIndent(AllContracts(), "", "  ")
	if err != nil {
		t.Fatalf("marshal contracts: %v", err)
	}
	got = append(got, '\n')

	if *updateContractGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create golden directory: %v", err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("write contract golden: %v", err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read contract registry golden: %v; run\n"+
			"\tgo test ./internal/catalog -run TestContractRegistryGolden -update", err)
	}
	if bytes.Equal(want, got) {
		return
	}
	t.Errorf("contract registry differs from %s; run\n"+
		"\tgo test ./internal/catalog -run TestContractRegistryGolden -update\n"+
		"and review the diff:\n%s", filepath.ToSlash(path), contractGoldenDiff(path, want, got))
}

func contractGoldenDiff(path string, want, got []byte) string {
	wantLines := strings.SplitAfter(string(want), "\n")
	gotLines := strings.SplitAfter(string(got), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ (actual)\n@@ -1,%d +1,%d @@\n", filepath.ToSlash(path), len(wantLines), len(gotLines))
	for _, line := range wantLines {
		b.WriteString("-" + line)
		if !strings.HasSuffix(line, "\n") {
			b.WriteString("\n")
		}
	}
	for _, line := range gotLines {
		b.WriteString("+" + line)
		if !strings.HasSuffix(line, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}
