// The browser tests' stand-in for the Go API: `node e2e/stand-in-api.mjs <port>`, started by
// playwright.config.ts. It listens on this machine only, reads files in this repo and calls nothing.
import { Buffer } from "node:buffer";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import process from "node:process";
import { setTimeout as wait } from "node:timers/promises";
import { URL } from "node:url";
import { answerFor } from "./answers.mjs";
import { claudeAnswerFor } from "./claude-answers.mjs";

const HOST = "127.0.0.1";
const port = Number(process.argv[2]);

/** Alert choices saved through PUT, by token and then area id, so one test's saves aren't another's. */
const saved = new Map();

/** The models switched off on the charts, saved through PUT, by token. */
const chartModels = new Map();

/** A token that starts with this can't save its choice of models (MEDI-428). */
const MODELS_FAIL = "models-fail-";

/** The units chosen through PUT /me/units, by token. */
const units = new Map();

/** A token that starts with this can't save its units. */
const NO_UNITS = "no-units-";

/** Default elevations saved through PATCH, by token and then area id. */
const defaults = new Map();

/** A token that starts with this has a third elevation in each area, the most an area follows. */
const THREE_ELEVATIONS = "three-";

/** This token's default elevations don't save, and its forecast at another elevation doesn't load. */
const NO_ELEVATIONS = "no-elevations";

/** This token gets the avalanche forecast late, so a test sees the page before the rating. */
const SLOW_DANGER = { token: "slow-danger", ms: 2_500 };

/** How long each route waits before it answers, by token: `{ "/areas": 3000 }`, or "*" for every route.
    A test sets it through PUT /test/delays once its page has loaded, for what a slow tab change does. */
const delays = new Map();

/**
 * A token that starts with this gets no probabilities the first time it asks, and for "daily-limit-" none
 * at all that day, for the likely range's errors and "Try again" (MEDI-654).
 */
const RANGE_FAILS_ONCE = "range-fails-once-";
const DAILY_LIMIT = "daily-limit-";
const rangeFailed = new Set();

/** Devices signed up for notifications, by token. None is ever sent one. */
const devices = new Map();

async function readText(request) {
  let text = "";
  for await (const chunk of request) text += chunk;
  return text;
}

const readJson = async (request) => JSON.parse(await readText(request));

async function answerDevices(request, path, token) {
  const own = devices.get(token) ?? [];
  if (request.method === "GET") return { status: 200, body: { devices: own } };
  if (path === "/push/devices") {
    const { endpoint, label } = await readJson(request);
    const id = createHash("sha256").update(endpoint).digest("hex");
    const device = { id, label, createdAt: new Date().toISOString() };
    devices.set(token, [...own.filter((other) => other.id !== id), device]);
    return { status: 201, body: device };
  }
  const id = path.split("/")[3];
  if (!own.some((device) => device.id === id)) {
    return { status: 404, body: { error: "no such device", code: "not_found" } };
  }
  if (request.method === "DELETE") {
    devices.set(
      token,
      own.filter((device) => device.id !== id),
    );
  }
  return { status: 204 };
}

async function saveAlerts(request, token, id) {
  const { choices } = await readJson(request);
  saved.set(token, new Map(saved.get(token)).set(id, choices));
  return { status: 200, body: { areaId: id, choices } };
}

function withSaved({ status, body }, token) {
  const own = saved.get(token);
  if (!own) return { status, body };
  const areas = body.areas.map((area) => ({
    ...area,
    choices: own.get(area.areaId) ?? area.choices,
  }));
  return { status, body: { areas } };
}

/** PATCH /areas/{id} with a default elevation. The tests rename nothing. */
async function saveDefault(request, token, id) {
  if (token === NO_ELEVATIONS) {
    return { status: 503, body: { error: "try again", code: "areas_unavailable" } };
  }
  const { defaultElevationFeet } = await readJson(request);
  defaults.set(token, new Map(defaults.get(token)).set(id, defaultElevationFeet));
  const { areas } = withDefaults(answerFor({ path: "/areas", token }), token).body;
  return { status: 200, body: areas.find((area) => area.id === id) };
}

