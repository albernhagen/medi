// Entry point helper for the consent page and its action: the API client for the session's user.
import { createOAuthClient, type OAuthClient } from "../../lib/oauth-client";

export const oauthApi = (token: string): OAuthClient =>
  createOAuthClient({
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    token,
    fetch: (url, init) => fetch(url, init),
    log: (message) => console.error(`[connect] ${message}`),
  });
