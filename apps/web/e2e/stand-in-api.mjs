// The browser tests' stand-in for the Go API: `node e2e/stand-in-api.mjs <port>`, started by
// playwright.config.ts. It listens on this machine only, reads files in this repo and calls nothing.
import { createServer } from "node:http";
import process from "node:process";
import { URL } from "node:url";
import { answerFor } from "./answers.mjs";

const HOST = "127.0.0.1";
const port = Number(process.argv[2]);

/** Alert choices saved through PUT, by token and then area id, so one test's saves aren't another's. */
const saved = new Map();

async function saveAlerts(request, token, id) {
  let text = "";
  for await (const chunk of request) text += chunk;
  const { choices } = JSON.parse(text);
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
  if (request.method !== "GET") {
    return { status: 405, body: { error: "GET only", code: "get_only" } };
  }
  const found = answerFor({ path, query, token });
  return path === "/areas/alert-choices" ? withSaved(found, token) : found;
}

const server = createServer(async (request, response) => {
  const { pathname, searchParams } = new URL(request.url, `http://${HOST}`);
  const token = /^Bearer (.+)$/.exec(request.headers.authorization ?? "")?.[1];
  const { status, body } = await answer(request, pathname, searchParams, token);
  // A page asked for something with no fixture: its section would show as failed in the screenshot.
  if (status !== 200) process.stderr.write(`${status} ${request.method} ${pathname}\n`);
  response.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
  response.end(JSON.stringify(body));
});

server.listen(port, HOST);
