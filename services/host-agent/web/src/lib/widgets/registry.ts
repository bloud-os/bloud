// SPDX-License-Identifier: AGPL-3.0-only
import type { Component } from 'svelte';
import SystemStats from './SystemStats.svelte';
import Storage from './Storage.svelte';
import QuickNotes from './QuickNotes.svelte';
import { WIDGET_DEFINITIONS, type WidgetSize } from './definitions';

export type { WidgetSize };

/**
 * Definition for a widget that can be displayed on the home page.
 */
export interface WidgetDefinition {
	/** Unique identifier for the widget. */
	id: string;
	/** Display name shown in the widget header and picker. */
	name: string;
	/** One-line description shown in the widget picker. */
	description: string;
	/** Icon name under `static/icons` used by the picker. */
	icon: string;
	/** The Svelte component to render. */
	component: Component;
	/** Size the widget starts at, and its minimum when resized. */
	size: WidgetSize;
	/** Largest size the widget can be resized to. */
	maxSize: WidgetSize;
}

const COMPONENTS: Record<string, Component> = {
	'system-stats': SystemStats,
	storage: Storage,
	'quick-notes': QuickNotes
};

/**
 * Registry of all available widgets. Sizes are grid-unit defaults, not
 * ceilings: the user can drag a widget larger up to `maxSize`.
 */
export const widgetRegistry: WidgetDefinition[] = WIDGET_DEFINITIONS.map((meta) => ({
	...meta,
	component: COMPONENTS[meta.id]
}));

/**
 * Get a widget definition by ID
 */
export function getWidgetById(id: string): WidgetDefinition | undefined {
	return widgetRegistry.find((w) => w.id === id);
}

/**
 * Check if a widget ID is valid
 */
export function isValidWidgetId(id: string): boolean {
	return widgetRegistry.some((w) => w.id === id);
}
