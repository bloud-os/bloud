// SPDX-License-Identifier: AGPL-3.0-only

// Package lidarr wires the Lidarr music manager into Bloud.
//
// The lifecycle itself is shared: Lidarr, Radarr and Sonarr are the same
// program with a different library, so pre-seeding config.xml, verifying
// external auth through the app's own API, registering the root folder, and
// wiring the qBittorrent download client all live in pkg/servarr. What is left
// here is only what makes Lidarr Lidarr: its port, its library mount, and the
// category its download client stores.
package lidarr

import (
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/servarr"
)

// appName is the catalog id and the identity the API client logs under.
const appName = "lidarr"

// app is the whole of Lidarr's difference from the shared Servarr lifecycle.
// Lidarr answers on API v1; Radarr and Sonarr share v3, and Prowlarr still
// answers on v1.
var app = servarr.PVRApp{
	Name:                  appName,
	APIPath:               "api/v1",
	DefaultPort:           8686,
	ConfigFileName:        "config.xml",
	MediaSubdir:           "music",
	RootFolderMount:       "/music",
	DownloadCategoryField: "musicCategory",
	DownloadCategory:      "music-lidarr",

	// Lidarr is the one Servarr whose root-folder validator asks for more than
	// a path: it requires a Name and a DefaultMetadataProfileId and
	// DefaultQualityProfileId above 0 (RootFolderController's shared
	// validator). Radarr and Sonarr check the path alone, so they leave these
	// two fields empty.
	MetadataProfileResource: "metadataprofile",
	QualityProfileResource:  "qualityprofile",
}

// nodeName is this app's graph node and container name; see NodeLifecycle.Name.
// Derived rather than written out, so the registration key and Name() match.
var nodeName = app.NodeName()

type Configurator = servarr.PVRConfigurator

// NewConfigurator creates a new Lidarr configurator from the host Deps.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	return servarr.NewPVRConfigurator(app, port, deps)
}
