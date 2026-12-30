import { describe, expect, it, vi } from "vitest";
import { createMediApiClient } from "./medi-api-client";

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
// A plain placeholder, never the real artwork (MEDI-392).
const PLACEHOLDER_SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"></svg>';

const api = (respond: Fetch) => {
  const fetch = vi.fn<Fetch>(respond);
  const log = vi.fn();
  return {
    fetch,
    log,
    client: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1", log }),
  };
};

describe("getLogoSettings and setFullLogo (GET and PUT /me/logo)", () => {
  it("GivenTheApiAnswers_WhenRead_ThenReturnsTheSwitch", async () => {
    const { client, fetch } = api(() => reply({ fullLogo: true, available: true }));
    expect(await client.getLogoSettings()).toEqual({ ok: true, fullLogo: true, available: true });
    expect(fetch.mock.calls[0]![0]).toBe("http://api:8080/me/logo");
  });

  it("GivenAChange_WhenSent_ThenPutsTheSwitchInTheBody", async () => {
    const { client, fetch } = api(() => reply({ fullLogo: false, available: true }));
    expect(await client.setFullLogo(false)).toEqual({ ok: true, fullLogo: false, available: true });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/me/logo");
    expect(init?.method).toBe("PUT");
    expect(init?.body).toBe('{"fullLogo":false}');
  });

  it.each([
    ["an odd shape", () => reply({ fullLogo: "yes", available: true })],
    ["a 503", () => reply({ code: "branding_unavailable" }, 503)],
  ])("GivenTheApiAnswers %s_WhenRead_ThenNotOk", async (_, respond) => {
    const { client } = api(respond);
    expect(await client.getLogoSettings()).toEqual({ ok: false });
  });
});

describe("uploadFullLogo (PUT /logo/full)", () => {
  it("GivenTheOwner_WhenUploaded_ThenSendsTheBase64InTheBody", async () => {
    const { client, fetch } = api(() => reply({ contentType: "image/png" }));
    expect(await client.uploadFullLogo("iVBORw0K")).toEqual({ ok: true });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/logo/full");
    expect(init?.method).toBe("PUT");
    expect(init?.body).toBe('{"data":"iVBORw0K"}');
  });

  it.each([
    [403, "not_owner", "not_owner"],
    [400, "not_image", "not_image"],
    [400, "too_large", "too_large"],
    [400, "invalid_request", "unavailable"],
    [503, "branding_unavailable", "unavailable"],
  ])("GivenHTTP %i %s_WhenUploaded_ThenFailure %s", async (status, code, failure) => {
    const { client } = api(() => reply({ code }, status));
    expect(await client.uploadFullLogo("AA==")).toEqual({ ok: false, failure });
  });
});

describe("getFullLogo (GET /logo/full)", () => {
  it("GivenAnSvg_WhenRead_ThenReturnsItsBytesAndType", async () => {
    const { client } = api(() =>
      Promise.resolve(
        new Response(PLACEHOLDER_SVG, { headers: { "content-type": "image/svg+xml" } }),
      ),
    );
    const logo = await client.getFullLogo();
    expect(logo.ok && logo.contentType).toBe("image/svg+xml");
    expect(logo.ok && new TextDecoder().decode(logo.body)).toBe(PLACEHOLDER_SVG);
  });

  it.each([
    ["the switch off", () => reply({ code: "full_logo_off" }, 403)],
    ["no file", () => reply({ code: "no_full_logo" }, 404)],
    [
      "html",
      () =>
        Promise.resolve(
          new Response("<html></html>", { headers: { "content-type": "text/html" } }),
        ),
    ],
    [
      "a file over the cap",
      () =>
        Promise.resolve(
          new Response(new Uint8Array(256 * 1024 + 1), {
            headers: { "content-type": "image/png" },
          }),
        ),
    ],
  ])("GivenTheApiAnswers %s_WhenRead_ThenNotOk", async (_, respond) => {
    const { client } = api(respond);
    expect(await client.getFullLogo()).toEqual({ ok: false });
  });
});
