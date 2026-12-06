import '@testing-library/jest-dom/vitest';
import { configure } from '@testing-library/svelte';
import { vi } from 'vitest';

// findBy* and waitFor give up after 1s by default, which full-page renders exceed on the shared
// CI runners (see vitest.config.ts).
if (process.env.CI) configure({ asyncUtilTimeout: 5000 });

// Mock window.matchMedia
Object.defineProperty(window, 'matchMedia', {
	writable: true,
	value: vi.fn().mockImplementation((query) => ({
		matches: false,
		media: query,
		onchange: null,
		addListener: vi.fn(),
		removeListener: vi.fn(),
		addEventListener: vi.fn(),
		removeEventListener: vi.fn(),
		dispatchEvent: vi.fn()
	}))
});

// Mock localStorage
const localStorageMock = {
	getItem: vi.fn(),
	setItem: vi.fn(),
	removeItem: vi.fn(),
	clear: vi.fn()
};
Object.defineProperty(window, 'localStorage', { value: localStorageMock });

// Mock document.cookie
let cookieValue = '';
Object.defineProperty(document, 'cookie', {
	get: () => cookieValue,
	set: (value: string) => {
		cookieValue = value;
	}
});

// JSDOM has no layout engine. Give virtualized controls a viewport in component tests.
class TestResizeObserver {
	constructor(private callback: ResizeObserverCallback) {}
	observe(target: Element) {
		const contentRect = new DOMRect(0, 0, 1600, 720);
		const size = [{ inlineSize: contentRect.width, blockSize: contentRect.height }];
		this.callback([{ target, contentRect, borderBoxSize: size, contentBoxSize: size, devicePixelContentBoxSize: size }], this);
	}
	unobserve() {}
	disconnect() {}
}
globalThis.ResizeObserver ??= TestResizeObserver;
