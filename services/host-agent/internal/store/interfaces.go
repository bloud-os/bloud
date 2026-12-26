// SPDX-License-Identifier: AGPL-3.0-only

package store

// AppStoreInterface defines the interface for managing installed apps.
type AppStoreInterface interface {
	GetAll() ([]*InstalledApp, error)
	GetByCatalogID(catalogID string) (*InstalledApp, error)
	GetInstalledCatalogIDs() ([]string, error)
	Install(catalogID, displayName, version string, integrationConfig map[string]string, opts *InstallOptions) error
	UpdateStatus(catalogID string, status AppStatus) error
	SetLastError(catalogID, lastError string) error
	EnsureSystemApp(catalogID, displayName string, port int) error
	UpdateIntegrationConfig(catalogID string, config map[string]string) error
	// SetAppConfig stores the operator's values for one app's declared
	// config block; GetAppConfig reads them back, returning the empty map
	// when no value has been stored.
	SetAppConfig(catalogID string, values map[string]any) error
	GetAppConfig(catalogID string) (map[string]any, error)
	UpdateDisplayName(catalogID, displayName string) error
	GetSSOStrategy(catalogID string) (string, error)
	SetSSOStrategy(catalogID, strategy string) error
	SetClearData(catalogID string, clearData bool) error
	SetDerived(catalogID string, derived bool) error
	Uninstall(catalogID string) error
	IsInstalled(catalogID string) (bool, error)
	SetOnChange(fn func(Change))
}

// Compile-time assertion that AppStore implements AppStoreInterface
var _ AppStoreInterface = (*AppStore)(nil)

// PreferencesStoreInterface defines the interface for managing user preferences.
type PreferencesStoreInterface interface {
	HasUsers() (bool, error)
	EnsureUser(username string) error
	DeleteUser(username string) error
}

// Compile-time assertion that PreferencesStore implements PreferencesStoreInterface
var _ PreferencesStoreInterface = (*PreferencesStore)(nil)

// PositionStoreInterface defines the interface for managing user grid positions.
type PositionStoreInterface interface {
	GetForUser(username string) ([]Position, int, error)
	SetForUser(username string, positions []Position, revision int) (int, error)
	// DeleteForElement removes every user's position row for one grid element.
	// Uninstall uses it so a removed app does not leave an orphaned position.
	DeleteForElement(elementID, elementType string) error
}

// Compile-time assertion that PositionStore implements PositionStoreInterface
var _ PositionStoreInterface = (*PositionStore)(nil)

// SessionStoreInterface defines the interface for managing user sessions.
type SessionStoreInterface interface {
	Create(userID, username string, role Role) (*Session, error)
	Get(sessionID string) (*Session, error)
	Delete(sessionID string) error
	DeleteByUserID(userID string) error
	DeleteByUsername(username string) error
	Refresh(sessionID string) error
	PurgeExpired() (int64, error)
}

// Compile-time assertion that SessionStore implements SessionStoreInterface
var _ SessionStoreInterface = (*SessionStore)(nil)

// SettingsStoreInterface defines the interface for instance settings.
type SettingsStoreInterface interface {
	// Get returns the value stored under key, or "" when the key is unset.
	Get(key string) (string, error)
	// Set stores value under key, replacing any previous value. An empty
	// string clears the key, which returns resolution to whatever the
	// fallback source is.
	Set(key, value string) error
}

// Compile-time assertion that SettingsStore implements SettingsStoreInterface
var _ SettingsStoreInterface = (*SettingsStore)(nil)

// ExternalAppStoreInterface is the read/write surface for external apps.
type ExternalAppStoreInterface interface {
	GetAll() ([]*ExternalApp, error)
	Get(id string) (*ExternalApp, error)
	FindBySource(source string) (*ExternalApp, error)
	FindAllBySource(source string) ([]*ExternalApp, error)
	Upsert(app *ExternalApp) error
	Delete(id string) error
	SetOnChange(fn func(Change))
}

// Compile-time assertion that ExternalAppStore implements ExternalAppStoreInterface
var _ ExternalAppStoreInterface = (*ExternalAppStore)(nil)

// RevisionStoreInterface is the read/write surface for durable integration
// edge revisions and node config revisions.
type RevisionStoreInterface interface {
	Upsert(rev *IntegrationRevision) error
	GetByConsumer(consumer string) ([]*IntegrationRevision, error)
	ReconcileDelete(keep []EdgeKey) error
	UpsertNode(rev *NodeConfigRevision) error
	GetNode(node string) (*NodeConfigRevision, error)
}

// Compile-time assertion that RevisionStore implements RevisionStoreInterface
var _ RevisionStoreInterface = (*RevisionStore)(nil)

// ChatStoreInterface is the read/write surface the chat API needs. It lives
// behind an interface so the router can be handed a fake in tests.
type ChatStoreInterface interface {
	CreateSession(id, title string) (*ChatSession, error)
	ListSessions() ([]*ChatSession, error)
	GetSession(id string) (*ChatSession, error)
	DeleteSession(id string) error
	SetTitle(id, title string) error
	Touch(id string) error
	AddMessage(sessionID, role, content string) (*ChatMessage, error)
	GetMessages(sessionID string) ([]*ChatMessage, error)
	DeleteMessage(id int64) error
}

// Compile-time assertion that ChatStore implements ChatStoreInterface
var _ ChatStoreInterface = (*ChatStore)(nil)
