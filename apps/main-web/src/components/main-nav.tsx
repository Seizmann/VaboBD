"use client";

// Pill nav with real active state (the server header used to mark
// "হোম" active on every page).

import Link from "next/link";
import { usePathname } from "next/navigation";

const LINKS = [
  { href: "/", label: "হোম" },
  { href: "/categories", label: "ক্যাটাগরি" },
  { href: "/search", label: "খুঁজুন" },
  { href: "/write", label: "লিখুন", write: true },
] as const;

export function MainNav() {
  const pathname = usePathname();
  return (
    <nav className="main-nav" aria-label="প্রধান">
      {LINKS.map((link) => {
        const active =
          link.href === "/"
            ? pathname === "/"
            : pathname === link.href || pathname.startsWith(`${link.href}/`);
        return (
          <Link
            key={link.href}
            href={link.href}
            aria-current={active ? "page" : undefined}
            className={`nav-link${active ? " active" : ""}${"write" in link && link.write ? " nav-write" : ""}`}
          >
            {link.label}
          </Link>
        );
      })}
    </nav>
  );
}
