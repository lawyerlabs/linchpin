import { flushSync } from "svelte";
import { useFlash } from "#lib/composables/useFlash.svelte.ts";

// Runes need a .svelte.ts module; the test file itself cannot call $effect.root.
// flushSync registers the helper's $effect teardown before the caller destroys the root.
export function mountFlash(): {
  flash: ReturnType<typeof useFlash>;
  destroy: () => void;
} {
  let flash!: ReturnType<typeof useFlash>;
  const destroy = $effect.root(() => {
    flash = useFlash();
  });
  flushSync();
  return { flash, destroy };
}
