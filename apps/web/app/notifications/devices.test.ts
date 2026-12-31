import { describe, expect, it } from "vitest";
import {
  deviceLabel,
  deviceState,
  LABEL_MAX,
  readSubscription,
  whereToAllow,
  type DeviceFacts,
} from "./devices";

// The rules for turning on notifications (MEDI-588).

const iphone = (version: string) =>
  `Mozilla/5.0 (iPhone; CPU iPhone OS ${version} like Mac OS X) Version/18.5 Mobile/15E148 Safari/604.1`;
const IPAD =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.5 Safari/605.1.15";
const OLD_IPAD = IPAD.replace("Version/18.5", "Version/16.3");
const ANDROID = "Mozilla/5.0 (Linux; Android 10; K) Chrome/141.0.0.0 Mobile Safari/537.36";
const WINDOWS = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/141.0.0.0 Safari/537.36";

const facts = (more: Partial<DeviceFacts> = {}): DeviceFacts => ({
  userAgent: ANDROID,
  maxTouchPoints: 5,
  standalone: false,
  supported: true,
  permission: "default",
  ...more,
});

describe("what a device can do", () => {
  it.each([
    ["an iPhone's Safari", { userAgent: iphone("18_5"), supported: false }, "add-to-home"],
    ["an iPad's Safari", { userAgent: IPAD, supported: false }, "add-to-home"],
    ["the app on an iPhone", { userAgent: iphone("16_4"), standalone: true }, "ready"],
    ["the app on an iPad", { userAgent: IPAD, standalone: true }, "ready"],
    // Adding it to the home screen wouldn't help, so it isn't told to.
    ["iOS 16.3's Safari", { userAgent: iphone("16_3_1"), supported: false }, "old-ios"],
    ["iOS 15's app", { userAgent: iphone("15_8"), standalone: true, supported: false }, "old-ios"],
    ["iPadOS 16.3", { userAgent: OLD_IPAD, supported: false }, "old-ios"],
    [
      "a refusing iPhone app",
      { userAgent: iphone("18_5"), standalone: true, permission: "denied" },
      "refused",
    ],
    ["Android", {}, "ready"],
    ["Android, allowed", { permission: "granted" }, "ready"],
    ["Android, refused", { permission: "denied" }, "refused"],
    ["a browser with no support", { supported: false }, "unsupported"],
    // The same words as an iPad's, but with no touch screen.
    [
      "a Mac's old Safari",
      { userAgent: OLD_IPAD, maxTouchPoints: 0, supported: false },
      "unsupported",
    ],
  ] as [string, Partial<DeviceFacts>, string][])("Given %s_Then %j is %s", (_name, more, state) => {
    expect(deviceState(facts(more))).toBe(state);
  });

  it.each([
    [{ userAgent: iphone("18_5"), standalone: true }, "Allow Notifications"],
    [{ standalone: true }, "press Apps, then Medi, then Notifications"],
    [{}, "Permissions, then Notifications"],
    [{ userAgent: WINDOWS, maxTouchPoints: 0 }, "Press the icon left of the address"],
  ])("GivenARefusalOn %j_ThenSaysWhereToChangeIt", (more, words) => {
    expect(whereToAllow(facts(more))).toContain(words);
  });
});

describe("a device's label", () => {
  it.each([
    [iphone("18_5"), 5, "iPhone"],
    [IPAD, 5, "iPad"],
    [IPAD, 0, "Safari on Mac"],
    [ANDROID, 5, "Chrome on Android"],
    [ANDROID.replace("Chrome", "SamsungBrowser/28.0 Chrome"), 5, "Samsung Internet on Android"],
    [WINDOWS, 0, "Chrome on Windows"],
    [`${WINDOWS} Edg/141.0`, 0, "Edge on Windows"],
    [
      "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0",
      0,
      "Firefox on Linux",
    ],
    ["", 0, "Other device"],
  ])("Given %s_ThenNamesIt", (userAgent, touches, label) => {
    expect(deviceLabel(userAgent, touches)).toBe(label);
    expect(label.length).toBeLessThanOrEqual(LABEL_MAX);
  });
});

describe("a subscription from the browser", () => {
  const keys = { p256dh: "p", auth: "a" };
  it("GivenExtraFields_ThenKeepsOnlyWhatTheApiTakes", () => {
    const value = { endpoint: "https://x", expirationTime: null, keys: { ...keys, more: 1 } };
    expect(readSubscription(value)).toEqual({ endpoint: "https://x", keys });
  });

  it.each([
    null,
    "text",
    {},
    { endpoint: "https://x" },
    { endpoint: 1, keys },
    { endpoint: "", keys },
    { endpoint: "https://x", keys: { p256dh: "p" } },
    { endpoint: `https://${"x".repeat(2048)}`, keys },
    { endpoint: "https://x", keys: { ...keys, auth: "a".repeat(201) } },
  ])("GivenAnOddOne_ThenIsRefused (%#)", (value) => {
    expect(readSubscription(value)).toBeNull();
  });
});
