import type { NextConfig } from "next";

// Security headers (step 17 hardening). CSP is enforced, not report-only:
//  - script-src needs 'unsafe-inline' for Next.js hydration inline scripts;
//    a nonce policy would require middleware + forcing every page dynamic,
//    which would kill static/ISR rendering. Revisit if that trade changes.
//  - style-src 'unsafe-inline' for React inline styles + Next font CSS;
//    fonts.googleapis.com/gstatic serve the globals.css @import.
//  - img-src https: because post image blocks may reference external URLs
//    and Google-login avatars live on googleusercontent.com; media itself
//    is on media.vabobd.top.
//  - connect-src is pinned to the API origin (env-overridable for local dev).
const apiOrigin = (() => {
  try {
    return new URL(process.env.NEXT_PUBLIC_API_BASE_URL ?? "https://api.vabobd.top").origin;
  } catch {
    return "https://api.vabobd.top";
  }
})();

const csp = [
  "default-src 'self'",
  "base-uri 'self'",
  `form-action 'self' ${apiOrigin}`,
  "frame-ancestors 'self'",
  "object-src 'none'",
  `script-src 'self' 'unsafe-inline'${process.env.NODE_ENV === "development" ? " 'unsafe-eval'" : ""}`,
  "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
  "font-src 'self' data: https://fonts.gstatic.com",
  "img-src 'self' data: blob: https:",
  "media-src 'self' blob: https:",
  `connect-src 'self' ${apiOrigin}`,
  "worker-src 'self' blob:",
  "manifest-src 'self'",
].join("; ");

const securityHeaders = [
  { key: "Content-Security-Policy", value: csp },
  { key: "X-Frame-Options", value: "SAMEORIGIN" },
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
  {
    key: "Permissions-Policy",
    value: "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
  },
];

const nextConfig: NextConfig = {
  poweredByHeader: false,
  transpilePackages: ["@vabobd/blocks"],
  async rewrites() {
    return [{ source: "/@:username", destination: "/profile/:username" }];
  },
  async headers() {
    return [{ source: "/:path*", headers: securityHeaders }];
  },
};
export default nextConfig;
