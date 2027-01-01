// Entry point: /.well-known/oauth-authorization-server (MEDI-831, ADR-0343).
// Says where to approve a connection and where to get tokens. The API answers.
import { apiRoute } from "../../../lib/api-pass-through";

export const dynamic = "force-dynamic";

export const GET = apiRoute("/.well-known/oauth-authorization-server");
