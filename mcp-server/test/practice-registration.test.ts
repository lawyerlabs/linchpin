import { expect, test } from 'bun:test';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { handleToolCall, tools } from '../src/tools/index';
import { registerTaskTools } from '../src/tools/tasks';

const financeTools = [
  'list_invoices', 'create_invoice', 'get_account_balance', 'generate_report',
  'record_payment', 'get_chart_of_accounts', 'reset_demo_data',
];

test('registration exposes only practice tools and no Finance tools', async () => {
  const server = new McpServer({ name: 'practice', version: 'test' });
  registerTaskTools(server, 'https://linchpin.example.com', () => null);
  const client = new Client({ name: 'test', version: '1' });
  const [local, remote] = InMemoryTransport.createLinkedPair();
  await Promise.all([client.connect(local), server.connect(remote)]);
  try {
    const names = tools.map(tool => tool.name);
    expect(names).toEqual(['list_contacts']);
    const registered = (await client.listTools()).tools.map(tool => tool.name);
    expect(registered).toContain('list_board_tasks');
    expect(registered).toContain('update_task');
    for (const name of financeTools) {
      expect(names).not.toContain(name);
      expect(registered).not.toContain(name);
      expect((await handleToolCall(name, {})).content[0].text).toContain('Unknown tool');
    }
  } finally {
    await client.close();
    await server.close();
  }
});
