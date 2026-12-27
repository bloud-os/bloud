// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

// Image garbage collection: the catalog-aware reclaim pass.
//
// A catalog pin bump pulls a new image and leaves the old tagged image on
// disk, and `podman system prune` cannot reach a tagged image, so the store
// grows on every bump with no reclaim path (tech-debt item 53). The
// collector is the orchestrator's: it is the only component that knows the
// image set every installed app declares (resource lifecycle review,
// section 7). It runs at the end of every convergence drive, and the
// self-healing timer gives it its idle cadence. The pass is cheap, a
// handful of local socket calls; only the deletions are expensive, and
// they happen at most once per candidate, after the grace period.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
)

// DefaultImageGCGrace is how long a catalog-owned image must have been a
// removal candidate before the collector removes its tracked catalog tags.
// The grace is the escape window a pin bump gets: an operator who bumps a pin
// and changes their mind within the window still finds the old image on disk.
const DefaultImageGCGrace = 72 * time.Hour

// imageGCBudget caps the wall clock of one collector pass. A collector that
// holds the convergence loop is worse than one that never runs, so every
// read and every delete runs under this deadline. Exceeding it abandons the
// pass; the next one starts over.
const imageGCBudget = 30 * time.Second

// imageGCState is the collector's durable memory. FirstSeen holds the first
// moment the collector saw each candidate image. Podman records an image's
// build time but not its pull time, so the review's "pulled more than N days
// ago" is answered with the first moment the collector observed the image as
// a candidate, which is never earlier than the pull and errs conservative.
// Tracked holds the image references the catalog declared in any pass, so an
// old pin stays owned by Bloud after a catalog change. An untracked image is
// the operator's and is never a candidate. An image orphaned before the
// tracked state existed stays untracked, so the collector does not reclaim it
// until a later catalog pass declares one of its tags again.
type imageGCState struct {
	FirstSeen map[string]time.Time `json:"firstSeen"`
	Tracked   map[string]bool      `json:"tracked"`
}

// imageGCCandidate is one local image the collector considers for removal.
type imageGCCandidate struct {
	id   string
	tags []string
	size int64
	age  time.Duration
}

// runImageGC is one image garbage collection pass. It is best effort: every
// failure is logged and the pass continues or ends, and it never fails the
// convergence drive it rides on.
func (o *Orchestrator) runImageGC(ctx context.Context) {
	if o.appStore == nil || o.catalog == nil || o.config.Runtime.Containers == nil {
		return
	}
	imageStore, ok := o.config.Runtime.Containers.(containerruntime.ImageStore)
	if !ok {
		return
	}

	grace, enabled := imageGCGrace(o.config.Tuning.ImageGCGrace)
	if !enabled {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, imageGCBudget)
	defer cancel()

	wantedTags, wantedDigests, catalogRefs, err := o.declaredImageRefs()
	if err != nil {
		o.logger.Warn("image gc: failed to read the wanted set, skipping the pass", "error", err)
		return
	}
	images, err := imageStore.ListImages(ctx)
	if err != nil {
		o.logger.Warn("image gc: failed to list images, skipping the pass", "error", err)
		return
	}

	inUseNames, inUseIDs, err := o.liveContainerImages(ctx)
	if err != nil {
		o.logger.Warn("image gc: failed to list containers, skipping the pass", "error", err)
		return
	}

	state := o.loadImageGCState()
	for ref := range catalogRefs {
		state.Tracked[ref] = true
	}

	candidates := o.imageGCCandidates(images, wantedTags, wantedDigests, state.Tracked, inUseNames, inUseIDs)
	removedIDs := o.applyImageGC(ctx, imageStore, candidates, state, grace)
	o.pruneImageGCState(state, candidates, images, catalogRefs, removedIDs)
	o.persistImageGCState(state)
}

// imageGCGrace resolves the configured grace period. A negative value turns
// the collector off; zero selects the default.
func imageGCGrace(configured time.Duration) (time.Duration, bool) {
	if configured < 0 {
		// "off": the deployment asked for no collector at all.
		return 0, false
	}
	if configured == 0 {
		return DefaultImageGCGrace, true
	}
	return configured, true
}

// pruneImageGCState drops stale first-seen entries and keeps the tracked set
// bounded.
func (o *Orchestrator) pruneImageGCState(
	state *imageGCState,
	candidates []imageGCCandidate,
	images []containerruntime.ImageInfo,
	catalogRefs, removedIDs map[string]bool,
) {
	// Entries whose image is no longer a candidate are stale: the image came
	// back into the wanted set, or it is already gone. Dropping them keeps the
	// file to the live candidates.
	live := make(map[string]bool, len(candidates))
	for _, cand := range candidates {
		live[cand.id] = true
	}
	for id := range state.FirstSeen {
		if !live[id] {
			delete(state.FirstSeen, id)
		}
	}

	// Keep the tracked set bounded. A reference stays tracked while the
	// catalog declares it or a local image still carries its tag.
	localTags := make(map[string]bool)
	for _, img := range images {
		if removedIDs[img.ID] {
			continue
		}
		for _, tag := range img.Tags {
			localTags[podman.NormalizeReference(tag)] = true
		}
	}
	for ref := range state.Tracked {
		if !catalogRefs[ref] && !localTags[ref] {
			delete(state.Tracked, ref)
		}
	}
}

