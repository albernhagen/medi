// The rules for turning on notifications on a device (MEDI-588), apart from React, Next.js, the
// network and the browser: the port to the API's device routes, what this device can do, and the
// words for each case. The routes and their limits are in docs/features/phone-notifications.md.
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { isIos } from "../shell/install";

/** One signed-up phone or computer. `id` is the hex SHA-256 of its subscription's endpoint. */
export interface Device {
  id: string;
  label: string;
  /** ISO 8601. */
  createdAt: string;
}

export const DEVICE_ID = /^[0-9a-f]{64}$/;

/** The API's most devices a person, and its longest label and endpoint. */
export const DEVICES_MAX = 10;
export const LABEL_MAX = 40;
const ENDPOINT_MAX = 2048;
const KEY_MAX = 200;

/** What the API needs of a browser's PushSubscription. The endpoint is a secret address. */
export interface Subscription {
  endpoint: string;
  keys: { p256dh: string; auth: string };
}

/** The API's answers that need their own words. Anything else is "unavailable". */
export const DEVICE_FAILURES = [
  "not_configured",
  "invalid_endpoint",
  "device_limit",
  "device_gone",
  "not_found",
  "daily_limit",
  "send_failed",
] as const;
export type DeviceFailure = (typeof DEVICE_FAILURES)[number] | "unavailable";

export type DeviceRefusal = { ok: false; failure: DeviceFailure } | RateLimited;
export type DeviceAnswer<T = unknown> = ({ ok: true } & T) | DeviceRefusal;

export const UNAVAILABLE: DeviceRefusal = { ok: false, failure: "unavailable" };

/** Port: the API's device routes. lib/medi-api-client.ts is the adapter. */
export interface DevicesSource {
  getPushKey(): Promise<DeviceAnswer<{ publicKey: string }>>;
  listDevices(): Promise<DeviceAnswer<{ devices: Device[] }>>;
  addDevice(subscription: Subscription, label: string): Promise<DeviceAnswer<{ device: Device }>>;
  /** A device that is already gone counts as removed. */
  removeDevice(id: string): Promise<DeviceAnswer>;
  testDevice(id: string): Promise<DeviceAnswer>;
}

/** A subscription from the browser, with nothing else in it, or null when a part is missing. */
export function readSubscription(value: unknown): Subscription | null {
  const { endpoint, keys } = (value ?? {}) as { endpoint?: unknown; keys?: unknown };
  const { p256dh, auth } = (keys ?? {}) as { p256dh?: unknown; auth?: unknown };
  const text = (item: unknown, max: number): item is string =>
    typeof item === "string" && item.length > 0 && item.length <= max;
  return text(endpoint, ENDPOINT_MAX) && text(p256dh, KEY_MAX) && text(auth, KEY_MAX)
    ? { endpoint, keys: { p256dh, auth } }
    : null;
}

/** What the browser says about itself. */
export interface DeviceFacts {
  userAgent: string;
  maxTouchPoints: number;
  /** Medi was opened from its own icon, not in a browser tab. */
  standalone: boolean;
  /** Service workers, push and notifications are all there. */
  supported: boolean;
  permission: "default" | "denied" | "granted";
}

/**
 * - "old-ios": an iPhone or iPad before iOS 16.4, which has no web notifications
 * - "add-to-home": an iPhone or iPad's browser; only the app on the home screen gets them
 * - "unsupported": any other browser without them
 * - "refused": the person or the device said no, and only its settings can change that
 * - "ready": this device can have them, on or off
 */
export type DeviceState = "old-ios" | "add-to-home" | "unsupported" | "refused" | "ready";

/** Before iOS 16.4. An iPad calls itself a Mac, so its version is Safari's; unknown is not old. */
function isOldIos(userAgent: string): boolean {
  const version = /OS (\d+)_(\d+)/.exec(userAgent) ?? /Version\/(\d+)\.(\d+)/.exec(userAgent);
  if (!version) return false;
  const [major, minor] = [Number(version[1]), Number(version[2])];
  return major < 16 || (major === 16 && minor < 4);
}

export function deviceState(facts: DeviceFacts): DeviceState {
  if (isIos(facts.userAgent, facts.maxTouchPoints)) {
    if (isOldIos(facts.userAgent)) return "old-ios";
    if (!facts.standalone) return "add-to-home";
  }
  if (!facts.supported) return "unsupported";
  return facts.permission === "denied" ? "refused" : "ready";
}

/** Where to allow notifications again, on this kind of device. */
export function whereToAllow({ userAgent, maxTouchPoints, standalone }: DeviceFacts): string {
  if (isIos(userAgent, maxTouchPoints)) {
    return "Open the Settings app, press Notifications, then Medi, and turn on Allow Notifications.";
  }
  if (/Android/.test(userAgent)) {
    return standalone
      ? "Open the phone's Settings, press Apps, then Medi, then Notifications, and allow them."
      : "Press the icon left of the address, then Permissions, then Notifications, and allow them. If there is no such line, open the phone's Settings, press Apps, then this browser, then Notifications.";
  }
  return "Press the icon left of the address, find Notifications and allow them. If they are allowed there, check this computer's own notification settings for this browser.";
}

/** The device's name in the list, such as "iPhone" or "Chrome on Mac". */
export function deviceLabel(userAgent: string, maxTouchPoints: number): string {
  if (isIos(userAgent, maxTouchPoints)) return /iPhone|iPod/.test(userAgent) ? "iPhone" : "iPad";
  const named = (names: [RegExp, string][]) => names.find(([test]) => test.test(userAgent))?.[1];
  // Edge and Samsung's browser also say Chrome, and Chrome also says Safari.
  const browser = named([
    [/Edg/, "Edge"],
    [/SamsungBrowser/, "Samsung Internet"],
    [/Firefox/, "Firefox"],
    [/Chrome/, "Chrome"],
    [/Safari/, "Safari"],
  ]);
  const system = named([
    [/Android/, "Android"],
    [/Macintosh/, "Mac"],
    [/Windows/, "Windows"],
    [/CrOS/, "Chromebook"],
    [/Linux/, "Linux"],
  ]);
  return browser && system ? `${browser} on ${system}` : (browser ?? system ?? "Other device");
}

const FAILURE_TEXT: Record<DeviceFailure, string> = {
  not_configured: "Phone notifications aren't set up on this server yet.",
  invalid_endpoint:
    "Medi can't send notifications to this browser. Use Chrome, Edge, Firefox or Safari.",
  device_limit: `You have ${DEVICES_MAX} devices, the most allowed. Remove one, then try again.`,
  device_gone: "This device had stopped taking notifications. Turn them on again.",
  not_found: "Notifications were turned off for this device. Turn them on again.",
  daily_limit: "Medi has sent you all of today's notifications. Try again tomorrow.",
  send_failed: "The notification couldn't be sent. Try again in a few minutes.",
  unavailable: "Medi couldn't reach your notification settings. Reload the page in a few minutes.",
};

export function refusalText(refusal: DeviceRefusal): string {
  return refusal.failure === "rate_limited"
    ? tooManyRequestsText(refusal.retryAfterSeconds)
    : FAILURE_TEXT[refusal.failure];
}
