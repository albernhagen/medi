// Entry point: /mcp, the address Claude calls (MEDI-831, ADR-0343). The API answers, also the 401 that
// tells Claude how to sign in and the 405 for GET and DELETE.
import { apiRoute } from "../../lib/api-pass-through";

export const dynamic = "force-dynamic";

const handler = apiRoute("/mcp");
export { handler as DELETE, handler as GET, handler as POST };
