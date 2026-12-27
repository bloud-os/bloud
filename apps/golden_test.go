// SPDX-License-Identifier: AGPL-3.0-only

package apps

import (
	"flag"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/apps/configtest"
)

func init() {
	flag.Bool("update", false, "rewrite golden files from the current output")
}

// TestConformanceGolden pins every conformance node's PreStart output under
// apps/<app>/testdata/golden/<node>/. Run with -update to regenerate the tree,
// then review the diff.
func TestConformanceGolden(t *testing.T) {
	RegisterAll()

	for _, spec := range conformanceTable {
		spec := spec
		t.Run(spec.Node, func(t *testing.T) {
			md := configtest.LoadMetadata(t, spec.Dir)
			tc := configtest.Case{
				Node:         spec.Node,
				Metadata:     md,
				State:        stateForSpec(spec),
				Preseed:      spec.Preseed,
				AllowRemover: spec.OwnsTeardown,
				GoldenNode:   filepath.Join(spec.Dir, "testdata", "golden", spec.Node),
			}
			configtest.AssertGolden(t, tc)
		})
	}
}
