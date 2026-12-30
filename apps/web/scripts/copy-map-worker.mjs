// Copies the map library's worker script into public/, where the browser loads it from Medi's own
// origin (MEDI-516). MapLibre finds its worker beside its own file, which a bundled app doesn't
// have, so the Areas map points it at this copy. Run before `next build` and `next dev`; the copy
// is not committed, so it always matches the installed version.
import { copyFileSync, mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const worker = createRequire(import.meta.url).resolve("maplibre-gl/dist/maplibre-gl-worker.mjs");
const target = join(here, "..", "public", "maplibre-gl-worker.mjs");
mkdirSync(dirname(target), { recursive: true });
copyFileSync(worker, target);
