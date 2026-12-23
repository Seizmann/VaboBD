import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  transpilePackages: ["@vabobd/blocks"],
  async rewrites() {
    return [{ source: "/@:username", destination: "/profile/:username" }];
  },
};
export default nextConfig;
