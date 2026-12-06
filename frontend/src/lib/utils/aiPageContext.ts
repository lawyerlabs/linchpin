import * as m from '#lib/paraglide/messages.js';

type Page = { label: () => string };

/** Page label by first path segment (the `page_context` the server receives). */
const pages: Record<string, Page> = {
	dashboard: { label: m.nav_today },
	matters: { label: () => '' },
	contacts: { label: m.nav_contacts },
	boards: { label: m.nav_workflows },
	settings: { label: m.nav_settings },
	documents: { label: m.nav_documents },
	files: { label: m.files_title }
};

/** Label for the page chip; `matters` uses the workspace's own word. Unknown pages get no chip. */
export function pageLabel(section: string, matterPlural: string): string | null {
	if (section === 'matters') return matterPlural;
	return pages[section]?.label() ?? null;
}
