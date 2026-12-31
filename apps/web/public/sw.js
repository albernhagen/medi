// Medi's service worker. It shows a phone notification and opens Medi when the person taps it
// (MEDI-588, ADR-0303). In the installed app it also keeps the last loaded Areas page and the last
// loaded forecast of each saved area, to show when there is no signal (MEDI-651, ADR-0328). The rules
// are in docs/architecture/components/kept-pages.md. Anyone can read this file, so it holds no data.
// The browser runs it as it is, with no build step. Its tests are app/notifications/service-worker.test.ts
// and lib/kept-pages-worker.test.ts.
/* global self, URL, URLSearchParams, Headers, Response, caches, fetch, setTimeout */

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

// --- Pages kept for when there is no signal (MEDI-651) ---

/** Where the kept pages are. Deleted as a whole when the session ends. */
const PAGES = "medi-pages";
/**
 * The app's own scripts, styles, fonts and icons: nothing private. The page makes this store in the
 * installed app (lib/kept-pages-browser.ts), and without it nothing is kept.
 */
const FILES = "medi-files";
/** How long the network has to start its answer before a kept page shows. */
const WAIT_MS = 5000;
/** The most saved areas a person has, so the most forecasts kept (AREA_LIMIT in app/areas/areas.ts). */
const MOST_FORECASTS = 25;
/** Files no kept page names, such as a chart's script loaded on a press: the newest stay. */
const MOST_OTHER_FILES = 60;

/** The pages that are kept. */
const PATHS = ["/areas", "/forecast"];

/** Whose session a page was made for, set by proxy.ts: a hash of the account, or "none". */
const ACCOUNT_HEADER = "x-medi-account";
/** What the worker notes on a page it keeps: when, its address, whose it is and its files. */
const KEPT_HEADER = "x-medi-kept";

/** Goes up when kept pages are deleted, so a page still loading for the old session isn't kept. */
let session = 0;
/** The kept page's address a person was just sent on to, which shows it without asking again. */
let sent = null;
let last = Promise.resolve();

/** Runs work on the kept pages one piece at a time: nothing is shown or kept during a delete. */
function inTurn(work) {
  const turn = last.then(work);
  last = turn.catch(() => {});
  return turn;
}

/** Deletes every kept page. */
function forget() {
  session += 1;
  sent = null;
  return inTurn(() => caches.delete(PAGES));
}

/** An address without its "#section". */
const address = ({ href }) => href.split("#")[0];

/** Every kept page as { key, response, at, url, account, files }. */
async function keptPages() {
  if (!(await caches.has(PAGES))) return [];
  const store = await caches.open(PAGES);
  return Promise.all(
    (await store.keys()).map(async (key) => {
      const response = await store.match(key);
      return { key, response, ...JSON.parse(response.headers.get(KEPT_HEADER)) };
    }),
  );
}

const forecastKey = (id) => `${self.location.origin}/forecast?${new URLSearchParams({ area: id })}`;

/** The coordinates in a forecast's address, or null. */
function pointOf(url) {
  const [latitude, longitude] = ["latitude", "longitude"].map((name) =>
    parseFloat(url.searchParams.get(name) ?? ""),
  );
  return Number.isNaN(latitude) || Number.isNaN(longitude) ? null : { latitude, longitude };
}

/** The same point, as savedAt in app/areas/areas.ts decides it: within about a metre. */
const samePoint = (a, b) =>
  Math.abs(a.latitude - b.latitude) < 1e-5 && Math.abs(a.longitude - b.longitude) < 1e-5;

/**
 * The kept page for an address, or undefined. A forecast is found by its area, else by its point,
 * whichever of its views was loaded last. /forecast alone means the last forecast, as it does online.
 */
async function keptFor(url) {
  if (!PATHS.includes(url.pathname)) return undefined;
  const pages = await keptPages();
  if (url.pathname === "/areas") return pages.find(({ key }) => key.url === AREAS);
  const forecasts = pages.filter(({ key }) => key.url !== AREAS).sort((a, b) => b.at - a.at);
  const id = url.searchParams.get("area");
  if (id !== null) return forecasts.find(({ key }) => key.url === forecastKey(id));
  const point = pointOf(url);
  if (point) return forecasts.find((page) => samePoint(pointOf(new URL(page.url)), point));
  return url.search ? undefined : forecasts[0];
}

/** A kept page, marked on its <html> with its load time, for lib/kept-pages-browser.ts to read. */
async function show({ response, at }, slow) {
  const mark = `<html data-kept="${at}"${slow ? ' data-kept-slow=""' : ""}`;
  const headers = new Headers(response.headers);
  headers.delete(KEPT_HEADER);
  return new Response((await response.text()).replace(/<html\b/, mark), { headers });
}

/**
 * What a page says about itself (lib/kept-pages-mark.tsx): "areas <ids>" for an Areas
 * page, "areas-failed <ids>" for one whose rows didn't load, or "forecast <id>". Null for any other
 * page. The mark is in the HTML, or in the router's own format when it asked for the page's data.
 */
