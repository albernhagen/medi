import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FullLogo, LogoWordmark } from "../brand/logo";
import { GET as getArtwork } from "../brand/full-logo/route";
import { AppShell } from "../shell/app-shell";
import { setFullLogoAction, uploadLogoAction } from "./actions";
import { showFullLogo } from "./load";
import { showsFullLogo, uploadLogo, type LogoSource } from "./logo-settings";
import SettingsPage from "./page";
import { SettingsView } from "./settings-view";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// Plain placeholders, never the real artwork (MEDI-392).
const PLACEHOLDER_PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2]);

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
/** The API: GET /me says whether the caller is the owner, GET /me/logo the switch. */
const stubApi = (
  logo: { fullLogo: boolean; available: boolean },
  owner = false,
  other: (path: string, init?: RequestInit) => Promise<Response> = () => reply({}, 404),
) => {
  const fetch = vi.fn((url: string, init?: RequestInit) => {
    const path = new URL(url).pathname;
    if (path === "/me") return reply({ uid: "u", email: "a@example.com", owner });
    if (path === "/me/logo" && (init?.method ?? "GET") === "GET") return reply(logo);
    return other(path, init);
  });
  vi.stubGlobal("fetch", fetch);
  return fetch;
};
const digest = (error: unknown) => String((error as { digest?: unknown }).digest ?? "");
const plain = (html: string) => html.split(/<[^>]*>/).join("");
const noActions = { setFullLogo: vi.fn(), upload: vi.fn() };

beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("the top bar's logo", () => {
  it("GivenNoLogoPassed_ThenTheCleanWordmarkIsDrawnInline", () => {
    const html = renderToStaticMarkup(<AppShell>page</AppShell>);
    expect(html).toContain('<svg class="logo-wordmark"');
    expect(html).not.toContain("<img");
  });

  it("GivenTheFullLogo_ThenItIsOnlyAnImgElementPointingAtTheRoute", () => {
    const html = renderToStaticMarkup(<AppShell logo={<FullLogo />}>page</AppShell>);
    expect(html).toContain(
      '<img class="logo-wordmark logo-full" src="/brand/full-logo" alt="Medi"/>',
    );
    expect(html).not.toContain('<svg class="logo-wordmark"');
  });

  it("GivenTheCleanWordmark_ThenNoImg", () => {
    expect(renderToStaticMarkup(<LogoWordmark />)).not.toContain("<img");
  });
});

describe("showFullLogo", () => {
  it.each([
    ["the switch on and the artwork there", { fullLogo: true, available: true }, true],
    ["the switch off", { fullLogo: false, available: true }, false],
    ["no artwork", { fullLogo: true, available: false }, false],
  ])("Given %s_ThenAnswers %s", async (_, logo, want) => {
    stubApi(logo);
    expect(await showFullLogo()).toBe(want);
  });

  it("GivenSignedOut_ThenCleanWithoutAskingTheApi", async () => {
    session.token = null;
    const fetch = stubApi({ fullLogo: true, available: true });
    expect(await showFullLogo()).toBe(false);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheApiFails_ThenClean", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => reply({ code: "branding_unavailable" }, 503)),
    );
    expect(await showFullLogo()).toBe(false);
  });

  it("GivenAFailedRead_ThenNotShown", () => {
    expect(showsFullLogo({ ok: false })).toBe(false);
  });
});

describe("SettingsPage", () => {
  it("GivenTheArtwork_WhenOpened_ThenShowsTheSwitch", async () => {
    stubApi({ fullLogo: true, available: true });
    const html = renderToStaticMarkup(await SettingsPage());
    expect(plain(html)).toContain("Show the full Medi logo");
    expect(html).toContain("checked");
    expect(plain(html)).not.toContain("Full logo artwork");
  });

  it("GivenNoArtworkAndNotTheOwner_WhenOpened_ThenThePageDoesntExist", async () => {
    stubApi({ fullLogo: false, available: false });
    const error = await SettingsPage().catch((e: unknown) => e);
    expect(digest(error)).toContain("404");
  });

  it("GivenNoArtworkAndTheOwner_WhenOpened_ThenTheUploadButNoSwitch", async () => {
    stubApi({ fullLogo: false, available: false }, true);
    const text = plain(renderToStaticMarkup(await SettingsPage()));
    expect(text).toContain("Full logo artwork");
    expect(text).not.toContain("Show the full Medi logo");
  });

  it("GivenNoSession_WhenOpened_ThenGoesToSignIn", async () => {
    session.token = null;
    stubApi({ fullLogo: false, available: true });
    const error = await SettingsPage().catch((e: unknown) => e);
    expect(digest(error)).toContain("/sign-in");
  });

  it("GivenTheSettingsFail_WhenShown_ThenSaysSo", () => {
    const text = plain(
      renderToStaticMarkup(
        <SettingsView settings={{ ok: false }} owner={false} actions={noActions} />,
      ),
    );
    expect(text).toContain("Your settings didn&#x27;t load.");
  });
});

