import { cleanup } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";

/**
 * The moment every test runs at. A screen writes a moment as a length of time
 * from now, so a test that ran against the real clock would expect "3 hours
 * ago" one day and get "yesterday" the next. Only the date is fixed: the
 * timers still run, so a test still waits for what a screen draws.
 */
const testNow = new Date("2026-12-16T12:00:00Z");

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: testNow });
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});