// persistImageGCState writes the state when it holds anything, and removes
// the state file when it is empty.
func (o *Orchestrator) persistImageGCState(state *imageGCState) {
	if len(state.FirstSeen) == 0 && len(state.Tracked) == 0 {
		// Nothing to remember: drop the file if it exists. A missing file is
		// already the empty state, so a failed removal needs no handling.
		_ = os.Remove(o.imageGCStatePath())
		return
	}
	o.saveImageGCState(state)
}

// applyImageGC walks the candidates and applies the grace rule to each: the
// first observation reports the candidate and starts its clock, and only once
// the clock has run past the grace is the image removed. It mutates the state
// in place and returns the IDs it removed; the caller decides whether the
// result is durable.
func (o *Orchestrator) applyImageGC(
	ctx context.Context,
	imageStore containerruntime.ImageStore,
	candidates []imageGCCandidate,
	state *imageGCState,
	grace time.Duration,
) map[string]bool {
	removed := make(map[string]bool)
	now := time.Now()
	for _, cand := range candidates {
		first, seen := state.FirstSeen[cand.id]
		if !seen {
			// Report before it deletes: the WARN line names the candidate and
			// its size, and the clock starts now. Nothing is removed on the
			// first observation, whatever the grace.
			state.FirstSeen[cand.id] = now
			o.logger.Warn("image gc: unused catalog image tag is a removal candidate",
				"image", strings.Join(cand.tags, ","),
				"size", humanBytes(cand.size),
				"grace", grace.String())
			continue
		}
		cand.age = now.Sub(first)
		if cand.age < grace {
			continue
		}
		if err := o.removeImageCandidate(ctx, imageStore, cand); err != nil {
			o.logger.Warn("image gc: removal failed, the candidate stays",
				"image", strings.Join(cand.tags, ","), "error", err)
			continue
		}
		delete(state.FirstSeen, cand.id)
		removed[cand.id] = true
		o.logger.Info("image gc: removed unused catalog image tags",
			"image", strings.Join(cand.tags, ","),
			"size", humanBytes(cand.size),
			"age", cand.age.Round(time.Second).String())
	}
	return removed
}

// removeImageCandidate removes only the tracked catalog tags of a candidate
// image. Each removal is a separate call: podman untags one reference per
// call. A tag the catalog never declared belongs to the operator and is left
// alone, and when such a tag remains the image stays on disk. A failed removal
// keeps the state entry, so the next pass retries after the grace again.
func (o *Orchestrator) removeImageCandidate(ctx context.Context, imageStore containerruntime.ImageStore, cand imageGCCandidate) error {
	var lastErr error
	for _, tag := range cand.tags {
		if err := imageStore.RemoveImage(ctx, tag); err != nil {
			lastErr = err
			continue
		}
	}
	return lastErr
}

// declaredImageRefs returns the wanted set and the catalog reference set.
// The wanted set holds every image reference an installed app declares, as
// tags and as digests. The catalog set holds every reference any catalog app
// declares, installed or not. Installed system apps are included, and shared
// images are kept because every app that declares one puts it in the set. An
// app mid-uninstall still declares its images: the row leaves the store only
// when the teardown is complete, and the grace period covers the window
// between the two.
func (o *Orchestrator) declaredImageRefs() (tags, digests, catalogRefs map[string]bool, err error) {
	tags = make(map[string]bool)
	digests = make(map[string]bool)
	catalogRefs = make(map[string]bool)

	catalogApps, err := o.catalog.GetAll()
	if err != nil {
		return nil, nil, nil, err
	}
	addRefs := func(set map[string]bool, image string) {
		set[podman.NormalizeReference(image)] = true
		if tag, ok := imagePinTag(image); ok {
			set[tag] = true
		}
	}
	for _, catalogApp := range catalogApps {
		if catalogApp == nil {
			continue
		}
		for _, def := range catalogApp.ContainerDefs() {
			if def.Image == "" {
				continue
			}
			addRefs(catalogRefs, def.Image)
		}
	}

	apps, err := o.appStore.GetAll()
	if err != nil {
		return nil, nil, nil, err
	}
	for _, app := range apps {
		catalogApp, err := o.catalog.Get(app.CatalogID)
		if err != nil || catalogApp == nil {
			continue
		}
		for _, def := range catalogApp.ContainerDefs() {
			if def.Image == "" {
				continue
			}
			addRefs(tags, def.Image)
			if idx := strings.Index(def.Image, "@sha256:"); idx >= 0 {
				digests[def.Image[idx+1:]] = true
			}
		}
	}
	return tags, digests, catalogRefs, nil
}

