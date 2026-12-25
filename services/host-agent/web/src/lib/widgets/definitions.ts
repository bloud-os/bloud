// SPDX-License-Identifier: AGPL-3.0-only
/** Widget metadata, kept free of component imports so reducers can read sizes. */

export interface WidgetSize {
	/** Width in columns (1-6 in a 6-col grid). */
	cols: number;
	/** Height in rows. */
	rows: number;
}

export interface WidgetDefinitionMeta {
	id: string;
	name: string;
	description: string;
	/** Icon name under `static/icons` used by the picker. */
	icon: string;
	size: WidgetSize;
	maxSize: WidgetSize;
}

export const WIDGET_DEFINITIONS: WidgetDefinitionMeta[] = [
	{
		id: 'system-stats',
		name: 'System',
		description: 'Live CPU, memory, and disk load',
		icon: 'activity',
		size: { cols: 2, rows: 2 },
		maxSize: { cols: 4, rows: 3 }
	},
	{
		id: 'storage',
		name: 'Storage',
		description: 'Disk capacity and free space',
		icon: 'hard-drive',
		size: { cols: 2, rows: 2 },
		maxSize: { cols: 4, rows: 3 }
	},
	{
		id: 'quick-notes',
		name: 'Notes',
		description: 'A scratchpad that stays in this browser',
		icon: 'note',
		size: { cols: 2, rows: 2 },
		maxSize: { cols: 4, rows: 4 }
	}
];

export function widgetMetaById(id: string): WidgetDefinitionMeta | undefined {
	return WIDGET_DEFINITIONS.find((widget) => widget.id === id);
}
