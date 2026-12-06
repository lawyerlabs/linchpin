// Resets demo user 1 and adds fictional practice records through the normal API.
// Run only with a disposable database and document directory:
// LINCHPIN_DISPOSABLE_DEMO=true LINCHPIN_DEMO_URL=http://127.0.0.1:18080 \
// DEMO_RESET_SECRET=... node scripts/seed-local-practice-demo.mjs
import assert from 'node:assert/strict';

const { LINCHPIN_DISPOSABLE_DEMO, LINCHPIN_DEMO_URL, DEMO_RESET_SECRET } = process.env;
assert.equal(LINCHPIN_DISPOSABLE_DEMO, 'true', 'Use a disposable local demo stack');
const api = new URL(LINCHPIN_DEMO_URL);
assert(
	api.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(api.hostname) &&
		api.pathname === '/' && !api.username && !api.password && !api.search && !api.hash,
	'LINCHPIN_DEMO_URL must be a loopback HTTP origin'
);
assert(DEMO_RESET_SECRET, 'DEMO_RESET_SECRET is required');

let accessToken;
async function request(path, { method = 'GET', json, form, reset = false } = {}) {
	const response = await fetch(new URL(path, api), {
		method,
		redirect: 'error',
		headers: {
			...(reset ? { 'X-Demo-Secret': DEMO_RESET_SECRET } : {}),
			...(accessToken ? { Authorization: `Bearer ${accessToken}` } : {}),
			...(json ? { 'Content-Type': 'application/json' } : {})
		},
		body: json ? JSON.stringify(json) : form
	});
	assert(response.ok, `${method} ${path}: ${response.status} ${response.ok ? '' : await response.text()}`);
	if (response.status !== 204) return response.json();
}

await request('/api/demo/reset?user=1', { method: 'POST', reset: true });
const session = await request('/api/v1/auth/login', {
	method: 'POST',
	json: { email: 'demo1@example.com', password: 'demo12345' }
});
accessToken = session.access_token;
const actor = await request('/api/v1/me');
const memberships = await request('/api/v1/me/tenants');
const tenant = memberships.find(({ tenant }) => tenant.slug === 'demo1')?.tenant;
assert(tenant, 'Reset did not create the demo1 tenant');
const root = `/api/v1/tenants/${tenant.id}`;
const get = (path) => request(root + path);
const post = (path, json = {}) => request(root + path, { method: 'POST', json });

const demoDate = (days) => {
	const date = new Date();
	date.setUTCDate(date.getUTCDate() + days);
	return date.toISOString().slice(0, 10);
};

const contacts = await get('/contacts');
const client = contacts.find(({ code }) => code === 'C001');
const secondClient = contacts.find(({ code }) => code === 'C002');
assert(client && secondClient, 'Expected the seeded Lakeshore and Rideau contacts');

const lease = await post(`/contacts/${client.id}/matters`, { name: 'Harbour lease renewal' });
const incorporation = await post(`/contacts/${secondClient.id}/matters`, {
	name: 'Rideau subsidiary incorporation'
});
await request(root + `/matters/${lease.id}/metadata`, {
	method: 'PUT',
	json: { reference: 'DEMO-LEASE', responsible_lawyer_id: actor.id, next_key_date: demoDate(5) }
});

const board = await post('/task-boards', { name: 'Client work' });
const columns = [];
for (const [position, name] of ['Intake', 'Drafting', 'Review', 'Complete'].entries()) {
	columns.push(await post(`/task-boards/${board.id}/columns`, {
		name, position, completed: name === 'Complete'
	}));
}
for (const [matter, column, title, due] of [
	[incorporation, columns[0], 'Confirm directors and registered office', 3],
	[lease, columns[1], 'Prepare renewal clause revisions', -1],
	[lease, columns[2], 'Review client instructions', 0],
	[lease, columns[3], 'Open lease renewal file', -4]
]) {
	await post(`/matters/${matter.id}/tasks`, {
		board_id: board.id, column_id: column.id, title, due_date: demoDate(due),
		assignee_user_id: actor.id
	});
}


const scope = `?tenant=${tenant.id}`;
console.log([
	'Seeded demo1@example.com with fictional practice records.',
	`Home       /dashboard${scope}`,
	`Matter     /matters/${lease.id}${scope}`,
	`Workflows  /boards${scope}&board=${board.id}`
].join('\n'));
