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

  it("keeps a newer message when an older timer would have fired", () => {
    vi.useFakeTimers();
    const { flash, destroy } = mountFlash();

    flash.flash("old");
    vi.advanceTimersByTime(FLASH_DURATION_MS - 1);
    flash.flash("new");

    // The first timer's deadline passes here; it must not clear "new".
    vi.advanceTimersByTime(1);
    expect(flash.message).toBe("new");

    vi.advanceTimersByTime(FLASH_DURATION_MS - 1);
    expect(flash.message).toBe("");
    destroy();
  });

  it("clear removes the message and cancels its timer", () => {
    vi.useFakeTimers();
    const { flash, destroy } = mountFlash();

    flash.flash("saved");
    flash.clear();
    expect(flash.message).toBe("");

    flash.flash("again");
    vi.advanceTimersByTime(FLASH_DURATION_MS - 1);
    expect(flash.message).toBe("again");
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
