// SPDX-License-Identifier: AGPL-3.0-only

package configurator

import (
	"flag"
	"os"
	"strings"
)

// The golden tests live in the apps module, but `go test ./... -update` passes
// the flag to every test binary in the module. Registering it in this shared
// dependency lets each app package accept it without affecting production
// binaries, which do not carry a .test suffix.
func init() {
	if strings.HasSuffix(os.Args[0], ".test") {
		flag.Bool("update", false, "rewrite golden files from the current output")
	}
}
