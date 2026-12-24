import path from "node:path";
import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // `next dev` would otherwise write apps/web/AGENTS.md. The repo's own AGENTS.md holds the
  // agent rules, so a generated second copy would only conflict with it.
  agentRules: false,
  experimental: { agentUpgrade: false },
  // The container image (apps/web/Dockerfile) runs the self-contained server from
  // .next/standalone instead of the whole node_modules tree.
  output: "standalone",
  // Trace files from the pnpm workspace root, where the lockfile and hoisted packages live.
  // The standalone server then lands at .next/standalone/apps/web/server.js.
  outputFileTracingRoot: path.join(import.meta.dirname, "../.."),
};

export default nextConfig;
