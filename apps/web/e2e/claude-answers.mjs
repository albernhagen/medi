// The stand-in API's answers to Claude and to the consent page (MEDI-831), in the shapes of the real one's
// apps/api/cmd/api/oauth.go and mcp.go. Its codes and tokens are made up and open nothing.
import { URL, URLSearchParams } from "node:url";

/** Claude's redirect addresses: its website, and an app on this computer at any port. */
const REDIRECTS = [
  /^https:\/\/claude\.ai\/api\/mcp\/auth_callback$/,
  /^http:\/\/(localhost|127\.0\.0\.1)(:\d+)?\/callback$/,
];

const refused = (status, code, error) => ({ status, body: { error, code } });

function checkRequest({ client_id: client, redirect_uri: redirect, resource }) {
  if (client !== "https://claude.ai/oauth/mcp-oauth-client-metadata") {
    return refused(400, "invalid_client", "client_id must be an https address on claude.ai");
  }
  if (!REDIRECTS.some((listed) => listed.test(redirect))) {
    return refused(400, "invalid_request", "redirect_uri is not one the client's document lists");
  }
  if (!resource?.endsWith("/mcp"))
    return refused(400, "invalid_target", "resource is another site");
  return { status: 200, body: { clientName: "Claude", redirectHost: new URL(redirect).host } };
}

/** The answer to one of Claude's or the consent page's calls, or undefined for any other path. */
export function claudeAnswerFor({ method, path, query, token, cookie, body }) {
  if (path === "/oauth/request" && token) return checkRequest(Object.fromEntries(query));
  if (path === "/oauth/approve" && token) {
    const request = JSON.parse(body);
    const checked = checkRequest(request);
    if (checked.status !== 200) return checked;
    const answer = new URLSearchParams({
      code: "made-up-code",
      iss: new URL(request.resource).origin,
    });
    if (request.state) answer.set("state", request.state);
    return { status: 200, body: { redirectTo: `${request.redirect_uri}?${answer}` } };
  }
  if (path !== "/mcp") return undefined;
  // The web server never passes a cookie on.
  if (cookie) return refused(500, "cookie", "a cookie reached the API");
  if (!token) {
    const metadata = "http://127.0.0.1:3100/.well-known/oauth-protected-resource";
    return {
      ...refused(401, "unauthenticated", "connect to Medi first"),
      headers: { "www-authenticate": `Bearer resource_metadata="${metadata}"` },
    };
  }
  return method === "POST"
    ? { status: 200, body: { jsonrpc: "2.0", id: 1, result: {} } }
    : refused(405, "method", "POST only");
}
