// The browser tests' stand-in for the Go API: `node e2e/stand-in-api.mjs <port>`, started by
// playwright.config.ts. It listens on this machine only, reads files in this repo and calls nothing.
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import process from "node:process";
import { setTimeout as wait } from "node:timers/promises";
import { URL } from "node:url";
import { answerFor } from "./answers.mjs";

const HOST = "127.0.0.1";
const port = Number(process.argv[2]);

/** Alert choices saved through PUT, by token and then area id, so one test's saves aren't another's. */
const saved = new Map();

/** This token gets the avalanche forecast late, so a test sees the page before the rating. */
const SLOW_DANGER = { token: "slow-danger", ms: 2_500 };

/** Devices signed up for notifications, by token. None is ever sent one. */
const devices = new Map();

async function readJson(request) {
  let text = "";
  for await (const chunk of request) text += chunk;
  return JSON.parse(text);
}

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

async function answer(request, path, query, token) {
  const [, id] = /^\/areas\/([^/]+)\/alert-choices$/.exec(path) ?? [];
  if (request.method === "PUT" && id && token) return saveAlerts(request, token, id);
  if (path.startsWith("/push/devices") && token) return answerDevices(request, path, token);
  if (request.method !== "GET") {
    return { status: 405, body: { error: "GET only", code: "get_only" } };
  }
  if (token === SLOW_DANGER.token && path === "/avalanche/forecast") await wait(SLOW_DANGER.ms);
  const found = answerFor({ path, query, token });
  return path === "/areas/alert-choices" ? withSaved(found, token) : found;
}

const server = createServer(async (request, response) => {
  const { pathname, searchParams } = new URL(request.url, `http://${HOST}`);
  const token = /^Bearer (.+)$/.exec(request.headers.authorization ?? "")?.[1];
  const { status, body } = await answer(request, pathname, searchParams, token);
  // A page asked for something with no fixture: its section would show as failed in the screenshot.
  if (status >= 300) process.stderr.write(`${status} ${request.method} ${pathname}\n`);
  response.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
  response.end(body && JSON.stringify(body));
});

server.listen(port, HOST);
