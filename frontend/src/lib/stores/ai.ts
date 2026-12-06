import { writable } from 'svelte/store';

// Workspace AI off switch (ADR-012). Hidden until the workspace says AI is on; the server enforces it on every AI call.
export const aiEnabled = writable(false);
