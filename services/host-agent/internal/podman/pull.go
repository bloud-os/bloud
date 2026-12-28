// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/containers/podman/v5/pkg/bindings"
	"github.com/docker/docker/pkg/jsonmessage"
)

// PullProgress is one image pull progress update.
type PullProgress struct {
	// Phase is "pulling" while the image is downloading and "done" when the
	// pull finished (including the no-op case where the image is already
	// local).
	Phase string `json:"phase"`
	// Percent is the overall pull percentage (0-100) when the registry
	// reports blob sizes; 0 when unknown.
	Percent int `json:"percent,omitempty"`
	// Current and Total are the pulled and overall bytes across all blobs
	// when the registry reports sizes; 0 when unknown.
	Current int64 `json:"current,omitempty"`
	Total   int64 `json:"total,omitempty"`
	// Detail is the most recent human-readable status line from the pull
	// stream (e.g. "Downloading").
	Detail string `json:"detail,omitempty"`
}

// pullMinReportInterval throttles progress callbacks to ~2/s.
const pullMinReportInterval = 500 * time.Millisecond

// pullDefinitiveError marks a pull failure reported by podman itself (bad
// reference, registry error). Definitive failures are not retried via the
// CLI fallback: the retry would hit the same error.
type pullDefinitiveError struct{ err error }

func (e pullDefinitiveError) Error() string { return e.err.Error() }
func (e pullDefinitiveError) Unwrap() error { return e.err }

// pullTracker aggregates per-blob progress events into an overall pull
// percentage. Registries report progress per blob (each with its own
// total), so the tracker sums completed blob sizes plus the in-flight blob's
// progress over all known blob sizes.
type pullTracker struct {
	blobTotals map[string]int64
	blobDone   map[string]bool
	currentID  string
	current    int64
	lastStatus string
}

func newPullTracker() *pullTracker {
	return &pullTracker{
		blobTotals: make(map[string]int64),
		blobDone:   make(map[string]bool),
	}
}

// add records one pull stream event and returns the overall progress so far.
func (t *pullTracker) add(id, status string, current, total int64) PullProgress {
	if status != "" {
		t.lastStatus = status
	}
	t.recordBlob(id, status, current, total)
	var done, totalBytes int64
	for blobID, size := range t.blobTotals {
		totalBytes += size
		if t.blobDone[blobID] {
			done += size
		}
	}
	var inFlight int64
	if t.currentID != "" && !t.blobDone[t.currentID] {
		inFlight = t.current
	}
	percent := 0
	if totalBytes > 0 {
		percent = int(100 * (done + inFlight) / totalBytes)
	}
	return PullProgress{
		Phase:   "pulling",
		Percent: percent,
		Current: done + inFlight,
		Total:   totalBytes,
		Detail:  t.lastStatus,
	}
}

// recordBlob tracks one blob's announced size, progress, and completion.
func (t *pullTracker) recordBlob(id, status string, current, total int64) {
	if id == "" {
		return
	}
	if total > 0 {
		if _, ok := t.blobTotals[id]; !ok {
			t.blobTotals[id] = total
		}
		t.currentID = id
		t.current = current
		if current >= total {
			t.blobDone[id] = true
		}
	}
	if status == "Download complete" {
		t.blobDone[id] = true
	}
}

// doneProgress builds the final "done" update. A stream that ended without
// error means the image is fully pulled, so the totals are reported as 100%.
func (t *pullTracker) doneProgress() PullProgress {
	var total, done int64
	for id, size := range t.blobTotals {
		total += size
		if t.blobDone[id] {
			done += size
		}
	}
	progress := PullProgress{Phase: "done", Detail: t.lastStatus}
	if total > 0 {
		progress.Percent = 100
		progress.Current = total
		progress.Total = total
	}
	return progress
}

// pullThrottler coalesces progress updates so onProgress fires at most
// ~1/interval apart. The last update inside a window is kept and flushed at
// the end of the stream so the final percent is never lost.
type pullThrottler struct {
	interval   time.Duration
	lastEmit   time.Time
	pending    PullProgress
	hasPending bool
}

func newPullThrottler(interval time.Duration) *pullThrottler {
	return &pullThrottler{interval: interval}
}

func (t *pullThrottler) emit(progress PullProgress, onProgress func(PullProgress)) {
	if time.Since(t.lastEmit) < t.interval {
		t.pending = progress
		t.hasPending = true
		return
	}
	onProgress(progress)
	t.lastEmit = time.Now()
	t.hasPending = false
	t.pending = PullProgress{}
}