describe("the settings actions", () => {
  it("GivenTheSwitch_WhenTurnedOn_ThenPutsItToTheApi", async () => {
    const fetch = stubApi({ fullLogo: false, available: true }, false, (path, init) =>
      path === "/me/logo" && init?.method === "PUT"
        ? reply({ fullLogo: true, available: true })
        : reply({}, 404),
    );
    expect(await setFullLogoAction(true)).toEqual({
      ok: true,
      message: "The full Medi logo is on.",
    });
    expect(fetch.mock.calls.some(([, init]) => init?.body === '{"fullLogo":true}')).toBe(true);
  });

  it("GivenAPng_WhenUploaded_ThenSendsItAsBase64", async () => {
    const fetch = stubApi({ fullLogo: false, available: false }, true, (path) =>
      path === "/logo/full" ? reply({ contentType: "image/png" }) : reply({}, 404),
    );
    const form = new FormData();
    form.set("logo", new Blob([PLACEHOLDER_PNG], { type: "image/png" }), "logo.png");
    expect(await uploadLogoAction(form)).toEqual({ ok: true, message: "The logo is uploaded." });
    const sent = fetch.mock.calls.find(([url]) => url.endsWith("/logo/full"))?.[1]?.body;
    expect(sent).toBe(JSON.stringify({ data: Buffer.from(PLACEHOLDER_PNG).toString("base64") }));
  });

  it("GivenAnyoneButTheOwner_WhenUploaded_ThenSaysOnlyTheOwnerCan", async () => {
    stubApi({ fullLogo: false, available: false }, false, () => reply({ code: "not_owner" }, 403));
    const form = new FormData();
    form.set("logo", new Blob([PLACEHOLDER_PNG]), "logo.png");
    expect(await uploadLogoAction(form)).toEqual({
      ok: false,
      message: "Only Medi's owner can upload the logo.",
    });
  });

  it("GivenAFileOverTheCapOrNone_WhenUploaded_ThenRefusedWithoutAskingTheApi", async () => {
    const api = { uploadFullLogo: vi.fn() } as unknown as LogoSource;
    expect((await uploadLogo(new Blob([new Uint8Array(256 * 1024 + 1)]), api)).message).toBe(
      "Choose a file of 256 KB or less.",
    );
    expect((await uploadLogo(null, api)).ok).toBe(false);
    expect(api.uploadFullLogo).not.toHaveBeenCalled();
  });
});

describe("/brand/full-logo", () => {
  it("GivenTheApiSendsTheFile_ThenPassesItOnWithNosniffAndAStrictPolicy", async () => {
    stubApi({ fullLogo: true, available: true }, false, (path) =>
      path === "/logo/full"
        ? Promise.resolve(
            new Response(PLACEHOLDER_PNG, { headers: { "content-type": "image/png" } }),
          )
        : reply({}, 404),
    );
    const response = await getArtwork();
    expect(response.status).toBe(200);
    expect(response.headers.get("content-type")).toBe("image/png");
    expect(response.headers.get("x-content-type-options")).toBe("nosniff");
    expect(response.headers.get("cache-control")).toBe("private, max-age=300");
    expect(response.headers.get("vary")).toBe("cookie");
    expect(response.headers.get("content-security-policy")).toBe(
      "default-src 'none'; style-src 'unsafe-inline'; sandbox",
    );
    expect(new Uint8Array(await response.arrayBuffer())).toEqual(PLACEHOLDER_PNG);
  });

  it("GivenTheSwitchOff_ThenA404WithNoFile", async () => {
    stubApi({ fullLogo: false, available: true }, false, () =>
      reply({ code: "full_logo_off" }, 403),
    );
    const response = await getArtwork();
    expect(response.status).toBe(404);
    expect(await response.text()).toBe("");
  });

  it("GivenSignedOut_ThenA404WithoutAskingTheApi", async () => {
    session.token = null;
    const fetch = stubApi({ fullLogo: true, available: true });
    expect((await getArtwork()).status).toBe(404);
    expect(fetch).not.toHaveBeenCalled();
  });
});
