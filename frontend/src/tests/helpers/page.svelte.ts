// Reactive stand-in for `$app/state` so tests switch firms by changing the URL, like the sidebar does.
export const page = $state<{ url: URL; state?: Record<string, unknown> }>({
	url: new URL('http://localhost/dashboard?tenant=tenant-1')
});

export function setPageUrl(href: string) {
	page.url = new URL(href);
}
