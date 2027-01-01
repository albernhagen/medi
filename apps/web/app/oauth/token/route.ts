// Entry point: POST /oauth/token, where Claude trades a code or a refresh token (MEDI-831, ADR-0343). The
// API answers.
import { apiRoute } from "../../../lib/api-pass-through";

export const dynamic = "force-dynamic";

export const POST = apiRoute("/oauth/token");
