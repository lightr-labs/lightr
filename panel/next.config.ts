import fs from "node:fs";
import path from "node:path";
import type { NextConfig } from "next";

function readPanelVersion(): string {
  try {
    const versionFile = path.join(process.cwd(), "VERSION");
    const raw = fs.readFileSync(versionFile, "utf8").trim();
    if (raw.length > 0) return raw;
  } catch {
    // Fallback when VERSION is unavailable in isolated builds.
  }
  return process.env.NEXT_PUBLIC_PANEL_VERSION?.trim() || "0.0.0-dev";
}

const nextConfig: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  reactStrictMode: true,
  devIndicators: false,
  agentRules: false,
  experimental: {
    agentUpgrade: false,
  },
  env: {
    NEXT_PUBLIC_PANEL_VERSION: readPanelVersion(),
  },
  images: {
    remotePatterns: [
      {
        protocol: "https",
        hostname: "lightr.intenthost.com",
        pathname: "/brand/**",
      },
    ],
  },
  async headers() {
    return [
      {
        source: "/((?!api/preview(?:/|$)).*)",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
        ],
      },
      {
        source: "/api/preview/:path*",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "SAMEORIGIN" },
          { key: "Content-Security-Policy", value: "frame-ancestors 'self'" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
        ],
      },
    ];
  },
};

export default nextConfig;
