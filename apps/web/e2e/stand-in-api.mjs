// The browser tests' stand-in for the Go API: `node e2e/stand-in-api.mjs <port>`, started by
// playwright.config.ts. It listens on this machine only, reads files in this repo and calls nothing.
import { createServer } from "node:http";
import process from "node:process";
import { URL } from "node:url";
import { answerFor } from "./answers.mjs";

const HOST = "127.0.0.1";
const port = Number(process.argv[2]);

const server = createServer((request, response) => {
  const { pathname, searchParams } = new URL(request.url, `http://${HOST}`);
  const token = /^Bearer (.+)$/.exec(request.headers.authorization ?? "")?.[1];
  const { status, body } =
    request.method === "GET"
      ? answerFor({ path: pathname, query: searchParams, token })
      : { status: 405, body: { error: "GET only", code: "get_only" } };
  // A page asked for something with no fixture: its section would show as failed in the screenshot.
  if (status !== 200) process.stderr.write(`${status} ${request.method} ${pathname}\n`);
  response.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
  response.end(JSON.stringify(body));
});

server.listen(port, HOST);
