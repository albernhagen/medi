"use server";
// Entry point: the device routes for the Alerts page and the check on each page load (MEDI-588).
// They run on the Next.js server, which passes the session's token to the API's /push routes; the
// browser never calls the API (ADR-0032). Next.js checks each action's Origin header against the
// host. A signed-out call is an answer that didn't come, not a redirect: the check runs by itself on
// any page. Nothing here is logged about a subscription: its endpoint is a secret address.
import { SignedOutError } from "../../lib/medi-api-client";
import { areasApi, sessionToken } from "../areas/load";
import { accountMark } from "../shell/nav-slot";
import {
  DEVICE_ID,
  LABEL_MAX,
  readSubscription,
  UNAVAILABLE,
  type Device,
  type DeviceAnswer,
  type DevicesSource,
} from "./devices";
import type { Loaded } from "./this-device";

async function withSession<T>(
  call: (api: DevicesSource, token: string) => Promise<DeviceAnswer<T>>,
): Promise<DeviceAnswer<T>> {
  const token = await sessionToken();
  if (!token) return UNAVAILABLE;
  try {
    return await call(areasApi(token), token);
  } catch (error) {
    if (error instanceof SignedOutError) return UNAVAILABLE;
    throw error;
  }
}

/** The person's devices and the key a browser signs up with. */
export async function loadDevicesAction(): Promise<DeviceAnswer<Loaded>> {
  return withSession(async (api, token) => {
    const [key, list] = await Promise.all([api.getPushKey(), api.listDevices()]);
    if (!key.ok) return key;
    if (!list.ok) return list;
    // The API has just accepted the token, so in practice its account can always be read.
    const account = accountMark(token) ?? "";
    return { ok: true, account, publicKey: key.publicKey, devices: list.devices };
  });
}

export async function addDeviceAction(
  subscription: unknown,
  label: unknown,
): Promise<DeviceAnswer<{ device: Device }>> {
  const read = readSubscription(subscription);
  if (!read || typeof label !== "string" || !label || label.length > LABEL_MAX) return UNAVAILABLE;
  return withSession((api) => api.addDevice(read, label));
}

export async function removeDeviceAction(id: unknown): Promise<DeviceAnswer> {
  if (typeof id !== "string" || !DEVICE_ID.test(id)) return UNAVAILABLE;
  return withSession((api) => api.removeDevice(id));
}

export async function testDeviceAction(id: unknown): Promise<DeviceAnswer> {
  if (typeof id !== "string" || !DEVICE_ID.test(id)) return UNAVAILABLE;
  return withSession((api) => api.testDevice(id));
}
