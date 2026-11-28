import type { NextConfig } from "next";

// The Go backend. The browser talks only to Next.js; /api/* is proxied there.
const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

const nextConfig: NextConfig = {
  cacheComponents: true,
  partialPrefetching: true,
  compress: false, // keep streamed chat responses unbuffered
  async rewrites() {
    return [{ source: "/api/:path*", destination: `${BACKEND_URL}/api/:path*` }];
  },
};

export default nextConfig;
