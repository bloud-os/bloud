// SPDX-License-Identifier: AGPL-3.0-only

// Package timezone holds the instance clock setting: the IANA zone name the
// operator picks in Settings, and the value the reconciler reads when it builds
// a container spec.
//
// The settings row is the only copy. A Resolver reads it on demand, so there is
// no live value that can drift from what the operator saved.
//
// The zone reaches a container as the TZ environment variable, which is what
// the C library and most language runtimes read. Bloud states no zone until the
// operator sets one, so every image keeps its own default until then.
package timezone

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	// The embedded zone database is the fallback for a machine that runs
	// host-agent without /usr/share/zoneinfo. Without it a real zone name would
	// be rejected on a slim host, even though the container images that need it
	// each carry the zone themselves.
	_ "time/tzdata"
)

// EnvVar names the environment variable a container reads to pick its zone.
const EnvVar = "TZ"

// maxNameLen bounds a zone name. The longest IANA name is well under it, so a
// longer string is a typo or an attack rather than a zone.
const maxNameLen = 64

// localZone is the one name time.LoadLocation answers that names no zone. It
// means "this machine's own clock", which is not a choice the operator made.
const localZone = "Local"

// ErrEmpty reports that no zone was given. The caller decides whether that is a
// rejection or a request to clear the setting, so the package does not guess.
var ErrEmpty = errors.New("no timezone given")

// Parse validates an IANA zone name and returns it with surrounding space
// removed.
//
// It is the single gate on what may become the instance clock, in the same way
// hostset.ParsePublicURL is the gate on the address. The API calls it so a
// mistake is a 400 that names the problem, and the orchestrator calls it again
// because the intent queue is reachable from outside the API.
func Parse(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", ErrEmpty
	}
	if len(trimmed) > maxNameLen {
		return "", fmt.Errorf("timezone must be %d characters or fewer", maxNameLen)
	}
	// The shape is checked before the lookup. time.LoadLocation resolves a name
	// against the host's zone directory when one exists, so a name that carries
	// path syntax must never reach it.
	if !validName(trimmed) {
		return "", fmt.Errorf("%q is not a timezone name", name)
	}
	if trimmed == localZone {
		return "", fmt.Errorf("%q names the container's own clock, not a timezone", localZone)
	}
	if _, err := time.LoadLocation(trimmed); err != nil {
		return "", fmt.Errorf("unknown timezone %q", name)
	}
	return trimmed, nil
}

// validName reports whether name uses only the characters an IANA zone name
// uses: letters, digits, and the three marks in names such as Etc/GMT+2 and
// America/Port-au-Prince. Every separator must be a slash, and no segment may be
// empty, which is what rejects an absolute path, a trailing slash, and "..".
func validName(name string) bool {
	for _, segment := range strings.Split(name, "/") {
		if segment == "" {
			return false
		}
		for _, r := range segment {
			switch {
			case r >= 'a' && r <= 'z':
			case r >= 'A' && r <= 'Z':
			case r >= '0' && r <= '9':
			case r == '_' || r == '+' || r == '-':
			default:
				return false
			}
		}
	}
	return true
}

// Settings is the read side a Resolver needs. store.SettingsStore satisfies it;
// a test can hand over a map.
type Settings interface {
	Get(key string) (string, error)
}

// Resolver reports the instance clock from the settings row, on every read.
//
// There is no cached copy on purpose. The row is the setting, so a read cannot
// answer with a value the operator no longer has. The cost is one single-row
// lookup per container spec, which is cheaper than the bookkeeping a cache needs
// to stay honest.
//
// A nil *Resolver is a valid empty resolver, which is what lets a hand-built
// orchestrator run without a clock setting at all.
type Resolver struct {
	settings Settings
	key      string
	// fixed short-circuits the read for a caller that has no store: a test, or a
	// deployment that states a zone from the environment.
	fixed  *string
	logger *slog.Logger
}

// NewResolver reads the instance clock from the settings row named key.
func NewResolver(settings Settings, key string, logger *slog.Logger) *Resolver {
	return &Resolver{settings: settings, key: key, logger: logger}
}

// Fixed reports zone and reads nothing. An empty zone means Bloud states
// nothing and every image keeps its own default.
func Fixed(zone string) *Resolver {
	return &Resolver{fixed: &zone}
}

// Get returns the current zone, or "" when none is set. A stored name that no
// longer parses reports no zone rather than the bad string: an unresolvable TZ
// would go into every container the next pass builds.
func (r *Resolver) Get() string {
	if r == nil {
		return ""
	}
	if r.fixed != nil {
		return *r.fixed
	}
	if r.settings == nil {
		return ""
	}
	stored, err := r.settings.Get(r.key)
	if err != nil {
		r.log().Warn("could not read the stored timezone, stating no zone", "error", err)
		return ""
	}
	if stored == "" {
		return ""
	}
	zone, err := Parse(stored)
	if err != nil {
		r.log().Warn("stored timezone is not a valid zone, stating no zone",
			"timezone", stored, "error", err)
		return ""
	}
	return zone
}

// log returns the logger to report a bad stored value with.
func (r *Resolver) log() *slog.Logger {
	if r.logger == nil {
		return slog.Default()
	}
	return r.logger
}
