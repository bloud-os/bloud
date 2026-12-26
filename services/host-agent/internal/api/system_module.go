// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/system"
	"github.com/go-chi/chi/v5"
)

// SystemModule encapsulates system-level operations: health check, system
// status, storage stats, and the developer lifecycle graph.
type systemModule struct {
	appStore store.AppStoreInterface
	// catalog is the disk-driven catalog cache, and the source the developer
	// graph draws its integration edges from: it is the live view of
	// apps/*/metadata.yaml, refreshed by POST /api/apps/refresh-catalog, so a
	// display never needs a second copy of the declarations kept in sync by
	// hand. It is also what ssoEdgeLabel reads.
	catalog catalog.CacheInterface
	orch    orchestratorStatusCaller
	// healthCheck reports whether the system is actually working (database
	// reachable, orchestrator intent loop alive). Wired by the router; nil
	// leaves the endpoint as a liveness echo.
	healthCheck func() error
	// ai is the endpoint pool and the capability rows. The developer graph reads
	// it to decide which AI endpoints are wiring: an endpoint no capability points
	// at has nothing to draw. Wired by the router; nil means never shown.
	ai *endpoints.Reader
	// externalApps holds the provider records the developer graph draws as nodes.
	externalApps store.ExternalAppStoreInterface
	// revisions reads durable integration edge revisions for the developer
	// graph. Unwired, every edge reads unknown.
	revisions EdgeRevisionStoreInterface
	// dnsDiagnostics answers /system/diagnostics. Wired by the router; nil
	// omits the endpoint.
	dnsDiagnostics *system.DNSDiagnostics
	// hostState is the live address. The developer graph names its ingress
	// node with it, so the picture shows the origin the operator configured
	// rather than a hardcoded word for one network path. Unwired, the graph
	// falls back to the default address every unconfigured install starts on.
	hostState *hostset.Resolver
	// dataDir and imageStoreDir name the stores the storage read breaks down:
	// the data directory and the podman image store. Empty means the store is
	// unknown and the read reports the root filesystem alone.
	dataDir       string
	imageStoreDir string
	logger        *slog.Logger
}

func NewSystemModule(
	appStore store.AppStoreInterface,
	catalog catalog.CacheInterface,
	orch orchestratorStatusCaller,
	logger *slog.Logger,
) *systemModule {
	return &systemModule{
		appStore: appStore,
		catalog:  catalog,
		orch:     orch,
		logger:   logger,
	}
}

// SetHealthCheck wires the system health check behind the health endpoint, so
// the HTTP answer and Server.CheckSystemHealth come from one implementation.
func (m *systemModule) SetHealthCheck(check func() error) {
	m.healthCheck = check
}

// SetAIReader wires the endpoint pool the developer graph reads to decide which
// AI endpoints are wiring. Unwired, the graph never shows an AI Model node.
func (m *systemModule) SetAIReader(reader *endpoints.Reader) {
	m.ai = reader
}

// SetExternalApps wires the registry the AI upstreams live in. Unwired, the
// graph never shows the AI Model node.
func (m *systemModule) SetExternalApps(registry store.ExternalAppStoreInterface) {
	m.externalApps = registry
}

// SetDNSDiagnostics wires the container DNS diagnostic behind
// /system/diagnostics. Unwired, the endpoint answers 503.
func (m *systemModule) SetDNSDiagnostics(d *system.DNSDiagnostics) {
	m.dnsDiagnostics = d
}

// SetHostSet wires the live address the developer graph labels its ingress
// node with. Unwired, the node carries the default public address.
func (m *systemModule) SetHostSet(state *hostset.Resolver) {
	m.hostState = state
}

// SetRevisionStore wires the edge revision reader the developer graph uses.
// Unwired, every edge reads unknown.
func (m *systemModule) SetRevisionStore(revisions EdgeRevisionStoreInterface) {
	m.revisions = revisions
}

