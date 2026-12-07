import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/svelte'
import { tick } from 'svelte'

const { apiMock, pageUrl } = vi.hoisted(() => ({
	apiMock: { getMyTenants: vi.fn() },
	pageUrl: { current: new URL('http://localhost/dashboard?tenant=t1') },
}))

vi.mock('#lib/api.ts', async () => ({
	...(await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts')),
	api: apiMock,
}))
vi.mock('$app/state', () => ({
	page: {
		get url() {
			return pageUrl.current
		},
	},
}))
vi.mock('$app/navigation', () => ({ goto: vi.fn() }))

import { resetTenantRole, getMemberships } from '#lib/stores/role.ts'
import TenantSelectorHarness from './fixtures/TenantSelectorHarness.svelte'

const acme = {
	tenant: { id: 't1', name: 'Acme Corp' },
	role: 'owner',
	is_default: true,
}
const beta = {
	tenant: { id: 't2', name: 'Beta LLP' },
	role: 'viewer',
	is_default: false,
}

describe('TenantSelector cached memberships', () => {
	beforeEach(() => {
		vi.clearAllMocks()
		resetTenantRole()
		pageUrl.current = new URL('http://localhost/dashboard?tenant=t1')
	})
	afterEach(() => cleanup())

	it('shows the firm name at once with a warm cache, with no placeholder and an enabled trigger', async () => {
		apiMock.getMyTenants.mockResolvedValue([acme])
		await getMemberships()

		render(TenantSelectorHarness, {})

		const trigger = screen.getByRole('button', { name: /Acme Corp/ })
		expect(trigger.textContent).not.toContain('…')
		expect((trigger as HTMLButtonElement).disabled).toBe(false)
	})

	it('keeps the firm name on screen while a refresh is in flight', async () => {
		apiMock.getMyTenants.mockResolvedValueOnce([acme])
		await getMemberships()

		let finish!: (value: unknown) => void
		apiMock.getMyTenants.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)))
		pageUrl.current = new URL('http://localhost/dashboard?tenant=t2')

		render(TenantSelectorHarness, {})
		await tick()
		await waitFor(() => expect(apiMock.getMyTenants).toHaveBeenCalledTimes(2))

		const trigger = screen.getByRole('button', { name: /organization/i })
		expect(trigger.textContent).not.toContain('…')
		expect((trigger as HTMLButtonElement).disabled).toBe(false)

		finish([acme, beta])
		await waitFor(() => expect(screen.getByRole('button', { name: /Beta LLP/ })).toBeTruthy())
	})

	it('shows the placeholder and disables the trigger only when there is no data at all', async () => {
		let finish!: (value: unknown) => void
		apiMock.getMyTenants.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)))

		render(TenantSelectorHarness, {})
		const trigger = screen.getByRole('button', { name: '…' })
		expect((trigger as HTMLButtonElement).disabled).toBe(true)

		finish([acme])
		await waitFor(() => expect(screen.getByRole('button', { name: /Acme Corp/ })).toBeTruthy())
	})

	it('forces exactly one refresh when the URL names a tenant the list does not have', async () => {
		apiMock.getMyTenants.mockResolvedValueOnce([acme])
		await getMemberships()
		apiMock.getMyTenants.mockClear()
		apiMock.getMyTenants.mockResolvedValue([acme, beta])

		pageUrl.current = new URL('http://localhost/dashboard?tenant=t2')
		render(TenantSelectorHarness, {})

		await waitFor(() => expect(screen.getByRole('button', { name: /Beta LLP/ })).toBeTruthy())
		expect(apiMock.getMyTenants).toHaveBeenCalledTimes(1)
	})
})
