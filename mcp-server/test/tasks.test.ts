import { expect, spyOn, test } from 'bun:test';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { tools, handleToolCall } from '../src/tools/index';
import { registerTaskTools } from '../src/tools/tasks';

test('task calls follow the current session and preserve PATCH clearing', async () => {
  const server = new McpServer({ name: 'tasks', version: 'test' });
  let session: { accessToken: string; tenantId: string } | null = null;
  const base = 'https://linchpin.example.com';
  registerTaskTools(server, base, () => session);
  const fetch = spyOn(globalThis, 'fetch').mockImplementation(async () => Response.json({}));
  const client = new Client({ name: 'test', version: '1' });
  const [local, remote] = InMemoryTransport.createLinkedPair();
  await Promise.all([client.connect(local), server.connect(remote)]);
  try {
    const productionNames = tools.map(tool => tool.name);
    for (const { name } of (await client.listTools()).tools) {
      expect(productionNames).not.toContain(name);
      expect((await handleToolCall(name, {})).content[0].text).toContain('Unknown tool');
    }
    const task_id = crypto.randomUUID();
    const patch = { name: 'update_task', arguments: { task_id, whole_matter: true, assignee_user_id: null } };
    expect((await client.callTool(patch)).isError).toBe(true);
    for (const token of ['first', 'second']) {
      session = { accessToken: token, tenantId: crypto.randomUUID() };
      await client.callTool(patch);
      expect(fetch).toHaveBeenLastCalledWith(base + '/api/v1/tenants/' + session.tenantId + '/tasks/' + task_id, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
        body: '{"whole_matter":true,"assignee_user_id":null}',
      });
    }
    const matter_id = crypto.randomUUID();
    await client.callTool({ name: 'list_matter_tasks', arguments: { matter_id, whole_matter: true } });
    expect(fetch.mock.lastCall?.[0]).toBe(base + '/api/v1/tenants/' + session!.tenantId + '/matters/' + matter_id + '/tasks?whole_matter=true');
    const denied = await client.callTool({ name: 'list_my_deadlines', arguments: {
      period: 'upcoming', user_id: crypto.randomUUID(),
    } });
    expect(denied.isError).toBe(true);
    session = { accessToken: 'second', tenantId: '' };
    expect((await client.callTool(patch)).isError).toBe(true);
    session = null;
    expect((await client.callTool(patch)).isError).toBe(true);
    expect(fetch).toHaveBeenCalledTimes(3);
  } finally {
    fetch.mockRestore();
    await client.close();
    await server.close();
  }
});
