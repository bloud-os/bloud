// SPDX-License-Identifier: AGPL-3.0-only
// API Response Types
import type { Docs as ApiDocs } from '$lib/clients/generated/types';

export type AppStatus = 'running' | 'starting' | 'installing' | 'uninstalling' | 'stopped' | 'error' | 'failed';

export interface Point {
	x: number;
	y: number;
}

export interface Identified {
	id: string;
}

export interface ApiErrorBody {
	error?: string;
}

export interface ExternalRemoveTarget {
	name: string;
	isProvider: boolean;
}

export const AppStatus = {
	Running: 'running',
	Starting: 'starting',
	Installing: 'installing',
	Uninstalling: 'uninstalling',
	Stopped: 'stopped',
	Error: 'error',
	Failed: 'failed'
} as const;

export interface App {
	id: number;
	catalog_id: string;
	display_name: string;
	version: string;
	status: AppStatus;
	/** Persisted failure reason (cleared on successful re-install). */
	last_error?: string;
	port?: number;
	is_system: boolean;
	/**
	 * Catalog-derived: the app has no browser UI of its own. The home grid
	 * leaves such an app out, because a tile is an invitation to open a page
	 * that does not exist. The app is otherwise ordinary, and it stays in the
	 * `apps` store so its status still drives toasts and install progress.
	 */
	headless?: boolean;
	/** Catalog-derived: the app publishes a credential for a human-held client. */
	has_client_access?: boolean;
	/** Bloud installs this app automatically from the inference setting. */
	derived?: boolean;
	integration_config?: Record<string, string>;
	installed_at: string;
	updated_at: string;
	sso_launch_path?: string;
}

// Catalog types (matches Go catalog.App struct)
export interface CatalogApp {
	catalogId: string;
	displayName: string;
	description: string;
	category: string;
	icon?: string;
	screenshots?: string[];
	version?: string;
	port?: number;
	isSystem?: boolean;
	dependencies?: string[];
	resources?: Resources;
	sso?: SSO;
	defaultConfig?: Record<string, unknown>;
	healthCheck?: HealthCheck;
	docs?: Docs;
	tags?: string[];
	// Approximate total image download size, for pull expectations. Absent
	// when unknown (no declared estimate and no local images to measure).
	estimatedSizeMB?: number;
	// The contracts this app consumes, keyed by contract name. The modal reads it
	// to say which other apps an install wires up; see lib/utils/installBrief.ts.
	integrations?: Record<string, IntegrationDecl>;
	// One entry per container this app runs, so the modal can state the size of
	// what gets created. The graph treats each entry as one node.
	containers?: ContainerDecl[];
	// An app with no browser UI has no tile, but it is still installable and wired.
	headless?: boolean;
	// Derived installs are hidden from the catalog and installed by the engine.
	agentRuntime?: boolean;
	agentToolsFor?: string[];
	// The contracts this app satisfies, so a surface can name what it offers.
	provides?: Record<string, ContractOffer>;
	/**
	 * Why this app cannot be installed yet, one sentence each. Absent means the
	 * app can be installed.
	 *
	 * A requirement served by a Settings row has no container to install with the
	 * app, so the only thing that can satisfy it is the operator. The card renders
	 * these instead of an install button, because a button that accepts an install
	 * the orchestrator will refuse spends its polling budget on a lie.
	 */
	installBlockers?: string[];
}

/** One unit of work a plan reports: an app, a source, and the contract between them. */
export interface ConfigTask {
	target: string;
	source: string;
	integration: string;
}

export interface InstallPlan {
	app: string;
	canInstall: boolean;
	blockers: string[];
	requiredProviders: ConfigTask[];
	autoConfig: ConfigTask[];
	dependents: ConfigTask[];
}

export interface RemovePlan {
	app: string;
	canRemove: boolean;
	blockers: string[];
	willUnconfigure: string[];
}

/** One `integrations:` entry of an app's metadata. */
export interface IntegrationDecl {
	required: boolean;
	multi: boolean;
	compatible: CompatibleProvider[];
}

export interface ContainerDecl {
	name: string;
	image?: string;
	volumes?: ContainerVolumeDecl[];
}

export interface ContainerVolumeDecl {
	source: string;
	destination: string;
	options?: string[];
}

export interface ContractOffer {
	values?: Record<string, string>;
}

export interface CompatibleProvider {
	app?: string;
	default?: boolean;
}

export interface Resources {
	minRam?: number;
	minCpu?: number;
	minDisk?: number;
}

export interface SSO {
	// Exactly one of native-oidc, ldap, forward-auth, none (invariant 6).
	strategy?: string;
	providerName?: string;
	// Bloud creates the app's own account for each Bloud user at first sign-in.
	userCreation?: boolean;
}

export interface HealthCheck {
	path?: string;
	interval?: number;
}

export type Docs = ApiDocs;

export interface CatalogAppWithRelations extends CatalogApp {
	usedBy: string[];
	worksWith: string[];
}

// Intent response (returned by install/uninstall endpoints).
// Install 202s additionally carry the current app record (the orchestrator
// records the installing row at submit time) so the UI can render the tile
// immediately.
export interface ChatMessage {
	role: 'user' | 'assistant';
	content: string;
}

export interface IntentResponse {
	intentId: string;
	app?: App;
}

/** Bloud's two roles. A member can use the apps; only an admin can change the box. */
export type Role = 'admin' | 'member';

// Grid element: null x/y means autoPosition (GridStack picks the cell)
export interface GridElementRef {
	type: GridElement['type'];
	id: string;
}

export interface GridElement {
	type: 'app' | 'widget' | 'launcher';
	id: string;
	x: number | null;
	y: number | null;
	w: number;
	h: number;
}

// Home endpoint response shapes
export interface HomeApp extends App {
	x: number | null;
	y: number | null;
	w: number;
	h: number;
}

export interface HomeWidget {
	id: string;
	x: number | null;
	y: number | null;
	w: number;
	h: number;
}

// Launcher: an operator-declared tile that opens a URL and wires to nothing.
export interface Launcher {
	id: string;
	name: string;
	url: string;
	icon: string;
	/** Catalog ID a remote install stands in for; lets the tile borrow that app's icon. */
	app?: string;
	x: number | null;
	y: number | null;
	w: number;
	h: number;
}

export interface HomeData {
	apps: HomeApp[];
	/** Optional so older snapshots (and tests) that predate launchers still typecheck. */
	launchers?: Launcher[];
	widgets: HomeWidget[];
	/** Layout revision the positions were read at; 0 when older payloads omit it. */
	layoutRevision?: number;
}

