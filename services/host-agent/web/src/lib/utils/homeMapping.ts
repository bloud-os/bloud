// SPDX-License-Identifier: AGPL-3.0-only
/** Map the generated home payload to the store's nullable position model. */
import type { homeResponse } from '$lib/clients/generated/types';
import type { HomeData } from '$lib/types';

export function homeDataFromWire(data: homeResponse): HomeData {
	return {
		apps: data.apps.map((app) => ({ ...app, x: app.x ?? null, y: app.y ?? null })),
		launchers: (data.launchers ?? []).map((launcher) => ({
			...launcher,
			x: launcher.x ?? null,
			y: launcher.y ?? null
		})),
		widgets: (data.widgets ?? []).map((widget) => ({
			...widget,
			x: widget.x ?? null,
			y: widget.y ?? null
		})),
		layoutRevision: data.layoutRevision
	};
}