// HealthHandler answers the health probe. 200 means the instance is up and
// reconciling. 503 with status "unhealthy" means the process answers but
// something it depends on is broken; the reason goes to the log, not the wire,
// because this endpoint is public and a driver error can name a path.
//
// That body is also what separates this 503 from the bootstrap gate's
// 503 {"error":"starting","code":"starting"}: "starting" means still coming up, "unhealthy"
// means up and broken. The bootstrap page keys off the difference.
func (m *systemModule) HealthHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.healthCheck == nil {
			respondJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
			return
		}
		if err := m.healthCheck(); err != nil {
			m.logger.Warn("health check failed", "error", err)
			respondJSON(w, http.StatusServiceUnavailable, HealthResponse{
				Status: "unhealthy",
				Code:   errorCodeForStatus(http.StatusServiceUnavailable),
			})
			return
		}
		respondJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
	}
}

// DiagnosticsHandler answers the container DNS diagnostic: whether the
// configured public host resolves inside a managed container the way it does
// on the host.
func (m *systemModule) DiagnosticsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.dnsDiagnostics == nil {
			respondError(w, http.StatusServiceUnavailable, "diagnostics unavailable")
			return
		}
		respondJSON(w, http.StatusOK, m.dnsDiagnostics.Check(r.Context()))
	}
}

// systemStatusResponse is the Server card's read: host resource load and
// uptime, the last convergence pass, and the orchestrator's recent activity.
type systemStatusResponse struct {
	system.Stats
	LastCheck      *time.Time                   `json:"lastCheck,omitempty"`
	RecentActivity []orchestrator.ActivityEvent `json:"recentActivity"`
}

// SystemStatusHandler returns system stats (CPU, memory, disk, uptime), the
// last convergence pass, and recent activity.
func (m *systemModule) SystemStatusHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stats, err := system.GetStats()
		if err != nil {
			m.logger.Error("failed to get system stats", "error", err)
			respondError(w, http.StatusInternalServerError, "failed to get system stats")
			return
		}
		resp := systemStatusResponse{
			Stats:          *stats,
			RecentActivity: []orchestrator.ActivityEvent{},
		}
		if m.orch != nil {
			status := m.orch.Status()
			if !status.LastConverged.IsZero() {
				last := status.LastConverged
				resp.LastCheck = &last
			}
			if status.RecentActivity != nil {
				resp.RecentActivity = status.RecentActivity
			}
		}
		respondJSON(w, http.StatusOK, resp)
	}
}

// SystemStatusStreamHandler streams system stats via SSE.
func (m *systemModule) SystemStatusStreamHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
			return
		}

		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()

		ctx := r.Context()
		m.logger.Info("SSE client connected for system stats")

		for {
			select {
			case <-ctx.Done():
				m.logger.Info("SSE client disconnected")
				return
			case <-ticker.C:
				stats, err := system.GetStats()
				if err != nil {
					m.logger.Error("failed to get system stats for SSE", "error", err)
					continue
				}
				data, err := json.Marshal(stats)
				if err != nil {
					m.logger.Error("failed to marshal stats for SSE", "error", err)
					continue
				}
				if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
					// Client disconnected mid-stream.
					return
				}
				flusher.Flush()
			}
		}
	}
}

// SetStoragePaths names the stores the storage read breaks down by: the data
// directory and the image store. Empty values skip their rows.
func (m *systemModule) SetStoragePaths(dataDir, imageStore string) {
	m.dataDir = dataDir
	m.imageStoreDir = imageStore
}

func (m *systemModule) StorageHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storage, err := system.GetStorageStats(m.dataDir, m.imageStoreDir)
		if err != nil {
			m.logger.Error("failed to get storage stats", "error", err)
			respondError(w, http.StatusInternalServerError, "failed to get storage stats")
			return
		}
		respondJSON(w, http.StatusOK, storage)
	}
}

// NewSystemRouter mounts all system routes on one router. It is the unit-test
// mount: the production router registers /health publicly and the other three
// behind the session middleware (see registerRoutes), because status, storage,
// and the developer graph report the host and its container topology.
func NewSystemRouter(mod *systemModule, r chi.Router) {
	r.Get("/health", mod.HealthHandler())
	r.Get("/system/status", mod.SystemStatusHandler())
	r.Get("/system/storage", mod.StorageHandler())
	r.Get("/system/developer", mod.DeveloperGraphHandler())
}
