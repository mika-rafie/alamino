import { describe, expect, it } from "vitest";

import { ago, at } from "./time";

const now = new Date("2026-12-17T12:00:00Z");

describe("ago", () => {
  it("writes a moment as the length of time since it", () => {
    expect(ago("2026-12-17T11:59:30Z", now)).toBe("just now");
    expect(ago("2026-12-17T11:55:00Z", now)).toBe("5 minutes ago");
    expect(ago("2026-12-17T09:00:00Z", now)).toBe("3 hours ago");
    expect(ago("2026-12-16T12:00:00Z", now)).toBe("yesterday");
    expect(ago("2026-12-03T12:00:00Z", now)).toBe("2 weeks ago");
    expect(ago("2025-12-17T12:00:00Z", now)).toBe("last year");
  });

  it("leaves a text that is not a moment as it is", () => {
    expect(ago("not a moment", now)).toBe("not a moment");
    expect(at("not a moment")).toBe("not a moment");
  });
});