function markOf(text) {
  const [, words] =
    /(?:<span hidden="" data-medi-keep="|"data-medi-keep":")([\w -]*)"/.exec(text) ?? [];
  if (words === undefined) return null;
  const [kind, ...ids] = words.split(" ").filter(Boolean);
  return { kind, ids };
}

/** The app's own files a page names, as addresses on this site. */
function filesOf(html) {
  const names = html.match(
    /static\/(?:chunks|css|media)\/[\w./~@%()[\]-]+?\.(?:m?js|css|woff2)\b/g,
  );
  return [...new Set(names ?? [])].map((name) => `${self.location.origin}/_next/${name}`);
}

/** Deletes the files no kept page names, but for the newest few. */
async function dropOldFiles() {
  const named = new Set((await keptPages()).flatMap(({ files }) => files));
  const store = await caches.open(FILES);
  const others = (await store.keys()).filter(({ url }) => !named.has(url));
  await Promise.all(others.slice(0, -MOST_OTHER_FILES).map((key) => store.delete(key)));
}

/** Deletes the forecasts of areas that aren't in the list any more. */
async function dropAreas(ids) {
  if (!(await caches.has(PAGES))) return;
  const listed = new Set([AREAS, ...ids.map(forecastKey)]);
  const store = await caches.open(PAGES);
  const gone = (await store.keys()).filter(({ url }) => !listed.has(url));
  await Promise.all(gone.map((key) => store.delete(key)));
}

/** Makes sure the files a page needs are in the store. Rejects when one can't be had. */
async function storeFiles(names) {
  const store = await caches.open(FILES);
  await Promise.all(names.map(async (name) => (await store.match(name)) ?? store.add(name)));
}

/** Puts one page in the store, in place of its earlier copy. */
async function put(key, html, headers, note) {
  // Never two accounts' pages together.
  if ((await keptPages()).some(({ account }) => account !== note.account)) {
    await caches.delete(PAGES);
  }
  const store = await caches.open(PAGES);
  const kept = new Headers({ [KEPT_HEADER]: JSON.stringify(note) });
  for (const name of ["content-type", "content-security-policy"]) {
    if (headers.has(name)) kept.set(name, headers.get(name));
  }
  await store.put(key, new Response(html, { headers: kept }));
  const forecasts = (await keptPages()).filter((page) => page.key.url !== AREAS);
  const over = forecasts.sort((a, b) => b.at - a.at).slice(MOST_FORECASTS);
  await Promise.all(over.map((page) => store.delete(page.key)));
  await dropOldFiles();
}

/**
 * Keeps the page a person just loaded, from a copy of the same answer, once all of it has come.
 * Anything but a whole Areas page or saved area's forecast leaves the earlier copy as it is.
 */
async function keep(response, url, started, at) {
  const account = response.headers.get(ACCOUNT_HEADER);
  if (!response.ok || response.redirected || !account || account === "none") return;
  if (!PATHS.includes(url.pathname)) return;
  if (!(await caches.has(FILES))) return;
  // Rejects when the answer was cut off.
  const text = await response.text();
  const mark = markOf(text);
  if (!mark) return;
  const html = response.headers.get("content-type")?.startsWith("text/html");
  const whole = html && /<\/html>\s*$/.test(text);
  const key = mark.kind === "areas" ? AREAS : mark.kind === "forecast" && forecastKey(mark.ids[0]);
  const files = filesOf(text);
  // Before the turn, so a slow file never holds up a kept page. Without its files a page can't run.
  const canKeep =
    whole &&
    key &&
    (await storeFiles(files).then(
      () => true,
      () => false,
    ));
  await inTurn(async () => {
    if (session !== started) return;
    if (canKeep) await put(key, text, response.headers, { at, url: address(url), account, files });
    if (mark.kind.startsWith("areas")) await dropAreas(mark.ids);
  });
}

/**
 * Whether asking for this address means the session ended or a new one starts: the server sends a
 * refused session to /sign-in with a query, and signing in and out go through it. /sign-in alone is
 * also a page a signed-in person can open.
 */
function changesSession(method, { pathname, search, searchParams }) {
  if (pathname.startsWith("/sign-in/")) return true;
  if (pathname !== "/sign-in") return false;
  return method !== "GET" || (search !== "" && ["next", "status"].some((n) => searchParams.has(n)));
}

/** Asks the network, and deletes the kept pages first when the answer is for another session. */
async function fromNetwork(request, url) {
  let started = session;
  const response = await fetch(request);
  const at = Date.now();
  const account = response.headers.get(ACCOUNT_HEADER);
  // An answer that was on its way when the session changed says nothing about the new one.
  if (session === started) {
    // The browser follows a page's redirect, so the worker sees only that there is one. Areas and a
    // forecast redirect only to sign-in, and nobody follows one that comes after a kept page showed.
    const refused =
      response.type === "opaqueredirect"
        ? PATHS.includes(url.pathname)
        : response.redirected && changesSession("GET", new URL(response.url));
    const pages = account === null ? [] : await inTurn(keptPages).catch(() => []);
    if (session === started && (refused || pages.some((page) => page.account !== account))) {
      const gone = forget().catch(() => {});
      // This answer is the new session's first, so it may be kept.
      started = session;
      await gone;
    }
  }
  const keeping = keep(response.clone(), url, started, at).catch(() => {});
  return { response, keeping };
}

