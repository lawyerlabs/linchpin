import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { z } from 'zod';
import { requestAPI } from '../api.js';

// The host reads its authenticated session and selected tenant again for each call.
export function registerTaskTools(
  server: McpServer,
  apiBase: string,
  currentSession: () => { accessToken: string; tenantId: string } | null,
) {
  const id = z.uuid();
  function request(method: string, path: string, body?: unknown) {
    const session = currentSession();
    if (!session?.accessToken) throw new Error('Sign in to Linchpin to use task tools.');
    const tenant = id.parse(session.tenantId);
    return requestAPI(apiBase, session.accessToken, method, `/api/v1/tenants/${tenant}${path}`, body);
  }

  const date = z.iso.date();
  const pagination = {
    limit: z.int().min(1).max(200).optional(),
    offset: z.int().nonnegative().optional(),
  };
  const filters = {
    ...pagination, column_id: id.optional(), assignee: id.optional(),
    whole_matter: z.boolean().optional(), pending_review: z.boolean().optional(),
    needs_my_review: z.boolean().optional(),
    due_before: date.optional(), due_after: date.optional(),
  };
  function query(path: string, filters: Record<string, string | number | boolean | undefined>) {
    const params = new URLSearchParams();
    for (const [key, value] of Object.entries(filters)) {
      if (value !== undefined) params.set(key, String(value));
    }
    return params.size ? path + '?' + params : path;
  }

  function tool<S extends z.ZodRawShape>(
    name: string, description: string, shape: S,
    run: (args: z.infer<z.ZodObject<S>>) => Promise<unknown>,
  ) {
    const inputSchema = z.strictObject(shape);
    server.registerTool<never, typeof inputSchema>(name, { description, inputSchema }, async args => {
      const result = await run(args);
      return { content: [{ type: 'text', text: JSON.stringify(result ?? null) }] };
    });
  }

  tool('list_board_tasks', 'List accessible tasks and their filtered total on a board.',
    { board_id: id, ...filters }, args => request('GET', query('/tasks', args)));
  tool('list_matter_tasks', 'List tasks in one matter.',
    { matter_id: id, ...filters }, ({ matter_id, ...params }) =>
      request('GET', query(`/matters/${matter_id}/tasks`, params)));
  tool('list_my_deadlines', 'List your incomplete assigned tasks. Upcoming includes today in the tenant timezone.',
    { period: z.enum(['overdue', 'upcoming']), ...pagination }, args => request('GET', query('/deadlines', args)));
  tool('get_task', 'Read a task.', { task_id: id }, ({ task_id }) => request('GET', `/tasks/${task_id}`));
  tool('get_task_history', 'Read audited task changes.', { task_id: id },
    ({ task_id }) => request('GET', `/tasks/${task_id}/history`));

  const taskFields = {
    title: z.string().min(1), description: z.string().optional(), whole_matter: z.boolean().optional(),
    assignee_user_id: id.nullable().optional(), due_date: date.nullable().optional(),
  };
  tool('create_task', 'Create a task in a matter and board column.',
    { matter_id: id, board_id: id, column_id: id, ...taskFields },
    ({ matter_id, ...body }) => request('POST', `/matters/${matter_id}/tasks`, body));
  tool('update_task', 'Edit, assign or move a task. Omit fields to retain them. Null clears assignee or due date.',
    { task_id: id, ...taskFields, title: taskFields.title.optional(), column_id: id.optional() },
    ({ task_id, ...body }) => request('PATCH', `/tasks/${task_id}`, body));

  const name = z.string().min(1);
  tool('list_task_boards', 'List workflow boards.', {}, () => request('GET', '/task-boards'));
  tool('create_task_board', 'Create a workflow board.', { name }, body => request('POST', '/task-boards', body));
  tool('rename_task_board', 'Rename a workflow board.', { board_id: id, name },
    ({ board_id, ...body }) => request('PUT', `/task-boards/${board_id}`, body));

  const column = { name, position: z.int().nonnegative(), completed: z.boolean() };
  const columns = (board: string) => `/task-boards/${board}/columns`;
  tool('list_task_columns', 'List configured columns.', { board_id: id },
    ({ board_id }) => request('GET', columns(board_id)));
  tool('create_task_column', 'Create a board column.', { board_id: id, ...column },
    ({ board_id, ...body }) => request('POST', columns(board_id), body));
  tool('update_task_column', 'Set the name, position and completion status of a column.',
    { board_id: id, column_id: id, ...column },
    ({ board_id, column_id, ...body }) => request('PUT', `${columns(board_id)}/${column_id}`, body));
  tool('delete_task_column', 'Delete an unused column.', { board_id: id, column_id: id },
    ({ board_id, column_id }) => request('DELETE', `${columns(board_id)}/${column_id}`));

  const templates = (board: string) => `/task-boards/${board}/templates`;
  const template = { name, items: z.array(z.strictObject({
    column_id: id, title: taskFields.title, description: taskFields.description,
  })).min(1) };
  tool('list_task_templates', 'List reusable templates on a board.', { board_id: id },
    ({ board_id }) => request('GET', templates(board_id)));
  tool('create_task_template', 'Create a reusable task template.', { board_id: id, ...template },
    ({ board_id, ...body }) => request('POST', templates(board_id), body));
  tool('update_task_template', 'Replace the template used for future tasks.', { board_id: id, template_id: id, ...template },
    ({ board_id, template_id, ...body }) => request('PUT', `${templates(board_id)}/${template_id}`, body));
  tool('apply_task_template', 'Create tasks from a template for one matter.', { matter_id: id, template_id: id },
    ({ matter_id, template_id }) => request('POST', `/matters/${matter_id}/task-templates/${template_id}/apply`));
}
