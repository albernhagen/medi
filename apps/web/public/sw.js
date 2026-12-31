// Medi's service worker. It does two things: shows a phone notification and opens Medi when the person
// taps it (MEDI-588, ADR-0303), and keeps the last Areas page and forecasts the installed app loaded, to
// show them when there is no connection (MEDI-651, ADR-0334). Anyone can read this file, so it holds no
// data. The browser runs it as it is, with no build step. Its tests are
// app/notifications/service-worker.test.ts and lib/kept-pages-worker.test.ts.
/* global self, URL, caches, fetch, Request, Response, AbortSignal, setTimeout, crypto, document, location, clearTimeout */

// --- Notifications ---

/** The page for a notification with no address, or with one that isn't on this site. */
const AREAS = `${self.location.origin}/areas`;

/** What a push that can't be read shows: browsers want every push to show something. */
const UNREADABLE = { title: "Medi", body: "Open Medi to see what's new.", navigate: AREAS };

/** The API's message: Declarative Web Push JSON, which iOS 18.4 and later also reads by itself. */
function read(data) {
  try {
    const { title, body, navigate } = data.json().notification;
    if (typeof title === "string" && title) return { title, body: String(body ?? ""), navigate };
  } catch {
    // Not the API's JSON.
  }
  return UNREADABLE;
}

/** The address to open: the notification's own when it is a page of this site, else Areas. */
function pageFor(address) {
  try {
    const { href } = new URL(address);
    return href.startsWith(`${self.location.origin}/`) ? href : AREAS;
  } catch {
    return AREAS;
  }
}

/** Brings forward a window that already shows the page, or opens one. */
async function open(address) {
  const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  const there = windows.find(({ url }) => url === address);
  return there ? there.focus() : self.clients.openWindow(address);
}