/** The page for an address with no kept copy. Its colours are design.md's ground, ink, quiet and link. */
function notLoaded(url) {
  const page = PATHS.includes(url.pathname);
  const words = page
    ? "This page wasn't loaded on this device before, so Medi can't show it without a connection."
    : "Medi can't show this page without a connection.";
  const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>No connection | Medi</title>
<style>
:root { color-scheme: light dark; --ground: #ffffff; --ink: #0a0a0a; --quiet: #55575c; --link: #1747b5; }
@media (prefers-color-scheme: dark) {
  :root { --ground: #0c0d0e; --ink: #f4f4f5; --quiet: #b6b8be; --link: #9cc9ff; }
}
body { margin: 0; background: var(--ground); color: var(--ink); font: 1rem/1.5 system-ui, sans-serif;
  padding: max(40px, env(safe-area-inset-top)) max(16px, env(safe-area-inset-right)) 40px max(16px, env(safe-area-inset-left)); }
main { max-width: 70ch; margin: 0 auto; }
h1 { font-size: 1.75rem; line-height: 1.2; margin: 0 0 12px; }
p { margin: 0 0 12px; }
.quiet { color: var(--quiet); }
a { display: inline-flex; align-items: center; min-height: 44px; margin-right: 24px; color: var(--link); }
</style>
</head>
<body>
<main>
<h1>No connection</h1>
<p>${words}</p>
<p class="quiet">The installed app keeps the last Areas page and the last forecast you loaded for each saved area.</p>
<p><a href="">Try again</a><a href="/areas">Areas</a></p>
</main>
</body>
</html>`;
  const policy =
    "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'";
  return new Response(html, {
    status: 503,
    headers: { "content-type": "text/html; charset=utf-8", "content-security-policy": policy },
  });
}

/** Shows a kept page, or undefined when there is none for the address. */
async function openKept(url, slow) {
  const kept = await inTurn(() => keptFor(url)).catch(() => undefined);
  if (!kept) return undefined;
  if (kept.url === address(url)) return show(kept, slow);
  // Another view of the same area: go to the kept one's own address, so the page and it agree. The
  // empty "#" drops the asked one's section, which this view may not have.
  sent = { url: kept.url, slow, until: Date.now() + WAIT_MS };
  return Response.redirect(`${kept.url}#`, 302);
}

/** A page: the network's when it starts to answer in time, else the kept one. */
async function openPage(url, network) {
  const answered = network.then(
    ({ response }) => response,
    () => null,
  );
  const wait = new Promise((done) => {
    setTimeout(() => done("slow"), WAIT_MS);
  });
  const first = await Promise.race([answered, wait]);
  if (first && first !== "slow") return first;
  const kept = await openKept(url, first === "slow");
  // Only slow, with nothing to show meanwhile: go on waiting, as MEDI-651 asks. "Wasn't loaded before" is
  // for a network that failed, now or after the wait: showing it sooner would throw away a late answer.
  return kept ?? (await answered) ?? notLoaded(url);
}

const FILE = /^\/(?:_next\/static\/|app-icons\/|apple-icon$|icon\.svg$|manifest\.webmanifest$)/;

/** One of the app's own files. A built one never changes under its name; an icon can. */
async function openFile(event, url) {
  const { request } = event;
  const store = (await caches.has(FILES)) ? await caches.open(FILES) : null;
  const kept = await store?.match(request, { ignoreVary: true });
  if (kept && url.pathname.startsWith("/_next/")) return kept;
  try {
    const response = await fetch(request);
    if (store && response.status === 200) {
      event.waitUntil(store.put(request, response.clone()).catch(() => {}));
    }
    return response;
  } catch (error) {
    if (kept) return kept;
    throw error;
  }
}

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  if (changesSession(request.method, url)) event.waitUntil(forget());
  if (request.method !== "GET" || url.pathname.startsWith("/sign-in/")) return;
  if (FILE.test(url.pathname)) {
    event.respondWith(openFile(event, url));
    return;
  }
  const page = request.mode === "navigate";
  // The router asks for a page's data, not its HTML, when the person moves inside the app.
  if (!page && !request.headers.has("rsc")) return;
  const go = page && sent?.url === address(url) && Date.now() < sent.until ? sent : null;
  if (page) sent = null;
  if (go) {
    // The network was asked for this page a moment ago, at the address the person opened.
    event.respondWith(
      openKept(url, go.slow).then((kept) => kept ?? openPage(url, fromNetwork(request, url))),
    );
    return;
  }
  const network = fromNetwork(request, url);
  event.waitUntil(network.then(({ keeping }) => keeping).catch(() => {}));
  event.respondWith(page ? openPage(url, network) : network.then(({ response }) => response));
});

// A new worker takes over at once, so one with old rules never goes on keeping pages.
self.addEventListener("install", (event) => event.waitUntil(self.skipWaiting()));
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));
