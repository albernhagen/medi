// The web app's content security policy (MEDI-321, ADR-0169): the browser rule for which hosts a
// page may load from or send to. Pure, so proxy.ts builds it per request and the tests read it.

/** Map tiles, fonts and sprites for the Areas map (MEDI-304). It learns the viewer's IP address
 * and the map area viewed, never the account or area names. */
export const TILE_HOST = "https://tiles.openfreemap.org";

/** Elevation tiles for the Areas map's shaded terrain (MEDI-516, ADR-0180): Terrain Tiles on AWS.
 * Like the tile host, it learns the viewer's IP address and the map area viewed, nothing else. */
export const TERRAIN_HOST = "https://elevation-tiles-prod.s3.amazonaws.com";

/** Google's sign-in page: the Google button's form ends in a redirect there (ADR-0095). */
export const GOOGLE_SIGN_IN_HOST = "https://accounts.google.com";

/**
 * Where a client may be sent once the person presses Allow or Cancel on /connect (ADR-0343): the hosts
 * the API takes clients from, and a program on the person's own computer, at any port.
 */
export const CONNECT_HOSTS = [
  "https://claude.ai",
  "https://claude.com",
  "http://localhost:*",
  "http://127.0.0.1:*",
];

/** The request header proxy.ts sets to the nonce, for the root layout's inline scripts. */
export const NONCE_HEADER = "x-nonce";

/** 16 random bytes as base64: a fresh, unguessable nonce for one request. */
export function newNonce(fill: (bytes: Uint8Array) => Uint8Array): string {
  return btoa(String.fromCharCode(...fill(new Uint8Array(16))));
}

/**
 * The policy for one response. Scripts run only from Medi or with this request's nonce, which
 * Next.js puts on its own scripts by reading this header. Inline style attributes stay allowed:
 * React's `style` prop renders them, and a nonce can't cover an attribute. `dev` adds
 * 'unsafe-eval', which React needs only in `next dev`. `connect` is for /connect alone: its form ends in
 * a redirect to the client, and Chrome checks a form's redirects against form-action.
 */
export function contentSecurityPolicy(
  nonce: string,
  { dev, connect = false }: { dev: boolean; connect?: boolean },
): string {
  const directives: Record<string, string[]> = {
    "default-src": ["'self'"],
    "script-src": ["'self'", `'nonce-${nonce}'`, ...(dev ? ["'unsafe-eval'"] : [])],
    "style-src": ["'self'", "'unsafe-inline'"],
    "img-src": ["'self'", "data:", "blob:", TILE_HOST, TERRAIN_HOST],
    "font-src": ["'self'", TILE_HOST],
    "connect-src": ["'self'", TILE_HOST, TERRAIN_HOST],
    "worker-src": ["'self'", "blob:"],
    // The map library's workers, for browsers older than worker-src (Safari before 15.5).
    "child-src": ["'self'", "blob:"],
    "object-src": ["'none'"],
    "base-uri": ["'self'"],
    "form-action": ["'self'", GOOGLE_SIGN_IN_HOST, ...(connect ? CONNECT_HOSTS : [])],
    "frame-ancestors": ["'none'"],
  };
  return Object.entries(directives)
    .map(([name, sources]) => `${name} ${sources.join(" ")}`)
    .join("; ");
}
