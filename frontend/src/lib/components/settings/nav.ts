import type { Component } from 'svelte';
import Building2 from '@lucide/svelte/icons/building-2';
import Users from '@lucide/svelte/icons/users';
import ScrollText from '@lucide/svelte/icons/scroll-text';
import Mail from '@lucide/svelte/icons/mail';
import Puzzle from '@lucide/svelte/icons/puzzle';
import Server from '@lucide/svelte/icons/server';
import ShieldCheck from '@lucide/svelte/icons/shield-check';
import KeyRound from '@lucide/svelte/icons/key-round';
import Blocks from '@lucide/svelte/icons/blocks';
import { can } from '#lib/utils/permissions.ts';
import * as m from '#lib/paraglide/messages.js';

/** Whose data a settings page changes: the selected workspace, or only the signed-in person. */
export type SettingsScope = 'workspace' | 'personal';

export type SettingsLink = {
	href: string;
	label: () => string;
	description: () => string;
	icon: Component;
	/** Only owners and admins see it. The API enforces access either way; this only decides what is listed. */
	adminOnly?: boolean;
	/** Only instance operators see it. */
	operatorOnly?: boolean;
};

export type SettingsGroup = {
	id: string;
	label: () => string;
	scope: SettingsScope;
	links: SettingsLink[];
};

/** Every settings destination, workspace groups first and the person's own settings last (#234). */
export const settingsGroups: SettingsGroup[] = [
	{
		id: 'practice',
		label: m.settings_groupPractice,
		scope: 'workspace',
		links: [
			{ href: '/settings/company', label: m.settings_companyProfile, description: m.settings_companyProfileDesc, icon: Building2 },
			{ href: '/settings/modules', label: m.settings_modules, description: m.settings_modulesDesc, icon: Blocks, adminOnly: true }
		]
	},
	{
		id: 'team',
		label: m.settings_groupTeam,
		scope: 'workspace',
		links: [
			{ href: '/settings/users', label: m.teamAgents_team, description: m.teamAgents_teamDescription, icon: Users },
			{ href: '/settings/audit', label: m.settings_audit, description: m.settings_auditDesc, icon: ScrollText, adminOnly: true }
		]
	},
	{
		id: 'integrations',
		label: m.settings_groupIntegrations,
		scope: 'workspace',
		links: [
			{ href: '/settings/email', label: m.settings_emailSettings, description: m.settings_emailSettingsDesc, icon: Mail, adminOnly: true },
			{ href: '/settings/plugins', label: m.settings_plugins, description: m.settings_pluginsDesc, icon: Puzzle, adminOnly: true },
			{ href: '/admin/plugins', label: m.settings_adminPlugins, description: m.settings_adminPluginsDesc, icon: Server, operatorOnly: true }
		]
	},
	{
		id: 'account',
		label: m.settings_groupAccount,
		scope: 'personal',
		links: [
			{ href: '/settings/security', label: m.settings_security, description: m.settings_securityDesc, icon: ShieldCheck },
			{ href: '/settings/api-access', label: m.settings_apiAccess, description: m.settings_apiAccessDesc, icon: KeyRound }
		]
	}
];

/** Groups and links this role should see. Groups left empty disappear. */
export function visibleSettingsGroups(
	role: string | null | undefined,
	isInstanceOperator = false,
	groups = settingsGroups
): SettingsGroup[] {
	const admin = can(role, 'settings');
	return groups
		.map((group) => ({
			...group,
			links: group.links.filter((link) => (admin || !link.adminOnly) && (isInstanceOperator || !link.operatorOnly))
		}))
		.filter((group) => group.links.length > 0);
}

/** Links whose label, description or group name contains the query, ignoring case. */
export function filterSettingsGroups(groups: SettingsGroup[], query: string): SettingsGroup[] {
	const q = query.trim().toLowerCase();
	if (!q) return groups;
	return groups
		.map((group) => ({
			...group,
			links: group.links.filter((link) =>
				`${link.label()} ${link.description()} ${group.label()}`.toLowerCase().includes(q)
			)
		}))
		.filter((group) => group.links.length > 0);
}

/** The link for a path, matching sub-paths too (/settings/users/x belongs to /settings/users). */
export function activeSettingsLink(pathname: string, groups = settingsGroups): SettingsLink | null {
	for (const group of groups) {
		for (const link of group.links) {
			if (pathname === link.href || pathname.startsWith(`${link.href}/`)) return link;
		}
	}
	return null;
}
