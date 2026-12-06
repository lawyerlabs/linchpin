import { expect, test, type APIRequestContext, type CDPSession, type Page } from '@playwright/test';

/**
 * #206 acceptance with Chrome's virtual authenticator: enroll two keys, sign in with each, remove
 * one, sign in with the rest. Also cancelled prompts, password fallback, lost-device recovery and
 * cross-account isolation. Accounts are disposable and synthetic.
 */
const API = process.env.PUBLIC_API_URL || 'http://localhost:18206';
const run = Date.now().toString(36);
const alice = { email: `pk-alice-${run}@example.com`, password: `synthetic-${run}-a`, name: 'Alice Example' };
const bob = { email: `pk-bob-${run}@example.com`, password: `synthetic-${run}-b`, name: 'Bob Example' };

type Credential = Record<string, unknown>;

async function register(request: APIRequestContext, user: typeof alice) {
	const res = await request.post(`${API}/api/v1/auth/register`, { data: user });
	expect(res.status(), await res.text()).toBe(201);
}

async function apiLogin(request: APIRequestContext, user: typeof alice) {
	const res = await request.post(`${API}/api/v1/auth/login`, { data: { email: user.email, password: user.password } });
	expect(res.ok()).toBeTruthy();
	return (await res.json()) as { access_token: string; refresh_token: string };
}

/** A fresh virtual platform authenticator, optionally preloaded with saved credentials. */
async function authenticator(cdp: CDPSession, credentials: Credential[] = [], verified = true) {
	const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', {
		options: {
			protocol: 'ctap2',
			transport: 'internal',
			hasResidentKey: true,
			hasUserVerification: true,
			isUserVerified: verified,
			automaticPresenceSimulation: true
		}
	});
	for (const credential of credentials) {
		await cdp.send('WebAuthn.addCredential', { authenticatorId, credential: credential as never });
	}
	return authenticatorId;
}

async function savedCredentials(cdp: CDPSession, authenticatorId: string) {
	const { credentials } = await cdp.send('WebAuthn.getCredentials', { authenticatorId });
	return credentials as unknown as Credential[];
}

async function signOut(page: Page) {
	await page.evaluate(() => {
		localStorage.clear();
		sessionStorage.clear();
	});
}

async function passwordSignIn(page: Page, user: typeof alice) {
	await page.goto('/login');
	await page.locator('#email').fill(user.email);
	await page.locator('#password').fill(user.password);
	await page.locator('form button[type="submit"]').click();
	await page.waitForURL('**/dashboard**');
}

async function passkeySignIn(page: Page) {
	await page.goto('/login');
	await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
}

async function enroll(page: Page, user: typeof alice, label: string) {
	await page.goto('/settings/security');
	await page.getByRole('button', { name: 'Add a passkey' }).click();
	await expect(page.getByRole('heading', { name: 'Add a passkey' })).toBeFocused();
	await page.getByLabel('Name').fill(label);
	await page.getByLabel('Confirm your current password').fill(user.password);
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByText(`Passkey “${label}” added.`)).toBeVisible();
}

async function whoAmI(page: Page) {
	return page.evaluate(async (api) => {
		const token = sessionStorage.getItem('access_token') || localStorage.getItem('access_token');
		const res = await fetch(`${api}/api/v1/me`, { headers: { Authorization: `Bearer ${token}` } });
		return (await res.json()).email as string;
	}, API);
}