async function saveChartModels(request, token) {
  if (token.startsWith(MODELS_FAIL)) {
    return { status: 503, body: { error: "try again", code: "chart_models_unavailable" } };
  }
  const body = await readJson(request);
  chartModels.set(token, body);
  return { status: 200, body };
}

function withDefaults({ status, body }, token) {
  const own = defaults.get(token);
  const areas = body.areas.map((area) => {
    const [place] = area.elevations;
    const third = { label: "Down at the trailhead", feet: place.feet - 1500 };
    return {
      ...area,
      elevations: token.startsWith(THREE_ELEVATIONS)
        ? [...area.elevations, third]
        : area.elevations,
      defaultElevationFeet: own?.get(area.id) ?? place.feet,
    };
  });
  return { status, body: { areas } };
}

/** PUT /me/units, and GET /me with what it saved. */
async function saveUnits(request, token) {
  const asked = await readJson(request);
  if (token.startsWith(NO_UNITS)) {
    return { status: 503, body: { error: "try again", code: "units_unavailable" } };
  }
  units.set(token, asked.units);
  return { status: 200, body: { units: asked.units } };
}

async function answer(request, path, query, token) {
  if (path === "/test/delays" && request.method === "PUT") {
    delays.set(token, await readJson(request));
    return { status: 204 };
  }
  const slow = delays.get(token);
  if (slow) await wait(slow[path] ?? slow["*"] ?? 0);
  if (path === "/mcp" || path.startsWith("/oauth/")) {
    const { method, headers } = request;
    const body = await readText(request);
    const found = claudeAnswerFor({ method, path, query, token, cookie: headers.cookie, body });
    if (found) return found;
  }
  const [, area] = /^\/areas\/([^/]+)$/.exec(path) ?? [];
  if (request.method === "PATCH" && area && token) return saveDefault(request, token, area);
  const [, id] = /^\/areas\/([^/]+)\/alert-choices$/.exec(path) ?? [];
  if (request.method === "PUT" && id && token) return saveAlerts(request, token, id);
  if (request.method === "PUT" && path === "/chart-models" && token) {
    return saveChartModels(request, token);
  }
  if (path.startsWith("/push/devices") && token) return answerDevices(request, path, token);
  if (request.method === "PUT" && path === "/me/units" && token) return saveUnits(request, token);
  if (request.method !== "GET") {
    return { status: 405, body: { error: "GET only", code: "get_only" } };
  }
  if (token === SLOW_DANGER.token && path === "/avalanche/forecast") await wait(SLOW_DANGER.ms);
  if (token === NO_ELEVATIONS && path === "/weather/forecast" && query.has("elevationFeet")) {
    return { status: 503, body: { error: "try again", code: "forecast_unavailable" } };
  }
  if (path === "/weather/probabilities" && token?.startsWith(DAILY_LIMIT)) {
    return { status: 503, body: { error: "come back tomorrow", code: "daily_limit" } };
  }
  if (
    path === "/weather/probabilities" &&
    token?.startsWith(RANGE_FAILS_ONCE) &&
    !rangeFailed.has(token)
  ) {
    rangeFailed.add(token);
    return { status: 502, body: { error: "try again", code: "provider_failed" } };
  }
  if (path === "/chart-models" && chartModels.has(token)) {
    return { status: 200, body: chartModels.get(token) };
  }
  const found = answerFor({ path, query, token });
  if (path === "/me" && units.has(token)) found.body.units = units.get(token);
  if (path === "/areas" && found.status === 200) return withDefaults(found, token);
  return path === "/areas/alert-choices" ? withSaved(found, token) : found;
}

const server = createServer(async (request, response) => {
  const { pathname, searchParams } = new URL(request.url, `http://${HOST}`);
  const token = /^Bearer (.+)$/.exec(request.headers.authorization ?? "")?.[1];
  const { status, body, headers = {} } = await answer(request, pathname, searchParams, token);
  // A page asked for something with no fixture: its section would show as failed in the screenshot.
  if (status >= 300) process.stderr.write(`${status} ${request.method} ${pathname}\n`);
  response.writeHead(status, {
    "content-type": "application/json",
    "cache-control": "no-store",
    ...headers,
  });
  response.end(Buffer.isBuffer(body) ? body : body && JSON.stringify(body));
});

server.listen(port, HOST);