self.addEventListener("push", (event) => {
  const { title, body, navigate } = read(event.data);
  event.waitUntil(
    self.registration.showNotification(title, {
      body,
      icon: "/app-icons/icon-192.png",
      data: { navigate },
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(open(pageFor(event.notification.data?.navigate)));
});

// --- Kept pages: the store ---
// One cache holds everything: whose pages they are, each page (its facts in a header, so a look-up
// reads no page text), and the styles and fonts the pages need. The page itself makes the copy
// (lib/kept-pages.ts). Change the name when a page's shape changes; old ones are deleted.

const STORE = "medi-kept-1";
const SESSION = "/kept/session";
const AREAS_PAGE = "/kept/areas";
const FORECASTS = "/kept/forecast/";
const FACTS = "x-kept";

/** How long to wait for the network before a kept page shows. */
const SLOW_MS = 5_000;
/** A session ends after 30 days without use (lib/session-renewal.ts), and its pages with it. */
const KEEP_MS = 30 * 24 * 60 * 60 * 1_000;
/** The most areas a person can save (AREA_LIMIT in app/areas/areas.ts). */
const MOST_FORECASTS = 25;

const json = (body, facts = {}) =>
  new Response(JSON.stringify(body), { headers: { [FACTS]: JSON.stringify(facts) } });
const pathOf = (request) => new URL(request.url).pathname;

/** Work on the store runs one at a time, so a page is never put back after a sign-out deleted it. */
let last = Promise.resolve();
function inTurn(work) {
  const done = last.then(work);
  last = done.catch(() => {});
  return done;
}

/** Counts ended sessions. An answer asked for before one says nothing about the session after it. */
let round = 0;

/** Deletes everything kept, and keeps nothing more until a page answers for a signed-in account. */
async function forget() {
  round++;
  await caches.delete(STORE);
  await (await caches.open(STORE)).put(SESSION, json({ account: null }));
  // A kept page still on screen goes too. Only kept pages listen for this.
  const windows = await self.clients.matchAll({ type: "window" });
  for (const window of windows) window.postMessage("medi-kept-pages-gone");
}

/** The account the pages are for: null after a sign-out, undefined when nothing was ever kept. */
async function keptAccount() {
  if (!(await caches.has(STORE))) return undefined;
  const answer = await (await caches.open(STORE)).match(SESSION);
  return answer ? (await answer.json()).account : undefined;
}

/**
 * Compares an answer from Medi with whose pages are kept, before the answer shows. proxy.ts names the
 * session's account in a header, "none" without a session, and "unknown" when it couldn't be renewed
 * just now, which says nothing. Sign-in with a `next` or `status` is where Medi sends someone whose
 * session the API refused, whatever the cookie says. With a `next`, someone whose renewal failed a
 * moment ago lands there too. `address` is where the answer led.
 */
async function checkSession(response, address, asked) {
  if (response.type === "opaqueredirect" || asked !== round) return;
  const account = response.headers.get("x-medi-account");
  const { pathname, searchParams } = new URL(address);
  const goesOn = account === "unknown" || response.headers.has("x-medi-renewed");
  const refused =
    pathname === "/sign-in" &&
    (searchParams.has("status") || (searchParams.has("next") && !goesOn));
  const kept = await keptAccount();
  if (kept === undefined) return;
  if (refused || account === "none") {
    if (kept !== null) await forget();
  } else if (account && account !== "unknown" && account !== kept) {
    if (kept !== null) await forget();
    await (await caches.open(STORE)).put(SESSION, json({ account }));
  }
}

/** Every kept page's facts, newest first; pages from a session that has ended by now are left out. */
async function keptPages() {
  if (!(await caches.has(STORE))) return [];
  const store = await caches.open(STORE);
  const pages = [];
  for (const request of await store.keys()) {
    const key = pathOf(request);
    if (key !== AREAS_PAGE && !key.startsWith(FORECASTS)) continue;
    const facts = JSON.parse((await store.match(request)).headers.get(FACTS));
    if (Date.now() - facts.loadedAt < KEEP_MS) pages.push({ key, ...facts });
  }
  return pages.sort((a, b) => b.loadedAt - a.loadedAt);
}

/** Fetches the styles a page needs and the fonts they name, unless the store has them. */
async function getFiles(styles) {
  const files = new Map();
  const get = async (path) => {
    // The address comes from a message, so it may only be a style or font of Medi's own build.
    if (!/^\/_next\/static\/(?:[\w-]+\/)*[\w.~%-]+\.(?:css|woff2)$/.test(path)) {
      throw new Error("Not one of Medi's built styles or fonts");
    }
    const kept = await caches.match(path, { cacheName: STORE });
    // Their names change with their content, so the browser's own copy will do.
    const response =
      kept ?? (await fetch(path, { cache: "force-cache", signal: AbortSignal.timeout(20_000) }));
    if (!response.ok) throw new Error(`${path}: ${response.status}`);
    files.set(path, response.clone());
    return response;
  };
  for (const path of styles) {
    const css = await (await get(path)).text();
    for (const [, name] of css.matchAll(/url\(["']?([^"')]+\.woff2)["']?\)/g)) {
      const font = new URL(name, new URL(path, self.location.origin));
      if (font.origin === self.location.origin) await get(font.pathname);
    }
  }
  return files;
}

/** Deletes kept forecasts of areas that are gone, or past the limit, and files no page needs. */
async function tidy(store, areas) {
  const pages = await keptPages();
  const newest = [...new Set(pages.flatMap(({ area }) => area ?? []))].slice(0, MOST_FORECASTS);
  const staying = pages.filter(
    ({ area }) => !area || (newest.includes(area) && (!areas || areas.includes(area))),
  );
  const needed = new Set([SESSION, ...staying.flatMap(({ key, files }) => [key, ...files])]);
  for (const request of await store.keys()) {
    if (!needed.has(pathOf(request))) await store.delete(request);
  }
}

/** A page finished loading: `page` is its copy, or null, and `areas` the saved areas' ids, or null. */
async function loaded({ account, page, areas }) {
  const files = page ? await getFiles(page.styles) : new Map();
  await inTurn(async () => {
    const kept = await keptAccount();
    if (kept === undefined ? !page : kept !== account) return;
    const store = await caches.open(STORE);
    if (kept === undefined) await store.put(SESSION, json({ account }));
    if (page) {
      for (const [path, response] of files) await store.put(path, response);
      const { facts, html, parts } = page;
      const key = facts.area ? `${FORECASTS}${facts.area}/${facts.views[0]}` : AREAS_PAGE;
      await store.put(key, json({ html, parts }, { ...facts, files: [...files.keys()] }));
    }
    await tidy(store, areas);
  });
}

self.addEventListener("message", (event) => {
  if (event.origin !== self.location.origin) return;
  const { type, ...message } = event.data ?? {};
  if (type === "loaded") event.waitUntil(loaded(message).catch(() => {}));
  if (type === "forget") {
    round++;
    event.waitUntil(inTurn(forget).then(() => event.ports[0]?.postMessage("done")));
  }
});

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => {
  const old = async () => {
    for (const name of await caches.keys()) {
      if (name.startsWith("medi-kept-") && name !== STORE) await caches.delete(name);
    }
    await self.clients.claim();
  };
  event.waitUntil(old());
});

// --- Kept pages: showing one ---

/** The kept page for an address, or undefined. The rules are in docs/features/offline-pages.md. */
function choose(pages, { pathname, searchParams: asked }) {
  if (pathname === "/areas" || pathname === "/") return pages.find(({ area }) => !area);
  if (pathname !== "/forecast") return undefined;
  const forecasts = pages.filter(({ area }) => area);
  // With no point, /forecast opens the last forecast.
  if (!asked.has("latitude")) return forecasts[0];
  const near = (a, b) => b !== null && Math.abs(a - Number(b)) < 1e-5;
  const here = forecasts.filter(
    ({ latitude, longitude, feet }) =>
      near(latitude, asked.get("latitude")) &&
      near(longitude, asked.get("longitude")) &&
      (!asked.has("elevation") || Number(asked.get("elevation")) === feet),
  );
  const named = here.filter(({ area }) => area === asked.get("area"));
  const own = named.length > 0 ? named : here;
  const view = asked.get("view");
  const shown = own.find(({ views }) => views.includes(view ?? "overview"));
  return shown ?? (view ? undefined : own[0]);
}

/** Text of a time on the device's clock: "Tue 6:55 PM", with the date once it is 6 days old. */
function timeText(ms) {
  const parts = new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).formatToParts(ms);
  const part = (type) => parts.find((p) => p.type === type).value;
  const time = `${part("hour")}:${part("minute")} ${part("dayPeriod")}`;
  const day = `${part("weekday")}, ${part("month")} ${part("day")}`;
  const recent = Date.now() - ms < 6 * 24 * 60 * 60 * 1_000;
  return { day, text: recent ? `${part("weekday")} ${time}` : `${day}, ${time}` };
}

/**
 * Runs in a kept page, which has none of Medi's own scripts. It takes the avalanche forecast away when
 * its time runs out with the page open, loads the live page when Medi can be reached again, leaves when
 * the kept pages are deleted, and makes the Areas table's column buttons work.
 */
function inKeptPage() {
  let timer;
  const check = () => {
    clearTimeout(timer);
    let next = 60 * 60 * 1_000;
    for (const part of document.querySelectorAll("[data-valid-until]")) {
      const left = Date.parse(part.dataset.validUntil) - Date.now();
      if (left > 0) next = Math.min(next, left);
      else if (part.dataset.afterExpiry) {
        part.textContent = part.dataset.afterExpiry;
        part.classList.add("after-expiry");
        delete part.dataset.validUntil;
      } else part.remove();
    }
    timer = setTimeout(check, next);
  };
  // A phone may say it is online before it is, so a try that fails is made again a few times.
  let retry;
  const live = (tries) => {
    clearTimeout(retry);
    fetch("/icon.svg", { method: "HEAD", cache: "no-store" })
      .then(({ ok }) => ok)
      .catch(() => false)
      .then((reached) => {
        if (reached) location.reload();
        else if (tries > 1) retry = setTimeout(live, 5_000, tries - 1);
      });
  };
  document.addEventListener("DOMContentLoaded", check);
  document.addEventListener("visibilitychange", () => {
    check();
    if (document.visibilityState !== "hidden" && self.navigator.onLine) live(1);
  });
  self.addEventListener("online", () => live(6));
  // Back to a page the browser held on to: it may be another person's by now.
  self.addEventListener("pageshow", ({ persisted }) => persisted && location.reload());
  self.navigator.serviceWorker.addEventListener("message", ({ data }) => {
    if (data === "medi-kept-pages-gone") location.reload();
  });
  self.navigator.serviceWorker.startMessages();
  document.addEventListener("click", ({ target }) => {
    const button = target.closest("[data-shows-group]");
    if (!button) return;
    for (const other of button.parentElement.children) {
      other.setAttribute("aria-pressed", String(other === button));
    }
    document.querySelector(".areas-table").dataset.group = button.dataset.showsGroup;
  });
}

/** A page of the worker's own making: only its one script runs, and it may ask nothing but Medi. */
function pageResponse(status, build) {
  const nonce = crypto.randomUUID();
  const policy =
    `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'self' 'unsafe-inline'; ` +
    `font-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; ` +
    `form-action 'none'; frame-ancestors 'none'`;
  return new Response(build(nonce), {
    status,
    headers: {
      "content-type": "text/html; charset=utf-8",
      "cache-control": "no-store",
      "content-security-policy": policy,
    },
  });
}

/** The kept page with its banner, without the parts whose avalanche forecast's time has passed. */
async function show({ key, loadedAt }, slow) {
  const record = await caches.match(key, { cacheName: STORE });
  if (!record) return undefined;
  const { html, parts } = await record.json();
  const now = Date.now();
  const fill = (text) =>
    text.replace(/<!--medi-kept-part-(\d+)-->/g, (_, n) => {
      const { until, current, after } = parts[n];
      return Date.parse(until) > now ? fill(current) : after;
    });
  const { day, text } = timeText(loadedAt);
  const today = timeText(now).day === day ? "" : ` “Today” on it is ${day}.`;
  const why = slow ? "Slow connection." : "No connection.";
  const banner =
    `<div class="kept-banner" role="status">${why} Showing the forecast loaded ` +
    `<time datetime="${new Date(loadedAt).toISOString()}">${text}</time>.${today} ` +
    `<a href="">Try again</a></div>`;
  return pageResponse(200, (nonce) => {
    const script = `<script nonce="${nonce}">(${inKeptPage})()</script>`;
    return `<!doctype html>${fill(html).replace("<!--medi-kept-banner-->", () => banner + script)}`;
  });
}

/** Medi's page for an address with no copy. It needs no file: the colours are globals.css's own. */
function missing(areas) {
  const link = areas
    ? `<p><a href="/areas">Open the Areas page loaded ${timeText(areas.loadedAt).text}</a></p>`
    : "";
  return pageResponse(
    503,
    () => `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>No connection · Medi</title>
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<style>:root{color-scheme:light dark;--ground:#ffffff;--ink:#0a0a0a;--link:#1747b5}
@media(prefers-color-scheme:dark){:root{--ground:#0c0d0e;--ink:#f4f4f5;--link:#9cc9ff}}
body{margin:0;padding:calc(56px + env(safe-area-inset-top)) 24px 24px;background:var(--ground);color:var(--ink);font:1rem/1.5 system-ui,sans-serif}
main{max-width:34rem;margin:0 auto}h1{font-size:1.75rem;line-height:1.2}
a{display:inline-block;padding:10px 0;color:var(--link)}</style></head>
<body><main><h1>No connection</h1>
<p>Medi can't be reached, and this page was not loaded on this device before, so there is no copy to show.</p>
${link}<p><a href="">Try again</a></p></main></body></html>`,
  );
}

/** Asks the network, and deletes what is kept if the answer is for another session. */
async function ask(request) {
  const asked = round;
  const response = await fetch(request);
  await inTurn(() => checkSession(response, response.url || request.url, asked)).catch(() => {});
  return response;
}

/** How Next.js writes a redirect into a page it had already begun to send. */
const IN_PAGE_SIGN_IN = /NEXT_REDIRECT;\w+;(\/sign-in\?\w+=)/;

/**
 * Finds out where an answer leads that came after a kept page showed. The browser never opens it, so
 * it doesn't go on to sign-in when the session has ended, and the answer's own address doesn't say it.
 */
async function followLate(network, address, asked) {
  let answer = await network;
  if (answer.type === "opaqueredirect") {
    answer = await ask(new Request(address, { cache: "no-store" }));
  }
  const signIn = IN_PAGE_SIGN_IN.exec(await answer.text())?.[1];
  if (signIn) {
    await inTurn(() => checkSession(answer, `${self.location.origin}${signIn}`, asked));
  }
}

/** The network's page. A kept one only when the network fails or hasn't answered in 5 seconds. */
async function openPage(event) {
  const asked = round;
  const network = ask(event.request);
  // Its answer still says whose session it is after a kept page showed.
  event.waitUntil(network.catch(() => {}));
  const slow = new Promise((resolve) => setTimeout(resolve, SLOW_MS, "slow"));
  const first = await Promise.race([network.catch(() => "failed"), slow]);
  if (typeof first !== "string") return first;
  const pages = await inTurn(keptPages).catch(() => []);
  const page = choose(pages, new URL(event.request.url));
  const kept = page && (await show(page, first === "slow").catch(() => undefined));
  const none = () => missing(pages.find(({ area }) => !area));
  if (kept) {
    event.waitUntil(followLate(network, event.request.url, asked).catch(() => {}));
    return kept;
  }
  return first === "slow" ? network.catch(none) : none();
}

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const { origin, pathname } = new URL(request.url);
  if (origin !== self.location.origin || request.method !== "GET") return;
  if (pathname.startsWith("/_next/static/")) {
    // A new name for each change, so the kept copy is never old. Only kept pages' files are there.
    const kept = caches.match(pathname, { cacheName: STORE }).catch(() => undefined);
    event.respondWith(kept.then((file) => file ?? fetch(request)));
  } else if (pathname.startsWith("/sign-in/")) {
    // Google's way in and out: only redirects, which the browser follows by itself.
  } else if (request.mode === "navigate") {
    event.respondWith(openPage(event));
  } else if (request.headers.has("rsc")) {
    // The app's own load of a page's data, such as Refresh: always the network, but it can find the
    // session ended.
    event.respondWith(ask(request));
  }
});
