import { writable } from 'svelte/store';
import type { JournalProposal } from '#lib/api.ts';

// In-memory, single-use handoff to the journal editor. No proposal goes into the URL or session storage.
export const journalProposalHandoff = writable<{ tenantID: string; proposal: JournalProposal } | null>(null);
