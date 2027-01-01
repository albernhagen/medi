// Connecting Claude in a real browser (MEDI-831): the consent page, and the address Claude calls. The
// stand-in API checks the request and makes a made-up code. No test reaches claude.ai: the browser is told
// that it is a closed port on this machine, because Playwright can't answer a redirect itself.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";

test.use({
  launchOptions: { args: ["--host-resolver-rules=MAP claude.ai 127.0.0.1:1"] },
});

const CALLBACK = "https://claude.ai/api/mcp/auth_callback";
const STATE = `made-up.state/+&=${"s".repeat(900)}`;

const connectPath = (change: Record<string, string> = {}) =>
  `/connect?${new URLSearchParams({
    response_type: "code",
    client_id: "https://claude.ai/oauth/mcp-oauth-client-metadata",
    redirect_uri: CALLBACK,
    code_challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
    code_challenge_method: "S256",
    resource: "http://127.0.0.1:3100/mcp",
    state: STATE,
    ...change,
  })}`;

const signIn = (context: BrowserContext, baseURL: string) =>
  context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL }]);

/** The content security policy errors the page logs, and the first call to an address under `start`. */
function watch(page: Page, start: string) {
  const refused: string[] = [];
  page.on("console", (message) => {
    if (/content security policy/i.test(message.text())) refused.push(message.text());
  });
  const call = page.waitForRequest((request) => request.url().startsWith(start));
  return { refused, call };
}

for (const javaScriptEnabled of [true, false]) {
  test.describe(javaScriptEnabled ? "with JavaScript" : "without JavaScript", () => {
    test.use({ javaScriptEnabled });

    for (const redirect of [
      CALLBACK,
      "http://127.0.0.1:1/callback",
      "http://localhost:1/callback",
    ]) {
      test(`GivenARequestFor ${redirect}_WhenAllowIsPressed_ThenTheBrowserGoesThereWithTheCodeAndState`, async ({
        page,
        context,
        baseURL,
      }) => {
        await signIn(context, baseURL!);
        const { refused, call } = watch(page, `${redirect}?`);
        await page.goto(connectPath({ redirect_uri: redirect }));
        await page.getByRole("button", { name: "Allow" }).click();
        const { searchParams } = new URL((await call).url());
        expect(Object.fromEntries(searchParams)).toEqual({
          code: "made-up-code",
          iss: "http://127.0.0.1:3100",
          state: STATE,
        });
        expect(refused).toEqual([]);
      });
    }
  });
}

test("GivenARequest_WhenCancelIsPressed_ThenClaudeHearsThePersonRefused", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  const { refused, call } = watch(page, `${CALLBACK}?`);
  await page.goto(connectPath());
  await page.getByRole("link", { name: "Cancel" }).click();
  const { searchParams } = new URL((await call).url());
  expect(Object.fromEntries(searchParams)).toEqual({
    error: "access_denied",
    iss: "http://127.0.0.1:3100",
    state: STATE,
  });
  expect(refused).toEqual([]);
});

test("GivenARequestForAnotherHost_WhenOpened_ThenAMessageShowsWithNoButtonsAndNoRedirect", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await signIn(context, baseURL!);
  const path = connectPath({ redirect_uri: "https://evil.example/" });
  const response = await page.goto(path);
  expect(response!.request().redirectedFrom()).toBeNull();
  await expect(page.getByText("This request to connect isn't one Medi can use")).toBeVisible();
  const main = page.getByRole("main");
  await expect(main.getByRole("button")).toHaveCount(0);
  await expect(main.getByRole("link", { name: "Cancel" })).toHaveCount(0);
  expect(await main.innerHTML()).not.toContain("evil.example");
  expect(page.url()).toBe(`${baseURL}${path}`);
  await page.screenshot({ path: testInfo.outputPath("connect-refused.png"), fullPage: true });
});

test("GivenNoSession_WhenARequestIsOpened_ThenSignInBringsItBackWhole", async ({
  page,
  context,
  baseURL,
}) => {
  const path = connectPath();
  await page.goto(path);
  expect(new URL(page.url()).pathname).toBe("/sign-in");
  await expect(page.getByText("Sign in to see Claude's request.")).toBeVisible();
  // The tests can't sign in at Google. The page's own link back is made from the same address.
  await signIn(context, baseURL!);
  await page.reload();
  await page.getByRole("link", { name: "Go to Claude's request" }).click();
  await expect(page.getByRole("button", { name: "Allow" })).toBeVisible();
  expect(page.url()).toBe(`${baseURL}${path}`);
});

test("GivenClaude_WhenItCallsMcp_ThenTheApisOwnAnswerComesBackWithNoRedirect", async ({
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  const { request } = context;
  const call = { data: { jsonrpc: "2.0", id: 1, method: "tools/list" }, maxRedirects: 0 };
  const refused = await request.post("/mcp", call);
  expect(refused.status()).toBe(401);
  expect(refused.headers()["www-authenticate"]).toBe(
    `Bearer resource_metadata="${baseURL}/.well-known/oauth-protected-resource"`,
  );
  expect(refused.headers()["set-cookie"]).toBeUndefined();
  // The stand-in answers 500 to a cookie.
  const headers = { authorization: "Bearer made-up" };
  const answered = await request.post("/mcp", { ...call, headers });
  expect(await answered.json()).toEqual({ jsonrpc: "2.0", id: 1, result: {} });
  expect((await request.get("/mcp", { headers, maxRedirects: 0 })).status()).toBe(405);
  expect((await request.delete("/mcp", { headers, maxRedirects: 0 })).status()).toBe(405);
});

test("GivenTheFootersLink_WhenPressed_ThenThePageCopiesTheAddress", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/notifications");
  await page.getByRole("contentinfo").getByRole("link", { name: "Connect Claude" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Connect Claude");
  await page.getByRole("button", { name: "Copy" }).click();
  await expect(page.getByText("Copied.")).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(`${baseURL}/mcp`);
});
