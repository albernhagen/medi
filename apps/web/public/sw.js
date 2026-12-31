// Medi's service worker (MEDI-588, ADR-0303): it shows a phone notification and opens Medi when the
// person taps it, nothing else. It has no fetch handler and stores nothing, so no signed-in page or
// API answer is ever kept on the device. Anyone can read this file, so it holds no data. The browser
// runs it as it is, with no build step. Its test is app/notifications/service-worker.test.ts.
/* global self, URL */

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
