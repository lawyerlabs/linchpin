// Exercise the public ingress with the documented disposable demo identity.
const { chromium } = require('playwright');
const origin = 'https://linchpin.lawyerxlabs.com';

async function smoke() {
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext();
    const manifest = '/_app/version.json';
    const version = async base => {
      const response = await context.request.get(base + manifest);
      if (!response.ok()) throw Error('Frontend version manifest returned ' + response.status());
      return (await response.json()).version;
    };
    const localVersion = await version('http://127.0.0.1:7020');
    if (!localVersion || localVersion !== await version(origin)) throw Error('Public frontend differs from demo host');
    const login = await context.request.post(origin + '/api/v1/auth/login', {
      data: { email: 'demo1@example.com', password: 'demo12345' }
    });
    if (!login.ok()) throw Error('Demo login returned ' + login.status());
    const { access_token, refresh_token } = await login.json();
    if (!access_token || !refresh_token) throw Error('Demo login did not return tokens');
    const memberships = await context.request.get(origin + '/api/v1/me/tenants', {
      headers: { Authorization: 'Bearer ' + access_token }
    });
    if (!memberships.ok()) throw Error('Demo memberships returned ' + memberships.status());
    const id = (await memberships.json()).find(m => m.tenant.slug === 'demo1')?.tenant.id;
    if (!id) throw Error('Demo workspace is missing');
    await context.addInitScript(({ access_token, refresh_token }) => {
      localStorage.setItem('remember_me', 'true');
      localStorage.setItem('access_token', access_token);
      localStorage.setItem('refresh_token', refresh_token);
    }, { access_token, refresh_token });
    const page = await context.newPage();
    const path = '/api/v1/tenants/' + id + '/task-boards';
    const [boards] = await Promise.all([
      page.waitForResponse(r => r.url() === origin + path && r.request().method() === 'GET'),
      page.goto(origin + '/boards?tenant=' + encodeURIComponent(id))
    ]);
    if (!boards.ok()) throw Error('Authenticated task-boards returned ' + boards.status());
    if (!Array.isArray(await boards.json())) throw Error('Invalid task-boards response');
    await page.getByTestId('workflow-board-root').waitFor();
    await page.getByTestId('workflow-loading').waitFor({ state: 'hidden' });
    console.log('Public demo login, workspace membership and authenticated board passed.');
  } finally {
    await browser.close();
  }
}
smoke().catch(error => { console.error(error.message); process.exitCode = 1; });