test('two passkeys: enroll, sign in with each, remove one, recover', async ({ page, request }) => {
	await register(request, alice);
	await register(request, bob);
	const cdp = await page.context().newCDPSession(page);
	await cdp.send('WebAuthn.enable');

	// Cancelled enrollment changes nothing. Required user verification that fails is what a
	// dismissed prompt looks like to the page: NotAllowedError.
	await passwordSignIn(page, alice);
	let id = await authenticator(cdp, [], false);
	await page.goto('/settings/security');
	await page.getByRole('button', { name: 'Add a passkey' }).click();
	await page.getByLabel('Confirm your current password').fill(alice.password);
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByText('The passkey prompt was cancelled. Nothing changed.')).toBeVisible();
	await expect(page.getByText('You have no passkeys yet.')).toBeVisible();
	await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: id });

	// A wrong confirmation password is refused without signing the person out.
	id = await authenticator(cdp);
	await page.getByRole('button', { name: 'Add a passkey' }).click();
	await page.getByLabel('Confirm your current password').fill('not-the-password');
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByText('That password is not correct.')).toBeVisible();
	await expect(page).toHaveURL(/\/settings\/security/);
	await page.getByRole('button', { name: 'Cancel' }).click();

	// Enroll two keys, each on its own device.
	await enroll(page, alice, 'Laptop');
	let laptop = await savedCredentials(cdp, id);
	await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: id });
	id = await authenticator(cdp);
	await enroll(page, alice, 'Phone');
	let phone = await savedCredentials(cdp, id);
	await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: id });
	expect(laptop).toHaveLength(1);
	expect(phone).toHaveLength(1);
	await expect(page.getByRole('row')).toHaveCount(3); // header + 2

	// Sign in with each key, no email typed. Re-read the key afterwards: its sign counter moved on,
	// and replaying an older counter would look like a cloned authenticator.
	const signInWith = async (key: Credential[]) => {
		await signOut(page);
		id = await authenticator(cdp, key);
		await passkeySignIn(page);
		await page.waitForURL('**/dashboard**');
		expect(await whoAmI(page)).toBe(alice.email);
		const updated = await savedCredentials(cdp, id);
		await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: id });
		return updated;
	};
	laptop = await signInWith(laptop);
	phone = await signInWith(phone);

	// Cancelled sign-in stays on the login page with a calm notice.
	await signOut(page);
	id = await authenticator(cdp, phone, false);
	await passkeySignIn(page);
	await expect(page.getByText('The passkey prompt was cancelled. Nothing changed.')).toBeVisible();
	await expect(page).toHaveURL(/\/login/);
	await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: id });

	// Lost laptop: Bob sees none of Alice's keys and cannot remove them.
	const bobTokens = await apiLogin(request, bob);
	const aliceTokens = await apiLogin(request, alice);
	const aliceKeys = (await (
		await request.get(`${API}/api/v1/me/passkeys`, { headers: { Authorization: `Bearer ${aliceTokens.access_token}` } })
	).json()) as Array<{ id: string; label: string }>;
	const laptopId = aliceKeys.find((key) => key.label === 'Laptop')!.id;
	const bobList = await request.get(`${API}/api/v1/me/passkeys`, { headers: { Authorization: `Bearer ${bobTokens.access_token}` } });
	expect(await bobList.json()).toEqual([]);
	const bobDelete = await request.delete(`${API}/api/v1/me/passkeys/${laptopId}`, {
		headers: { Authorization: `Bearer ${bobTokens.access_token}` },
		data: { password: bob.password }
	});
	expect(bobDelete.status()).toBe(404);

	// Password fallback still works; Alice removes the lost key and signs out everywhere.
	await passwordSignIn(page, alice);
	await page.goto('/settings/security');
	await page.getByRole('button', { name: 'Remove Laptop' }).click();
	await page.getByLabel('Confirm your current password').fill(alice.password);
	await page.getByRole('button', { name: 'Remove', exact: true }).click();
	await expect(page.getByText('Passkey “Laptop” removed.')).toBeVisible();
	page.once('dialog', (dialog) => dialog.accept());
	await page.getByRole('button', { name: 'Sign out everywhere' }).click();
	await expect(page.getByText(/All your sessions are signed out/)).toBeVisible();
	const staleRefresh = await request.post(`${API}/api/v1/auth/refresh`, { data: { refresh_token: aliceTokens.refresh_token } });
	expect(staleRefresh.status()).toBe(401);

	// The removed key no longer signs in; the remaining one does.
	await signOut(page);
	id = await authenticator(cdp, laptop);
	await passkeySignIn(page);
	await expect(page.getByText(/could not be verified/)).toBeVisible();
	await expect(page).toHaveURL(/\/login/);
	await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: id });

	await signInWith(phone);
});
