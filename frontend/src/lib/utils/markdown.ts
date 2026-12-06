import DOMPurify from 'dompurify';
import { marked } from 'marked';
import { chatNavigationTarget } from '#lib/utils/aiChat.ts';

// No images (tracking pixels), no raw HTML structure beyond simple prose and tables.
const ALLOWED_TAGS = ['p', 'br', 'strong', 'em', 'del', 'code', 'pre', 'blockquote', 'ul', 'ol', 'li', 'a',
	'h1', 'h2', 'h3', 'h4', 'hr', 'table', 'thead', 'tbody', 'tr', 'th', 'td'];
const ALLOWED_ATTR = ['href', 'target', 'rel'];

let purify: ReturnType<typeof DOMPurify> | undefined;
// Set for the duration of one synchronous sanitize call; read by the link hook.
let linkTenant = '';

function sanitizer() {
	if (purify) return purify;
	purify = DOMPurify();
	purify.addHook('afterSanitizeAttributes', (node) => {
		if (node.tagName !== 'A') return;
		const href = node.getAttribute('href') ?? '';
		const inApp = chatNavigationTarget(href, linkTenant);
		node.removeAttribute('target');
		node.removeAttribute('rel');
		if (inApp) {
			node.setAttribute('href', inApp);
		} else if (/^https:\/\//i.test(href)) {
			node.setAttribute('target', '_blank');
			node.setAttribute('rel', 'noopener noreferrer nofollow');
		} else {
			node.removeAttribute('href');
		}
	});
	return purify;
}

/**
 * Assistant reply text as sanitized HTML. Model output is untrusted: only the tags above
 * survive, in-app links keep the current tenant, https links open in a new tab, and every
 * other link loses its href. Call once a reply is complete, not per streamed delta.
 */
export function renderMarkdown(text: string, tenantId: string): string {
	const html = marked.parse(text, { async: false, gfm: true, breaks: true });
	linkTenant = tenantId;
	try {
		return sanitizer().sanitize(html, { ALLOWED_TAGS, ALLOWED_ATTR });
	} finally {
		linkTenant = '';
	}
}
