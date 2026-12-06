import { requestAPI } from '../api.js';
import { Tool } from '@modelcontextprotocol/sdk/types.js';

// API configuration - set via environment variables
const API_BASE = process.env.LINCHPIN_API_URL || 'http://localhost:8080';
const API_TOKEN = process.env.LINCHPIN_API_TOKEN ?? '';

// Tool definitions
export const tools: Tool[] = [
  {
    name: 'list_contacts',
    description: 'List contacts (customers and vendors)',
    inputSchema: {
      type: 'object',
      properties: {
        tenant_id: {
          type: 'string',
          description: 'The tenant ID',
        },
        search: {
          type: 'string',
          description: 'Search term to filter contacts by name',
        },
        type: {
          type: 'string',
          enum: ['CUSTOMER', 'VENDOR', 'BOTH'],
          description: 'Filter by contact type',
        },
      },
      required: ['tenant_id'],
    },
  },
];

function apiRequest(method: string, path: string, body?: unknown) {
  return requestAPI(API_BASE, API_TOKEN, method, path, body);
}

// Handle tool calls
export async function handleToolCall(
  name: string,
  args: Record<string, unknown> | undefined
): Promise<{ isError?: boolean; content: Array<{ type: string; text: string }> }> {
  try {
    let result: unknown;

    switch (name) {
      case 'list_contacts': {
        const { tenant_id, search, type } = args as {
          tenant_id: string;
          search?: string;
          type?: string;
        };
        const params = new URLSearchParams();
        if (search) params.set('search', search);
        if (type) params.set('type', type);
        const query = params.toString() ? `?${params.toString()}` : '';
        result = await apiRequest('GET', `/api/v1/tenants/${tenant_id}/contacts${query}`);
        break;
      }

      default:
        throw new Error(`Unknown tool: ${name}`);
    }

    return {
      content: [
        {
          type: 'text',
          text: JSON.stringify(result, null, 2),
        },
      ],
    };
  } catch (error) {
    return {
      isError: true,
      content: [
        {
          type: 'text',
          text: `Error: ${error instanceof Error ? error.message : String(error)}`,
        },
      ],
    };
  }
}
