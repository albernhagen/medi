// Entry point: /.well-known/oauth-protected-resource (MEDI-831, ADR-0343).
// Says what a token for /mcp opens and who gives it out. The API answers.
import { apiRoute } from "../../../lib/api-pass-through";

export const dynamic = "force-dynamic";

export const GET = apiRoute("/.well-known/oauth-protected-resource");