// imagePinTag returns the normalized tag-only form of a pin that carries a
// digest, such as "repo:tag@sha256:...". Podman reports the tag in RepoTags,
// never the combined string, so the collector tracks both forms. A pin with
// no tag has no tag-only form.
func imagePinTag(image string) (string, bool) {
	at := strings.Index(image, "@")
	if at < 0 {
		return "", false
	}
	head := image[:at]
	slash := strings.LastIndex(head, "/")
	if !strings.Contains(head[slash+1:], ":") {
		return "", false
	}
	return podman.NormalizeReference(head), true
}

// liveContainerImages is the set of image references and IDs every live
// container uses, running or not: a stopped container still owns its image.
func (o *Orchestrator) liveContainerImages(ctx context.Context) (names, ids map[string]bool, err error) {
	containers, err := o.config.Runtime.Containers.ListContainers(ctx)
	if err != nil {
		return nil, nil, err
	}
	names = make(map[string]bool, len(containers))
	ids = make(map[string]bool, len(containers))
	for _, c := range containers {
		if c.Image != "" {
			names[podman.NormalizeReference(c.Image)] = true
		}
		if c.ImageID != "" {
			ids[c.ImageID] = true
		}
	}
	return names, ids, nil
}

// imageGCCandidates selects the removal candidates. An image is a candidate
// only when it is tagged, no installed app declares its tag or its digest, no
// container uses it, and one of its tags is in the tracked catalog reference
// set. The tracked set is the ownership rule: ownership is by a tag any
// catalog version declared, and an image whose tags no catalog version ever
// declared is the operator's, so the collector never touches it. The
// candidate carries only the tracked tags, which are the tags the collector
// removes; an untracked tag on the same image stays. Never touch an untagged
// image: it has no tag to check, and the conservative move is to leave it.
func (o *Orchestrator) imageGCCandidates(
	images []containerruntime.ImageInfo,
	wantedTags, wantedDigests, tracked, inUseNames, inUseIDs map[string]bool,
) []imageGCCandidate {
	var candidates []imageGCCandidate
	for _, img := range images {
		if len(img.Tags) == 0 {
			continue
		}
		if wantedDigests[img.Digest] {
			continue
		}
		wanted := false
		nameInUse := false
		var trackedTags []string
		for _, tag := range img.Tags {
			normalized := podman.NormalizeReference(tag)
			if wantedTags[normalized] {
				wanted = true
			}
			if inUseNames[normalized] {
				nameInUse = true
			}
			if tracked[normalized] {
				trackedTags = append(trackedTags, tag)
			}
		}
		if wanted || nameInUse || inUseIDs[img.ID] || len(trackedTags) == 0 {
			continue
		}
		candidates = append(candidates, imageGCCandidate{id: img.ID, tags: trackedTags, size: img.Size})
	}
	sort.Slice(candidates, func(i, j int) bool {
		return strings.Join(candidates[i].tags, ",") < strings.Join(candidates[j].tags, ",")
	})
	return candidates
}

// imageGCStatePath is the collector's durable memory file, inside the
// instance data directory.
func (o *Orchestrator) imageGCStatePath() string {
	return filepath.Join(o.dataDir, "image-gc.json")
}

// loadImageGCState reads the collector state file. A missing or unreadable
// file starts the clocks over and drops the tracked set, so nothing is removed
// before the grace has run from this moment and an image already orphaned on
// disk is not reclaimed. An old file with no tracked field starts with an
// empty tracked set, so unknown images stay.
func (o *Orchestrator) loadImageGCState() *imageGCState {
	state := &imageGCState{
		FirstSeen: make(map[string]time.Time),
		Tracked:   make(map[string]bool),
	}
	raw, err := os.ReadFile(o.imageGCStatePath())
	if err != nil {
		return state
	}
	if err := json.Unmarshal(raw, state); err != nil {
		o.logger.Warn("image gc: state file is unreadable, starting the clocks over and dropping the tracked set", "error", err)
		return &imageGCState{
			FirstSeen: make(map[string]time.Time),
			Tracked:   make(map[string]bool),
		}
	}
	if state.FirstSeen == nil {
		state.FirstSeen = make(map[string]time.Time)
	}
	if state.Tracked == nil {
		state.Tracked = make(map[string]bool)
	}
	return state
}

func (o *Orchestrator) saveImageGCState(state *imageGCState) {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		o.logger.Warn("image gc: failed to encode the state file", "error", err)
		return
	}
	if err := os.MkdirAll(o.dataDir, 0o755); err != nil {
		o.logger.Warn("image gc: failed to create the data directory", "error", err)
		return
	}
	if err := os.WriteFile(o.imageGCStatePath(), raw, 0o644); err != nil {
		o.logger.Warn("image gc: failed to write the state file", "error", err)
	}
}
