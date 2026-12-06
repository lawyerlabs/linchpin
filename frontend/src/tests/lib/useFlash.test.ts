import { afterEach, describe, expect, it, vi } from "vitest";
import { FLASH_DURATION_MS } from "#lib/composables/useFlash.svelte.ts";
import { mountFlash } from "./flash-harness.svelte.ts";

describe("useFlash", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows the message and clears it after FLASH_DURATION_MS", () => {
    vi.useFakeTimers();
    const { flash, destroy } = mountFlash();

    flash.flash("saved");
    expect(flash.message).toBe("saved");

    vi.advanceTimersByTime(FLASH_DURATION_MS - 1);
    expect(flash.message).toBe("saved");

    vi.advanceTimersByTime(1);
    expect(flash.message).toBe("");
    destroy();
  });

  it("restarts the timer when flashed again", () => {
    vi.useFakeTimers();
    const { flash, destroy } = mountFlash();

    flash.flash("first");
    vi.advanceTimersByTime(FLASH_DURATION_MS - 1);
    flash.flash("second");
    vi.advanceTimersByTime(FLASH_DURATION_MS - 1);
    expect(flash.message).toBe("second");

    vi.advanceTimersByTime(1);
    expect(flash.message).toBe("");
    destroy();
  });

  it("cancels the pending timer on teardown", () => {
    vi.useFakeTimers();
    const { flash, destroy } = mountFlash();

    flash.flash("bye");
    destroy();
    vi.advanceTimersByTime(FLASH_DURATION_MS);

    expect(flash.message).toBe("bye");
  });
});
