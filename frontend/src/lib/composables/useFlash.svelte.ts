export const FLASH_DURATION_MS = 3000;

// Route-local success flash that auto-clears and cancels its timer on component teardown.
// Must be called during component initialization.
export function useFlash() {
  let message = $state("");
  let timer: ReturnType<typeof setTimeout> | undefined;

  $effect(() => () => clearTimeout(timer));

  function flash(text: string): void {
    clearTimeout(timer);
    message = text;
    timer = setTimeout(() => (message = ""), FLASH_DURATION_MS);
  }

  function clear(): void {
    clearTimeout(timer);
    message = "";
  }

  return {
    get message() {
      return message;
    },
    flash,
    clear,
  };
}
