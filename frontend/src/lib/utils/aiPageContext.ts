import * as m from '#lib/paraglide/messages.js';

type Page = { label: () => string; suggestions: (() => string)[] };

/** Page label and suggestions by first path segment (the `page_context` the server receives). */
const pages: Record<string, Page> = {
	dashboard: { label: m.nav_today, suggestions: [m.assist_suggest_dashboard1, m.assist_suggest_dashboard2, m.assist_suggest_dashboard3] },
	matters: { label: () => '', suggestions: [m.assist_suggest_matters1, m.assist_suggest_matters2, m.assist_suggest_matters3] },
	contacts: { label: m.nav_contacts, suggestions: [m.assist_suggest_contacts1, m.assist_suggest_contacts2] },
	boards: { label: m.nav_workflows, suggestions: [m.assist_suggest_boards1, m.assist_suggest_boards2] },
	settings: { label: m.nav_settings, suggestions: [m.assist_suggest_settings1, m.assist_suggest_settings2] },
	documents: { label: m.nav_documents, suggestions: [] },
	files: { label: m.files_title, suggestions: [] }
};

/** Label for the page chip; `matters` uses the workspace's own word. Unknown pages get no chip. */
export function pageLabel(section: string, matterPlural: string): string | null {
	if (section === 'matters') return matterPlural;
	return pages[section]?.label() ?? null;
}

export function pageSuggestions(section: string): string[] {
	return pages[section]?.suggestions.map((text) => text()) ?? [];
}
