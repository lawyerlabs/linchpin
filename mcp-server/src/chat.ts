// Private stdio child of one authenticated Linchpin chat turn.
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { registerTaskTools } from './tools/tasks.js';

const { LINCHPIN_CHAT_TOKEN: accessToken, LINCHPIN_CHAT_TENANT: tenantId, LINCHPIN_CHAT_PORT: port } = process.env;
if (!accessToken || !tenantId || !port || !/^\d+$/.test(port)) {
  throw new Error('An authenticated chat turn is required.');
}
const server = new McpServer({ name: 'linchpin-chat', version: '1' });
registerTaskTools(server, 'http://127.0.0.1:' + port, () => ({ accessToken, tenantId }));
await server.connect(new StdioServerTransport());
