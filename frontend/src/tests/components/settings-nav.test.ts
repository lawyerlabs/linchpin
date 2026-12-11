import { describe, expect, it } from 'vitest';
import {
	activeSettingsLink,
	filterSettingsGroups,
	settingsGroups,
	visibleSettingsGroups
} from '#lib/components/settings/nav.ts';

const hrefs = (groups: ReturnType<typeof visibleSettingsGroups>) => groups.flatMap((g) => g.links.map((l) => l.href));

describe('settings destinations (#234)', () => {
	it('lists workspace groups first and the person’s own settings last', () => {
		expect(settingsGroups.map((g) => [g.label(), g.scope])).toEqual([
			['Practice', 'workspace'],
			['Team & access', 'workspace'],
			['Integrations', 'workspace'],
			['My account', 'personal']
		]);
	});

	it('shows owners and admins every non-instance destination', () => {
		for (const role of ['owner', 'admin']) {
			expect(hrefs(visibleSettingsGroups(role))).toEqual(hrefs(settingsGroups).filter((href) => href !== '/admin/plugins'));
		}
	});

	it('shows instance administration to operators regardless of tenant role', () => {
		expect(hrefs(visibleSettingsGroups('viewer', undefined, true))).toContain('/admin/plugins');
	});

	it('hides admin-only destinations from accountants and viewers, and drops empty groups', () => {
		for (const role of ['accountant', 'viewer']) {
			const groups = visibleSettingsGroups(role);
			expect(hrefs(groups)).not.toContain('/settings/audit');
			expect(hrefs(groups)).not.toContain('/settings/email');
			expect(hrefs(groups)).not.toContain('/settings/modules');
			expect(groups.map((g) => g.id)).not.toContain('integrations');
			expect(hrefs(groups)).toContain('/settings/security');
		}
	});

	it('lists everything while the role is still loading', () => {
		expect(hrefs(visibleSettingsGroups(null))).toEqual(hrefs(settingsGroups).filter((href) => href !== '/admin/plugins'));
	});

	it('keeps core email and plugin settings for owners without any Finance links', () => {
		const shown = hrefs(visibleSettingsGroups('owner'));
		expect(shown).toEqual(
			expect.arrayContaining(['/settings/company', '/settings/users', '/settings/audit', '/settings/email', '/settings/plugins', '/settings/security'])
		);
		for (const href of ['/settings/tax-codes', '/settings/interest', '/settings/cost-centers', '/settings/reminders']) {
			expect(shown).not.toContain(href);
		}
	});

	it('filters across both scopes by label, description or group name', () => {
		const all = visibleSettingsGroups('owner');
		expect(hrefs(filterSettingsGroups(all, 'PASSKEY'))).toEqual(['/settings/security']);
		// Only the Modules page, where Finance is activated; Finance's own settings live in the module.
		expect(hrefs(filterSettingsGroups(all, 'finance'))).toEqual(['/settings/modules']);
		expect(filterSettingsGroups(all, '  ')).toEqual(all);
		expect(filterSettingsGroups(all, 'no such setting')).toEqual([]);
	});

	it('matches the active page, including sub-paths', () => {
		expect(activeSettingsLink('/settings/users')?.href).toBe('/settings/users');
		expect(activeSettingsLink('/settings/users/invite')?.href).toBe('/settings/users');
		expect(activeSettingsLink('/settings/userss')).toBeNull();
		expect(activeSettingsLink('/settings')).toBeNull();
	});
});
