import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { OAuthRequest } from "../../lib/oauth-client";
import ConnectClaudePage from "../connect-claude/page";
import { returnPath } from "../sign-in/session";
import { approve } from "./actions";
import { cancelAddress, isThisComputer, wholeQuery } from "./connect";
import ConnectPage from "./page";

// The consent page and its action (MEDI-831) from their entry points to a fake API.

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));

const REQUEST: OAuthRequest = {
  response_type: "code",
  client_id: "https://claude.ai/oauth/mcp-oauth-client-metadata",
  redirect_uri: "https://claude.ai/api/mcp/auth_callback",
  code_challenge: "challenge",
  code_challenge_method: "S256",
  resource: "https://medi.example.com/mcp",
  state: "secret state/+&=1",
};

type Answers = Record<string, () => Response>;
const VALID = { clientName: "Claude", redirectHost: "claude.ai" };
const answers: Answers = {};
let asked: string[] = [];
let logged: string[] = [];

beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  Object.assign(answers, {
    "/me": () => Response.json({ email: "friend@example.com" }),
    "/oauth/request": () => Response.json(VALID),
  } satisfies Answers);
  asked = [];
  logged = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    asked.push(`${url} ${String(init?.body ?? "")}`);
    return answers[new URL(url).pathname]!();
  });
  vi.spyOn(console, "error").mockImplementation((line: string) => void logged.push(line));
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const open = async (query: Record<string, string | string[]> = REQUEST) =>
  renderToStaticMarkup(await ConnectPage({ searchParams: Promise.resolve(query) })).replaceAll(
    "&#x27;",
    "'",
  );

/** Where a redirect goes, which Next.js throws. */
async function redirectOf(run: Promise<unknown>): Promise<string> {
  const { digest } = await run.then(
    () => ({ digest: "" }),
    (error: { digest: string }) => error,
  );
  return digest.split(";").slice(2, -2).join(";");
}

