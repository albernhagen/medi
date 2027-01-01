// Entry point: /.well-known/oauth-protected-resource/mcp (MEDI-831, ADR-0343).
// The same answer as the address without /mcp: clients look in both places. The API answers.
import { apiRoute } from "../../../../lib/api-pass-through";

export const dynamic = "force-dynamic";

export const GET = apiRoute("/.well-known/oauth-protected-resource/mcp");
