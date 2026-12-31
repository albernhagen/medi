// Entry point: /app-icons/maskable-512.png, named in app/manifest.ts (ADR-0212).
import { appIcon } from "../../brand/app-icon";

export const dynamic = "force-static";

export const GET = () => appIcon(512, "maskable");