describe("the consent page", () => {
  it("GivenAValidRequest_WhenOpened_ThenItSaysWhoWhereAndWhatWithBothButtons", async () => {
    const html = await open();
    for (const text of [
      "Connect Claude to Medi",
      "friend@example.com",
      "<dd>Claude</dd>",
      "<dd>claude.ai</dd>",
      "Add a saved area",
      "your saved areas and alert choices, forecasts, snowpack, avalanche data and summaries",
      "Rename or delete areas",
      "Change alerts",
      "See other people's areas",
    ]) {
      expect(html).toContain(text);
    }
    expect(html).toMatch(/<button type="submit">Allow<\/button>/);
    expect(html).toContain(`href="${cancelAddress(REQUEST).replaceAll("&", "&amp;")}"`);
    expect(html).not.toContain("on this computer");
    expect(asked).toContain(`http://api:8080/oauth/request?${new URLSearchParams(REQUEST)} `);
  });

  it("GivenAnyoneButTheOwner_WhenOpened_ThenNothingSaysWhatTheOwnerHas", async () => {
    expect(await open()).not.toMatch(/invite list|daily jobs|logs|the owner/i);
    answers["/me"] = () => Response.json({ email: "owner@example.com", owner: true });
    const html = await open();
    expect(html).toContain("Read the state of Medi's daily jobs and caps, as the owner");
    expect(html).toContain("Read Medi's production logs, with emails hidden, as the owner");
    // Below "won't": Claude reads the invite list for nobody.
    expect(html.indexOf("invite list")).toBeGreaterThan(html.indexOf("won't be able to"));
  });

  it("GivenARequestFromAnAppOnThisComputer_WhenOpened_ThenItWarns", async () => {
    answers["/oauth/request"] = () => Response.json({ ...VALID, redirectHost: "localhost:33418" });
    expect(await open()).toContain("localhost:33418 is a program on this computer");
    expect(["localhost", "127.0.0.1:80"].map(isThisComputer)).toEqual([true, true]);
    // The API refuses an empty port, and the page warns all the same.
    expect(["localhost:", "127.0.0.1:"].map(isThisComputer)).toEqual([true, true]);
    expect(["localhost.evil.example", "claude.ai"].map(isThisComputer)).toEqual([false, false]);
  });

  it("GivenOutsideTextInTheClientsName_WhenShown_ThenItIsTextOnly", async () => {
    answers["/oauth/request"] = () => Response.json({ ...VALID, clientName: "<b>Claude</b>" });
    expect(await open()).toContain("<dd>&lt;b&gt;Claude&lt;/b&gt;</dd>");
  });

  it.each([
    [400, {}, "This request to connect isn't one Medi can use"],
    [503, {}, "Medi can't check this request right now"],
    [429, { "retry-after": "20" }, "Try again in 20 seconds."],
  ])("GivenTheApiAnswers %i_WhenOpened_ThenAMessageShowsWithNoButtons", async (...given) => {
    const [status, headers, text] = given;
    answers["/oauth/request"] = () => Response.json({}, { status, headers: { ...headers } });
    const html = await open({ ...REQUEST, redirect_uri: "https://evil.example/" });
    expect(html).toContain(text);
    expect(html).not.toMatch(/<button|<form|Cancel|href="https:/);
  });

  it("GivenNobodyCanSayWhoIsSignedIn_WhenOpened_ThenThereIsNothingToAllow", async () => {
    answers["/me"] = () => Response.json({}, { status: 503 });
    const html = await open();
    expect(html).toContain("Medi can't check this request right now");
    expect(html).not.toContain("<button");
  });

  it("GivenNoSessionOrARefusedOne_WhenOpened_ThenSignInKeepsTheWholeRequest", async () => {
    const query = { ...REQUEST, scope: "a b", twice: ["1", "2"] };
    const back = (address: string) =>
      new URL(address, "http://medi.invalid").searchParams.get("next");
    const whole = `/connect?${wholeQuery(query)}`;
    session.token = null;
    const signedOut = await redirectOf(open(query));
    expect(signedOut).toMatch(/^\/sign-in\?next=/);
    expect(back(signedOut)).toBe(whole);
    expect(new URL(whole, "http://a").searchParams.getAll("twice")).toEqual(["1", "2"]);
    session.token = "token-1";
    answers["/me"] = () => Response.json({ code: "not_invited" }, { status: 403 });
    const notInvited = await redirectOf(open(query));
    expect(notInvited).toMatch(/^\/sign-in\?status=not-invited&next=/);
    expect(back(notInvited)).toBe(whole);
  });
});

describe("Allow", () => {
  const form = () => {
    const data = new FormData();
    for (const [name, value] of Object.entries(REQUEST)) data.set(name, value);
    return data;
  };

  it("GivenTheApiMakesACode_WhenPressed_ThenTheBrowserGoesToTheClientAndNothingIsLogged", async () => {
    const redirectTo = `${REQUEST.redirect_uri}?code=secret-code&state=s`;
    answers["/oauth/approve"] = () => Response.json({ redirectTo });
    expect(await redirectOf(approve(null, form()))).toBe(redirectTo);
    expect(asked).toEqual([`http://api:8080/oauth/approve ${JSON.stringify(REQUEST)}`]);
    expect(logged).toEqual([]);
  });

  it("GivenTheApiRefuses_WhenPressed_ThenItSaysWhyAndSendsTheBrowserNowhere", async () => {
    answers["/oauth/approve"] = () => Response.json({ code: "invalid_client" }, { status: 400 });
    expect(await approve(null, form())).toEqual({ kind: "invalid" });
    answers["/oauth/approve"] = () => Response.json({}, { status: 503 });
    expect(await approve(null, form())).toEqual({ kind: "unavailable" });
    expect(logged.join()).not.toContain("secret");
  });

  it("GivenTheSessionEnded_WhenPressed_ThenSignInBringsTheRequestBack", async () => {
    answers["/oauth/approve"] = () => Response.json({ code: "unauthenticated" }, { status: 401 });
    const refused = await redirectOf(approve(null, form()));
    session.token = null;
    expect(await redirectOf(approve(null, form()))).toBe(refused);
    const next = new URL(refused, "http://medi.invalid").searchParams.get("next");
    expect(next).toBe(`/connect?${new URLSearchParams(REQUEST)}`);
    expect(returnPath(next)).toBe(next);
  });
});

describe("cancelAddress", () => {
  it("GivenARequest_WhenCancelled_ThenTheClientsAddressKeepsItsOwnQuery", () => {
    const address = cancelAddress({ ...REQUEST, redirect_uri: "http://localhost:1/cb?a=b%20c" });
    expect(address).toMatch(/^http:\/\/localhost:1\/cb\?a=b%20c&error=access_denied&/);
    const { searchParams } = new URL(address);
    expect(searchParams.get("state")).toBe(REQUEST.state);
    expect(searchParams.get("iss")).toBe("https://medi.example.com");
    expect(cancelAddress({ ...REQUEST, state: "" })).not.toContain("state");
  });
});

describe("the page that says how to connect", () => {
  const html = () => renderToStaticMarkup(<ConnectClaudePage />);

  it("GivenTheSitesAddress_WhenOpened_ThenItShowsTheAddressForClaudeAndTheSteps", () => {
    vi.stubEnv("MEDI_PUBLIC_URL", "https://medi.example.com/");
    expect(html()).toContain("<strong>https://medi.example.com/mcp</strong>");
    for (const step of ["Settings, then Connectors", "Add custom connector", "Press Allow"]) {
      expect(html()).toContain(step);
    }
  });

  it("GivenNoAddress_WhenOpened_ThenItSaysItIsNotSetUp", () => {
    vi.stubEnv("MEDI_PUBLIC_URL", "");
    expect(html()).toContain("set up on this server yet");
    expect(html()).not.toContain("<ol>");
  });
});
