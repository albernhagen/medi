import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // `next dev` would otherwise write apps/web/AGENTS.md. The repo's own AGENTS.md holds the
  // agent rules, so a generated second copy would only conflict with it.
  agentRules: false,
  experimental: { agentUpgrade: false },
};

export default nextConfig;
