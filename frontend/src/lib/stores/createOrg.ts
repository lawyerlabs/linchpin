import { writable } from 'svelte/store';

/** Set to true to open the shell-level create-organisation dialog from any screen. */
export const openCreateOrg = writable(false);
