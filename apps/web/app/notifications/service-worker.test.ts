import { readFileSync } from "node:fs";
import { join } from "node:path";
import { runInNewContext } from "node:vm";
import { describe, expect, it } from "vitest";
import { returnPath, signInRedirect } from "../sign-in/session";

// public/sw.js (MEDI-588, ADR-0303), run as the browser runs it, on stand-ins for what it may use.

const SITE = "https://medi.example.com";
const SCRIPT = readFileSync(join(import.meta.dirname, "../../public/sw.js"), "utf8");

type Handler = (event: object) => void;
interface Shown {
  title: string;
  body: string;
  icon: string;
  data: { navigate?: unknown };
}

/** The worker with `windows` open, and what it did. */
function worker(windows: string[] = []) {
  const handlers = new Map<string, Handler>();
  const shown: Shown[] = [];
  const opened: string[] = [];
  const focused: string[] = [];
  const clients = {
    matchAll: async (query: object) => {
      expect(query).toEqual({ type: "window", includeUncontrolled: true });
      return windows.map((url) => ({ url, focus: async () => focused.push(url) }));
    },
    openWindow: async (url: string) => opened.push(url),
  };
  const registration = {
    showNotification: async (title: string, options: Omit<Shown, "title">) => {
      shown.push({ title, ...options });
    },
  };
  const self = {
    location: { origin: SITE },
    clients,
    registration,
    addEventListener: (type: string, handler: Handler) => handlers.set(type, handler),
  };
  // Nothing else is there: no caches, indexedDB or fetch, so a push or a tap that used one would throw.
  runInNewContext(SCRIPT, { self, URL });

  /** Sends an event, and waits for the work the worker asked the browser to wait for. */
  const send = async (type: string, event: object) => {
    const waits: Promise<unknown>[] = [];
    handlers.get(type)!({ ...event, waitUntil: (work: Promise<unknown>) => waits.push(work) });
    expect(waits).toHaveLength(1);
    await Promise.all(waits);
  };
  const push = (body: string | null) =>
    send("push", { data: body === null ? null : { json: () => JSON.parse(body) as unknown } });
  /** Sends the API's message for `navigate`, then taps what it showed. */
  const tap = async (navigate?: unknown) => {
    const notification = { title: "Medi", body: "Hello", navigate };
    await push(JSON.stringify({ web_push: 8030, notification }));
    let closed = false;
    const close = () => {
      closed = true;
    };
    await send("notificationclick", { notification: { ...shown.at(-1), close } });
    expect(closed).toBe(true);
  };
  return { handlers, shown, opened, focused, push, tap };
}

describe("the service worker", () => {
  it("GivenTheScript_ThenItListensOnlyForNotificationsAndTheKeptPages", async () => {
    // The other four are for the pages kept on the device (ADR-0334): lib/kept-pages-worker.test.ts.
    expect([...worker().handlers.keys()].sort()).toEqual(
      ["activate", "fetch", "install", "message", "notificationclick", "push"].sort(),
    );
    const code = SCRIPT.replaceAll(/^\s*(\/\/|\/\*).*$/gm, "");
    expect(code).not.toMatch(/\b(indexedDB|importScripts|cookieStore)\b/);
  });

  it("GivenAPush_ThenItsTitleAndTextShow", async () => {
    const { push, shown } = worker();
    const notification = {
      title: "Red Mountain Pass",
      body: "Danger is 4 High",
      navigate: `${SITE}/areas`,
    };
    await push(JSON.stringify({ web_push: 8030, notification }));
    expect(shown).toEqual([
      {
        title: "Red Mountain Pass",
        body: "Danger is 4 High",
        icon: "/app-icons/icon-192.png",
        data: { navigate: `${SITE}/areas` },
      },
    ]);
  });

  it.each([null, "not JSON", "{}", "null", '{"notification":{"title":""}}'])(
    "GivenAPushItCantRead (%s)_ThenStillShowsOneThatOpensAreas",
    async (body) => {
      const { push, shown } = worker();
      await push(body);
      expect(shown).toEqual([
        expect.objectContaining({ title: "Medi", data: { navigate: `${SITE}/areas` } }),
      ]);
    },
  );

  it("GivenATap_ThenOpensThePageItIsAbout", async () => {
    const { tap, opened } = worker([`${SITE}/areas`]);
    const page = `${SITE}/forecast?latitude=39.1&longitude=-107.6#avalanche`;
    await tap(page);
    expect(opened).toEqual([page]);
  });

  it("GivenThePageIsAlreadyOpen_WhenTapped_ThenBringsItForward", async () => {
    const { tap, opened, focused } = worker([`${SITE}/notifications`, `${SITE}/areas`]);
    await tap(`${SITE}/areas`);
    expect(focused).toEqual([`${SITE}/areas`]);
    expect(opened).toEqual([]);
  });

  it.each([
    "https://evil.example/areas",
    "https://medi.example.com.evil.example/",
    "https://medi.example.com@evil.example/",
    "http://medi.example.com/areas",
    "https://medi.example.com:8443/areas",
    "//evil.example/",
    "javascript:alert(1)",
    `blob:${SITE}/1234`,
    "/areas",
    "",
    42,
    null,
    undefined,
  ])("GivenAnAddressThatIsntOnThisSite (%s)_WhenTapped_ThenOpensAreas", async (navigate) => {
    const { tap, opened } = worker();
    await tap(navigate);
    expect(opened).toEqual([`${SITE}/areas`]);
  });

  it.each(["/areas", "/forecast?latitude=39.1&longitude=-107.6", "/notifications?area=a1"])(
    "GivenNoSession_WhenATapOpens%s_ThenSignInComesBackToIt",
    (page) => {
      const { pathname, search } = new URL(page, SITE);
      const target = new URL(signInRedirect(pathname, search, undefined)!, SITE);
      expect(target.pathname).toBe("/sign-in");
      expect(returnPath(target.searchParams.get("next"))).toBe(page);
    },
  );
});
