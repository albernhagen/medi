// Notifications on the device this page runs on (MEDI-588): the browser's permission, service worker
// and push subscription, and a mark in localStorage of which account turned them on. The mark is what
// tells a subscription the browser dropped, to be made again, from one this person never asked for.
// Browser only. The rules are in devices.ts.
import { isStandalone } from "../shell/use-install";
import {
  DEVICE_ID,
  deviceLabel,
  UNAVAILABLE,
  type Device,
  type DeviceAnswer,
  type DeviceFacts,
  type DeviceRefusal,
} from "./devices";

/** The server actions a check calls, passed in from the server. The browser never calls the API. */
export interface CheckActions {
  load: () => Promise<DeviceAnswer<Loaded>>;
  add: (subscription: unknown, label: string) => Promise<DeviceAnswer<{ device: Device }>>;
  remove: (id: string) => Promise<DeviceAnswer>;
}

export interface Loaded {
  /** Tells accounts in one browser apart (accountMark in shell/nav-slot.ts). */
  account: string;
  publicKey: string;
  devices: Device[];
}

/** What the API has, and which of its devices this one is: null when notifications are off here. */
export type Checked = Loaded & { here: string | null };

const WORKER = "/sw.js";

/** The localStorage key saying notifications are on here: the device's id and whose they are. */
export const DEVICE_KEY = "medi-notifications";

interface Mark {
  id: string;
  account: string;
}

export function readMark(): Mark | null {
  try {
    const { id, account } = JSON.parse(localStorage.getItem(DEVICE_KEY) ?? "null") as Mark;
    return DEVICE_ID.test(id) && typeof account === "string" ? { id, account } : null;
  } catch {
    return null; // None, not Medi's, or storage is blocked.
  }
}

function setMark(mark: Mark | null): void {
  try {
    if (mark) localStorage.setItem(DEVICE_KEY, JSON.stringify(mark));
    else localStorage.removeItem(DEVICE_KEY);
  } catch {
    // Storage blocked: a subscription the browser drops isn't made again.
  }
}

const supported = () =>
  "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

export function deviceFacts(): DeviceFacts {
  return {
    userAgent: navigator.userAgent,
    maxTouchPoints: navigator.maxTouchPoints,
    standalone: isStandalone(),
    supported: supported(),
    permission: "Notification" in window ? Notification.permission : "default",
  };
}

/** An action that threw (a dropped connection, say) is an answer that never came. */
export async function attempt<T>(call: () => Promise<DeviceAnswer<T>>): Promise<DeviceAnswer<T>> {
  try {
    return await call();
  } catch {
    return UNAVAILABLE;
  }
}

async function currentSubscription(): Promise<PushSubscription | null> {
  if (!supported()) return null;
  const registration = await navigator.serviceWorker.getRegistration();
  return (await registration?.pushManager.getSubscription()) ?? null;
}

/** The API's id for a subscription: the hex SHA-256 of its endpoint. */
async function deviceId({ endpoint }: PushSubscription): Promise<string> {
  const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(endpoint));
  return Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

/** Whether the subscription was made for the API's key: after the key is replaced, none was. */
function madeFor({ options }: PushSubscription, publicKey: string): boolean {
  const key = options.applicationServerKey;
  if (!key) return true; // The browser doesn't say.
  const text = btoa(String.fromCharCode(...new Uint8Array(key)));
  return text.replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "") === publicKey;
}

/**
 * Makes a subscription and gives it to the API. Always a new one: an old one may be another
 * person's, for another key, or one its push server no longer takes. The device's old entry goes
 * before the new one is added, because it counts toward the most devices a person may have.
 *
 * The browser's old subscription ends before that entry does. If the page closes or a step fails in
 * between, the mark still names a device the browser no longer has, so the next page load tries
 * again. The other way round, it would look like a device removed from another one, and stay off.
 */
async function signUp(loaded: Loaded, actions: CheckActions): Promise<DeviceAnswer<Checked>> {
  const { account, publicKey, devices } = loaded;
  await (await currentSubscription())?.unsubscribe();
  const old = devices.find((device) => device.id === readMark()?.id);
  const removed = old !== undefined && (await attempt(() => actions.remove(old.id))).ok;

  await navigator.serviceWorker.register(WORKER);
  const { pushManager } = await navigator.serviceWorker.ready;
  const subscription = await pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: publicKey,
  });
  const label = deviceLabel(navigator.userAgent, navigator.maxTouchPoints);
  const added = await attempt(() => actions.add(subscription.toJSON(), label));
  if (!added.ok) return added;
  const { device } = added;
  setMark({ id: device.id, account });
  const others = removed ? devices.filter(({ id }) => id !== old.id) : devices;
  return { ok: true, account, publicKey, devices: [...others, device], here: device.id };
}

/** Reads the person's devices and puts this one right. */
async function check(actions: CheckActions): Promise<DeviceAnswer<Checked>> {
  const loaded = await attempt(actions.load);
  if (!loaded.ok) return loaded;
  const { account, publicKey, devices } = loaded;
  const mark = readMark();
  const subscription = await currentSubscription();
  const id = subscription && (await deviceId(subscription));
  const known = id !== null && devices.some((device) => device.id === id);
  const answer = (here: string | null) => ({ ...loaded, here });

  if (known && madeFor(subscription!, publicKey)) {
    setMark({ id, account });
    return answer(id);
  }
  if (!mark) return answer(null);
  if (mark.account !== account) {
    // Someone else turned them on here and never signed out. Ending the subscription stops theirs.
    await subscription?.unsubscribe();
    setMark(null);
    return answer(null);
  }
  if (id === mark.id && !known) {
    // Nothing changed here, so the person removed this device from another one. It stays off.
    setMark(null);
    return answer(null);
  }
  // The browser dropped or changed its subscription, or the API has a new key.
  if (!supported() || Notification.permission !== "granted") return answer(null);
  const renewed = await signUp(loaded, actions).catch(() => UNAVAILABLE);
  return renewed.ok ? renewed : answer(null);
}

let checking: Promise<DeviceAnswer<Checked>> | null = null;

/** Runs the check, once when the layout and the Alerts page both ask. It never rejects. */
export function checkDevice(actions: CheckActions): Promise<DeviceAnswer<Checked>> {
  checking ??= check(actions)
    .catch(() => UNAVAILABLE)
    .finally(() => {
      checking = null;
    });
  return checking;
}

export type TurnedOn =
  | { status: "on"; checked: Checked }
  /** The person closed the question or said no. */
  | { status: "not-allowed" }
  | { status: "failed"; refusal: DeviceRefusal }
  /** The browser wouldn't make a subscription. */
  | { status: "browser-failed" };

/** For a tap on "Turn on notifications": browsers show their question only then, so it goes first. */
export async function turnOn(checked: Checked, actions: CheckActions): Promise<TurnedOn> {
  try {
    if ((await Notification.requestPermission()) !== "granted") return { status: "not-allowed" };
    const signedUp = await signUp(checked, actions);
    if (!signedUp.ok) return { status: "failed", refusal: signedUp };
    return { status: "on", checked: signedUp };
  } catch {
    return { status: "browser-failed" };
  }
}

/**
 * Ends this device's subscription, so its push server takes nothing more for it, whatever the API
 * still has. The mark goes last: if this fails, the next person's check finds it and tries again.
 */
export async function forgetDevice(): Promise<void> {
  try {
    await (await currentSubscription())?.unsubscribe();
    setMark(null);
  } catch {
    // The API's own removal still stops them.
  }
}
