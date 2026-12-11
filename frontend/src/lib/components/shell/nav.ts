import type { PluginNavigationItem } from '#lib/plugins/index.ts';
import type { Component } from 'svelte';
import Folder from '@lucide/svelte/icons/folder';
import FolderOpen from '@lucide/svelte/icons/folder-open';
import House from '@lucide/svelte/icons/house';
import Puzzle from '@lucide/svelte/icons/puzzle';
import Settings from '@lucide/svelte/icons/settings';
import SquareKanban from '@lucide/svelte/icons/square-kanban';
import Users from '@lucide/svelte/icons/users';
import Box from '@lucide/svelte/icons/box';
import Calendar from '@lucide/svelte/icons/calendar';
import * as m from '#lib/paraglide/messages.js';

export type NavLink = {
	href: string;
	label: () => string;
	icon?: Component;
	/** Active only on this exact path, not on its children (e.g. /payments vs /payments/cash). */
	exact?: boolean;
};

export type PracticeLink = NavLink & { icon: Component };

export type NavGroup = {
	id: string;
	label: () => string;
	icon: Component;
	items: NavLink[];
};

/**
 * The navigation decided in ADR-009, in its fixed order: flat practice links, module pages,
 * plugin pages, and Settings pinned to the bottom. Roles may hide sections but never
 * reorder them.
 */
export type Navigation = {
	practice: PracticeLink[];
	addons: NavGroup[];
	plugins: NavGroup | null;
	settings: NavGroup;
};

/** Reached from Today and the Workflows board, not from the rail (ADR-009). */
export const deadlinesLink: NavLink = {
	href: '/boards/deadlines',
	label: m.nav_myDeadlines,
	exact: true
};

/** `matterLabel` is the tenant's own word for matters (Matters, Engagements, Projects…). */
export function practiceLinks(matterLabel: () => string): PracticeLink[] {
	return [
		{ href: '/dashboard', label: m.nav_today, icon: House, exact: true },
		{ href: '/matters', label: matterLabel, icon: FolderOpen },
		{ href: '/boards', label: m.nav_workflows, icon: SquareKanban },
		{ href: '/contacts', label: m.nav_contacts, icon: Users },
		{ href: '/files', label: m.files_title, icon: Folder }
	];
}

/** Pinned to the bottom of the rail; it also holds the sign-out action. */
export const settingsGroup: NavGroup = {
	id: 'settings',
	label: m.nav_settings,
	icon: Settings,
	items: [
		{ href: '/settings', icon: Settings, label: m.nav_settings },
		{ href: '/admin/plugins', icon: Puzzle, label: m.nav_plugins }
	]
};

export function buildNavigation(pluginNavItems: PluginNavigationItem[], matterLabel: () => string, addons: {id: string; navigation: {path: string; label: string}[] | null}[] = [], operator = false): Navigation {
	const hasCalendar = addons.some(module => module.id === 'calendar');
	return {
		practice: practiceLinks(matterLabel).flatMap(link => link.href === '/boards' && hasCalendar
			? [link, { href: '/calendar', label: () => 'Calendar', icon: Calendar }]
			: [link]),
		addons: addons.filter(module => module.id !== 'calendar' && module.navigation?.length).map(module => ({
			id: module.id,
			label: () => module.id,
			icon: Box,
			items: (module.navigation ?? []).map(item => ({ href: item.path, label: () => item.label }))
		})),
		plugins: pluginNavItems.length
			? {
					id: 'plugins',
					label: m.nav_pluginPages,
					icon: Puzzle,
					items: pluginNavItems.map((item) => ({ href: item.path, icon: Puzzle, label: () => item.label }))
				}
			: null,
		settings: {
			...settingsGroup,
			items: operator ? settingsGroup.items : settingsGroup.items.filter((item) => item.href !== '/admin/plugins')
		}
	};
}

/** Every destination in rail order, for workspace search. */
export function navigationLinks(nav: Navigation): NavLink[] {
	const groups = [...nav.addons, ...(nav.plugins ? [nav.plugins] : []), nav.settings];
	return [...nav.practice, ...groups.flatMap((group) => group.items)];
}

export function isActivePath(pathname: string, link: Pick<NavLink, 'href' | 'exact'>): boolean {
	return pathname === link.href || (!link.exact && pathname.startsWith(`${link.href}/`));
}

/** Keeps the active tenant on every navigation link. */
export function withTenant(path: string, tenantId: string | null): string {
	if (!tenantId) return path;
	const url = new URL(path, 'https://workspace.invalid');
	url.searchParams.set('tenant', tenantId);
	return url.pathname + url.search + url.hash;
}