func (t *pullThrottler) flush(onProgress func(PullProgress)) {
	if !t.hasPending {
		return
	}
	onProgress(t.pending)
	t.lastEmit = time.Now()
	t.hasPending = false
	t.pending = PullProgress{}
}

// PullImageWithProgress pulls an image and reports progress through
// onProgress (throttled to ~2/s, always ending in a "done" update). The pull
// streams podman's JSON progress events over the socket API. If the socket
// API cannot be reached (transport or connection failure) it retries once via
// `podman pull` (no progress) so installs never regress. Failures podman
// reports over the API and context cancellation are returned as-is.
func (c *Client) PullImageWithProgress(ctx context.Context, image string, onProgress func(PullProgress)) error {
	if image == "" || strings.ContainsAny(image, "\r\n") {
		return fmt.Errorf("invalid image reference %q", image)
	}
	if onProgress == nil {
		onProgress = func(PullProgress) {}
	}

	err := c.pullViaSocket(ctx, image, onProgress)
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("podman pull %s: %w", image, ctxErr)
	}
	var definitive pullDefinitiveError
	if errors.As(err, &definitive) {
		return err
	}

	// Socket API pull failed for an infrastructure reason. Retry via the
	// CLI so installs never regress; this path reports no progress.
	if output, execErr := c.runExecPull(ctx, image); execErr != nil {
		return fmt.Errorf("podman pull %s failed: %v; cli fallback: %w: %s", image, err, execErr, strings.TrimSpace(string(output)))
	}
	onProgress(PullProgress{Phase: "done"})
	return nil
}

// pullViaSocket streams the pull over the Podman API and reports parsed
// progress. The compatMode pull report is the only one that carries per-blob
// byte counts: the bindings' images.Pull calls the same endpoint without it
// and drops what the server then sends, a text-only stream.
func (c *Client) pullViaSocket(ctx context.Context, image string, onProgress func(PullProgress)) error {
	conn, err := c.streamConnection(ctx)
	if err != nil {
		return err
	}
	params := url.Values{}
	params.Set("reference", image)
	params.Set("compatMode", "true")
	resp, err := conn.DoRequest(ctx, nil, http.MethodPost, "/images/pull", params, nil)
	if err != nil {
		return fmt.Errorf("pull request: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
		conn.Client.CloseIdleConnections()
	}()
	if !resp.IsSuccess() {
		// The compat pull reports an early failure as an HTTP status with a
		// JSONMessage error body. Podman answered, so the failure is
		// definitive: a CLI retry hits the same error.
		return pullDefinitiveError{err: pullResponseError(resp)}
	}
	return parsePullStream(resp.Body, onProgress)
}

// pullResponseError reads the error message from a failed pull response.
func pullResponseError(resp *bindings.APIResponse) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err == nil {
		var event jsonmessage.JSONMessage
		if json.Unmarshal(body, &event) == nil {
			if message := pullErrorMessage(event); message != "" {
				return fmt.Errorf("image pull failed: %s", message)
			}
		}
		if message := strings.TrimSpace(string(body)); message != "" {
			return fmt.Errorf("pull returned status %d: %s", resp.StatusCode, message)
		}
	}
	return fmt.Errorf("pull returned status %d", resp.StatusCode)
}

// parsePullStream consumes one streamed pull response, reporting throttled
// progress updates and a final "done" update. Non-JSON lines are tolerated.
func parsePullStream(r io.Reader, onProgress func(PullProgress)) error {
	tracker := newPullTracker()
	throttler := newPullThrottler(pullMinReportInterval)

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event jsonmessage.JSONMessage
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if message := pullErrorMessage(event); message != "" {
			return pullDefinitiveError{err: fmt.Errorf("image pull failed: %s", message)}
		}
		var current, total int64
		if event.Progress != nil {
			current, total = event.Progress.Current, event.Progress.Total
		}
		if total <= 0 && current <= 0 {
			tracker.add(event.ID, event.Status, current, total)
			continue
		}
		throttler.emit(tracker.add(event.ID, event.Status, current, total), onProgress)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read pull stream: %w", err)
	}
	throttler.flush(onProgress)
	onProgress(tracker.doneProgress())
	return nil
}

func pullErrorMessage(event jsonmessage.JSONMessage) string {
	if event.Error != nil && event.Error.Message != "" {
		return event.Error.Message
	}
	// An older podman can send a pull error only in the deprecated field.
	return event.ErrorMessage //nolint:staticcheck // SA1019: podman may send only this field
}

// runExecPull pulls an image via the podman CLI (no progress reporting).
func (c *Client) runExecPull(ctx context.Context, image string) ([]byte, error) {
	if c.runner == nil {
		c.runner = execRunner{}
	}
	return c.runner.Run(ctx, "podman", "pull", image)
}
