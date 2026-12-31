import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

// The device routes (MEDI-588), as docs/features/phone-notifications.md has them.

const ID = "ab".repeat(32);
const KEY =
  "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8";
const device = { id: ID, label: "iPhone", createdAt: "2026-12-31T09:00:00Z" };
const subscription = {
  endpoint: "https://web.push.apple.com/Q1",
  keys: { p256dh: "p", auth: "a" },
};

const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status, headers }));
const api = (respond: () => Promise<Response>) => {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(respond);
  const log = vi.fn();
  const client = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1", log });
  return { fetch, log, client };
};
type Api = ReturnType<typeof api>;
/** The one request made: its method, address and body. */
const sent = ({ fetch }: Api) => {
  expect(fetch).toHaveBeenCalledTimes(1);
  const [url, init] = fetch.mock.calls[0]!;
  expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  return [init?.method, url, init?.body === undefined ? null : JSON.parse(String(init.body))];
};

const ROUTES = [
  ["getPushKey", ({ client }: Api) => client.getPushKey()],
  ["listDevices", ({ client }: Api) => client.listDevices()],
  ["addDevice", ({ client }: Api) => client.addDevice(subscription, "iPhone")],
  ["removeDevice", ({ client }: Api) => client.removeDevice(ID)],
  ["testDevice", ({ client }: Api) => client.testDevice(ID)],
] as const;

describe("the device routes", () => {
  it("GivenTheApiAnswers_WhenTheKeyIsRead_ThenItIsTheAnswer", async () => {
    const call = api(() => reply({ publicKey: KEY }));
    expect(await call.client.getPushKey()).toEqual({ ok: true, publicKey: KEY });
    expect(sent(call)).toEqual(["GET", "http://api:8080/push/key", null]);
  });

  it("GivenDevices_WhenListed_ThenEachHasItsIdLabelAndDateOnly", async () => {
    const call = api(() => reply({ devices: [{ ...device, lastSuccessAt: "x", other: 1 }] }));
    expect(await call.client.listDevices()).toEqual({ ok: true, devices: [device] });
    expect(sent(call)).toEqual(["GET", "http://api:8080/push/devices", null]);
  });

  it("GivenASubscription_WhenAdded_ThenItAndItsLabelAreSentAndTheDeviceComesBack", async () => {
    const call = api(() => reply(device, 201));
    expect(await call.client.addDevice(subscription, "iPhone")).toEqual({ ok: true, device });
    const body = { ...subscription, label: "iPhone" };
    expect(sent(call)).toEqual(["POST", "http://api:8080/push/devices", body]);
  });

  it("GivenADevice_WhenRemovedOrTested_ThenCallsItsRoute", async () => {
    const removal = api(() => reply(null, 204));
    expect(await removal.client.removeDevice(ID)).toEqual({ ok: true });
    expect(sent(removal)).toEqual(["DELETE", `http://api:8080/push/devices/${ID}`, null]);
    const test = api(() => reply(null, 204));
    expect(await test.client.testDevice(ID)).toEqual({ ok: true });
    expect(sent(test)).toEqual(["POST", `http://api:8080/push/devices/${ID}/test`, null]);
  });

  it("GivenADeviceThatIsGone_WhenRemoved_ThenItCountsAsRemoved", async () => {
    const call = api(() => reply({ code: "not_found" }, 404));
    expect(await call.client.removeDevice(ID)).toEqual({ ok: true });
  });

  it("GivenAnIdThatIsntOne_WhenRemovedOrTested_ThenNothingIsSent", async () => {
    const call = api(() => reply(null, 204));
    expect(await call.client.removeDevice("../areas")).toEqual({ ok: true });
    expect(await call.client.testDevice("../areas")).toEqual({ ok: false, failure: "not_found" });
    expect(call.fetch).not.toHaveBeenCalled();
  });

  it.each([
    [503, "not_configured"],
    [400, "invalid_endpoint"],
    [409, "device_limit"],
    [410, "device_gone"],
    [404, "not_found"],
    [429, "daily_limit"],
    [502, "send_failed"],
  ])("GivenThe %i %s_WhenTested_ThenSaysWhich", async (status, code) => {
    const call = api(() => reply({ code }, status));
    expect(await call.client.testDevice(ID)).toEqual({ ok: false, failure: code });
  });

  it.each(ROUTES)("GivenTheRateLimit_When %s_ThenSaysHowLongToWait", async (_name, run) => {
    const limited = () => reply({ code: "rate_limited" }, 429, { "Retry-After": "40" });
    expect(await run(api(limited))).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it.each(ROUTES)("GivenNoClearAnswer_When %s_ThenUnavailable", async (_name, run) => {
    const unavailable = { ok: false, failure: "unavailable" };
    expect(await run(api(() => reply({ code: "push_unavailable" }, 503)))).toEqual(unavailable);
    const down = () => Promise.reject(new TypeError("fetch failed"));
    expect(await run(api(down))).toEqual(unavailable);
  });

  it.each(ROUTES)("GivenARefusedSession_When %s_ThenThrowsSignedOut", async (_name, run) => {
    const refused = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(run(refused)).rejects.toBeInstanceOf(SignedOutError);
  });

  it.each([
    ["no list", {}],
    ["an odd id", { devices: [{ ...device, id: "../x" }] }],
    ["no label", { devices: [{ ...device, label: "" }] }],
    ["an odd date", { devices: [device, { ...device, createdAt: "soon" }] }],
    ["more than the API allows", { devices: Array(11).fill(device) }],
  ])("Given %s_WhenListed_ThenUnavailable", async (_name, body) => {
    const call = api(() => reply(body));
    expect(await call.client.listDevices()).toEqual({ ok: false, failure: "unavailable" });
  });

  it("GivenAnOddKey_WhenRead_ThenUnavailable", async () => {
    const call = api(() => reply({ publicKey: "short" }));
    expect(await call.client.getPushKey()).toEqual({ ok: false, failure: "unavailable" });
  });

  it("GivenAFailure_WhenAdded_ThenTheLogHoldsNothingOfTheSubscription", async () => {
    const call = api(() => reply({}, 500));
    await call.client.addDevice(subscription, "iPhone");
    expect(call.log).toHaveBeenCalledWith("device sign-up returned HTTP 500");
    expect(JSON.stringify(call.log.mock.calls)).not.toContain("push.apple.com");
  });
});
