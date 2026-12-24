// Pure helpers for the single-post page: external-link detection for
// the leaving-site popup, table of contents, reading time, share URLs.

import type { Block } from "@vabobd/blocks";

/**
 * True when href leaves this site: an http(s) URL whose host is not
 * the current host or a vabobd.top subdomain. Relative links, anchors,
 * mailto:/tel: and same-site links are never external.
 */
export function isExternalUrl(href: string, currentHost: string): boolean {
  let url: URL;
  try {
    url = new URL(href, `https://${currentHost}`);
  } catch {
    return false;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return false;
  const host = url.hostname.toLowerCase();
  const current = currentHost.toLowerCase();
  if (host === current) return false;
  if (host === "vabobd.top" || host.endsWith(".vabobd.top")) return false;
  return true;
}

export function externalHost(href: string): string {
  try {
    return new URL(href).hostname;
  } catch {
    return href;
  }
}

/** Anchor id for a heading block, by its index in block_json. */
export function headingId(blockIndex: number): string {
  return `section-${blockIndex + 1}`;
}

export interface TocItem {
  id: string;
  text: string;
  level: number;
}

export function extractToc(blocks: Block[] | undefined): TocItem[] {
  if (!blocks) return [];
  const items: TocItem[] = [];
  blocks.forEach((b, i) => {
    if (b.type !== "heading") return;
    const text = typeof b.text === "string" ? b.text.trim() : "";
    if (!text) return;
    items.push({ id: headingId(i), text, level: typeof b.level === "number" ? b.level : 2 });
  });
  return items;
}

function blockText(b: Block): string {
  const parts: string[] = [];
  for (const key of ["text", "content", "title", "caption", "label"] as const) {
    const v = b[key];
    if (typeof v === "string") parts.push(v);
  }
  if (Array.isArray(b.items)) {
    for (const item of b.items) {
      if (typeof item === "string") parts.push(item);
      else if (item && typeof item === "object") {
        const o = item as Record<string, unknown>;
        for (const key of ["title", "text", "content", "label"]) {
          if (typeof o[key] === "string") parts.push(o[key] as string);
        }
      }
    }
  }
  if (Array.isArray(b.rows)) {
    for (const row of b.rows) {
      if (Array.isArray(row)) parts.push(row.filter((c) => typeof c === "string").join(" "));
    }
  }
  return parts.join(" ");
}

/** Word count across all text-bearing blocks. */
export function countWords(blocks: Block[] | undefined): number {
  if (!blocks) return 0;
  return blocks
    .map(blockText)
    .join(" ")
    .split(/\s+/)
    .filter(Boolean).length;
}

/** Reading time in minutes (Bangla prose, ~180 words/minute). */
export function readingTimeMinutes(blocks: Block[] | undefined): number {
  return Math.max(1, Math.round(countWords(blocks) / 180));
}

export interface ShareTarget {
  id: string;
  label: string;
  href: string;
}

export function shareTargets(url: string, title: string): ShareTarget[] {
  const u = encodeURIComponent(url);
  const t = encodeURIComponent(title);
  return [
    { id: "facebook", label: "Facebook", href: `https://www.facebook.com/sharer/sharer.php?u=${u}` },
    { id: "whatsapp", label: "WhatsApp", href: `https://wa.me/?text=${t}%20${u}` },
    { id: "telegram", label: "Telegram", href: `https://t.me/share/url?url=${u}&text=${t}` },
    { id: "x", label: "X", href: `https://twitter.com/intent/tweet?url=${u}&text=${t}` },
  ];
}
