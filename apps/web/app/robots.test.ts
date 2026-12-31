import { describe, expect, it } from "vitest";
import robots from "./robots";

describe("robots.txt", () => {
  it("GivenACrawler_WhenItReadsTheRules_ThenNothingIsBlockedAndNoPathIsNamed", () => {
    // A blocked page's noindex is never read, and a list of private paths would be public.
    expect(robots()).toEqual({ rules: { userAgent: "*", allow: "/" } });
  });
});
