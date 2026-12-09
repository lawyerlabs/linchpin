import { writable } from 'svelte/store';

// Module ids the signed-in person may write in the tenant on screen, from the layout's listModules call.
// The server checks every write; this only decides which controls to offer. An expired receipt is readable, not writable.
export const writableModules = writable<ReadonlySet<string>>(new Set());

// Module ids the signed-in person may read in the tenant on screen, from the same call.
export const readableModules = writable<ReadonlySet<string>>(new Set());
