// Entry point: /app-icons/icon-192.png, named in app/manifest.ts (ADR-0212).
import { appIcon } from "../../brand/app-icon";

export const dynamic = "force-static";

export const GET = () => appIcon(192, "rounded");
