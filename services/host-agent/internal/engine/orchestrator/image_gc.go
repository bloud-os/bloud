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

// DefaultImageGCGrace is how long an image must have been an undeclared
// candidate before the collector removes it. The grace is the escape window a
// pin bump gets: an operator who bumps a pin and changes their mind within the
// window still finds the old image on disk.
const DefaultImageGCGrace = 72 * time.Hour

// imageGCBudget caps the wall clock of one collector pass. A collector that
// holds the convergence loop is worse than one that never runs, so every
// read and every delete runs under this deadline. Exceeding it abandons the
// pass; the next one starts over.
const imageGCBudget = 30 * time.Second

// imageGCState is the collector's durable memory: when it first saw each
// candidate image. Podman records an image's build time but not its pull
// time, so the review's "pulled more than N days ago" is answered with the
// first moment the collector observed the image as a candidate, which is
// never earlier than the pull and errs conservative.
type imageGCState struct {
	FirstSeen map[string]time.Time `json:"firstSeen"`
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

	grace := o.config.Tuning.ImageGCGrace
	switch {
	case grace < 0:
		// "off": the deployment asked for no collector at all.
		return
	case grace == 0:
		grace = DefaultImageGCGrace
	}

	ctx, cancel := context.WithTimeout(ctx, imageGCBudget)
	defer cancel()

	wantedTags, wantedDigests, err := o.declaredImageRefs()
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

	candidates := o.imageGCCandidates(images, wantedTags, wantedDigests, inUseNames, inUseIDs)
	if len(candidates) == 0 {
		return
	}

	state := o.loadImageGCState()
	o.applyImageGC(ctx, imageStore, candidates, state, grace)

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
	if len(state.FirstSeen) == 0 {
		// No live candidates: the file has nothing to remember.
		_ = os.Remove(o.imageGCStatePath())
		return
	}
	o.saveImageGCState(state)
}

// applyImageGC walks the candidates and applies the grace rule to each: the
// first observation reports the candidate and starts its clock, and only once
// the clock has run past the grace is the image removed. It mutates the state
// in place; the caller decides whether the result is durable.
func (o *Orchestrator) applyImageGC(
	ctx context.Context,
	imageStore containerruntime.ImageStore,
	candidates []imageGCCandidate,
	state *imageGCState,
	grace time.Duration,
) {
	now := time.Now()
	for _, cand := range candidates {
		first, seen := state.FirstSeen[cand.id]
		if !seen {
			// Report before it deletes: the WARN line names the candidate and
			// its size, and the clock starts now. Nothing is removed on the
			// first observation, whatever the grace.
			state.FirstSeen[cand.id] = now
			o.logger.Warn("image gc: undeclared image is a removal candidate",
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
			o.logger.Warn("image gc: removal failed, the image stays",
				"image", strings.Join(cand.tags, ","), "error", err)
			continue
		}
		delete(state.FirstSeen, cand.id)
		o.logger.Info("image gc: removed an undeclared image",
			"image", strings.Join(cand.tags, ","),
			"size", humanBytes(cand.size),
			"age", cand.age.Round(time.Second).String())
	}
}

// removeImageCandidate removes every tag of a candidate image. An image with
// two tags is only gone when both are removed, and each removal is a separate
// call: podman untags one reference per call and drops the layers when the
// last tag goes. A failed removal keeps the state entry, so the next pass
// retries after the grace again.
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

// declaredImageRefs is the wanted set: every image reference an installed app
// declares, as tags and as digests. Installed system apps are included, and
// shared images are kept because every app that declares one puts it in the
// set. An app mid-uninstall still declares its images: the row leaves the
// store only when the teardown is complete, and the grace period covers the
// window between the two.
func (o *Orchestrator) declaredImageRefs() (tags, digests map[string]bool, err error) {
	tags = make(map[string]bool)
	digests = make(map[string]bool)
	apps, err := o.appStore.GetAll()
	if err != nil {
		return nil, nil, err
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
			tags[podman.NormalizeReference(def.Image)] = true
			if idx := strings.Index(def.Image, "@sha256:"); idx >= 0 {
				digests[def.Image[idx+1:]] = true
			}
		}
	}
	return tags, digests, nil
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

// imageGCCandidates applies the review's image rule: delete an image when no
// installed app declares the reference, no container uses it, and it is older
// than a grace period. Never delete when any installed app declares it, and
// never touch an untagged image: it has no tag to check, and the conservative
// move is to leave it.
func (o *Orchestrator) imageGCCandidates(
	images []containerruntime.ImageInfo,
	wantedTags, wantedDigests, inUseNames, inUseIDs map[string]bool,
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
		for _, tag := range img.Tags {
			normalized := podman.NormalizeReference(tag)
			if wantedTags[normalized] {
				wanted = true
			}
			if inUseNames[normalized] {
				nameInUse = true
			}
		}
		if wanted || nameInUse || inUseIDs[img.ID] {
			continue
		}
		candidates = append(candidates, imageGCCandidate{id: img.ID, tags: img.Tags, size: img.Size})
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

// loadImageGCState reads the first-seen file. A missing or unreadable file
// starts the clock over, which is the conservative direction: nothing is
// removed before the grace has run from this moment.
func (o *Orchestrator) loadImageGCState() *imageGCState {
	state := &imageGCState{FirstSeen: make(map[string]time.Time)}
	raw, err := os.ReadFile(o.imageGCStatePath())
	if err != nil {
		return state
	}
	if err := json.Unmarshal(raw, state); err != nil {
		o.logger.Warn("image gc: state file is unreadable, starting the clocks over", "error", err)
		return &imageGCState{FirstSeen: make(map[string]time.Time)}
	}
	if state.FirstSeen == nil {
		state.FirstSeen = make(map[string]time.Time)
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
