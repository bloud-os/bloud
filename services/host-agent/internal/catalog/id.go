// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import "regexp"

// catalogIDPattern is the shape a catalog ID has: lowercase alphanumerics and
// hyphens, starting with an alphanumeric. The name reaches filesystem paths
// and rendered pages, so it is validated against what an ID can actually be
// rather than screened for characters that look dangerous. An allowlist of
// the real shape closes traversal, encoded traversal, and anything that is
// not an app, in one rule.
var catalogIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidID reports whether name has the shape of a catalog ID.
func ValidID(name string) bool {
	return catalogIDPattern.MatchString(name)
}
