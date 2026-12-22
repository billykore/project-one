import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  output: "standalone",
  // Keep `next dev` from rewriting AGENTS.md; its content is maintained by hand.
  agentRules: false,
  experimental: {
    agentUpgrade: false,
  },
};

export default nextConfig;
