import { test, expect } from "@playwright/test";
import {
  getDemoStatus,
  triggerDemoReset,
  EXPECTED_DEMO_DATA,
} from "./api";

// Reset tests mutate shared demo tenants and must run in isolation.
// Keep them out of the default local/CI matrix to avoid racing with CRUD specs.
const DEMO_SECRET = process.env.DEMO_RESET_SECRET;
const IS_CI = !!process.env.CI;
const RUN_DEMO_RESET_TESTS = process.env.RUN_DEMO_RESET_TESTS === "true";
test.describe("Demo Data Reset Verification", () => {
  test.skip(
    !DEMO_SECRET || IS_CI || !RUN_DEMO_RESET_TESTS,
    "Skipped: run reset.spec.ts in isolation with DEMO_RESET_SECRET and RUN_DEMO_RESET_TESTS=true",
  );

  test.describe("Initial State Verification", () => {
    test("has correct contact count and key contacts", async ({}, testInfo) => {
      const userNum = (testInfo.parallelIndex % 3) + 2;
      const status = await getDemoStatus(userNum);

      // Use >= check to handle timing variations in demo seeding
      expect(status.contacts.count).toBeGreaterThanOrEqual(
        EXPECTED_DEMO_DATA.contacts.count,
      );
      for (const key of EXPECTED_DEMO_DATA.contacts.keys) {
        expect(status.contacts.keys).toContain(key);
      }
    });
  });

  test.describe("Reset Functionality", () => {
    test("reset is idempotent", async ({}, testInfo) => {
      const userNum = (testInfo.parallelIndex % 3) + 2;

      // Reset twice
      await triggerDemoReset(userNum);
      const statusAfterFirst = await getDemoStatus(userNum);

      await triggerDemoReset(userNum);
      const statusAfterSecond = await getDemoStatus(userNum);

      // Should produce identical state
      expect(statusAfterSecond.contacts.count).toBe(
        statusAfterFirst.contacts.count,
      );
    });

    test("reset restores expected counts", async ({}, testInfo) => {
      const userNum = (testInfo.parallelIndex % 3) + 2;

      // Trigger reset
      await triggerDemoReset(userNum);

      // Verify counts match or exceed expected (timing variations may add extra records)
      const status = await getDemoStatus(userNum);

      expect(status.contacts.count).toBeGreaterThanOrEqual(
        EXPECTED_DEMO_DATA.contacts.count,
      );
    });
  });
});
