// Single source of truth for the post block schema (REQUIREMENT §6.2).
// Editor, published renderer, admin preview and MCP tool schemas derive
// from these types. Storage shape = block_json array in the posts table;
// backend validates `type` against the same allowlist (internal/posts).
// Raw `html` is admin/official only (§6.3) and never offered in the editor.

export const BLOCK_TYPES = [
  "paragraph", "heading", "image", "gallery", "quote", "code", "table",
  "button", "callout", "warning", "timeline", "accordion", "tabs",
  "spoiler", "divider", "list",
] as const;
export type BlockType = (typeof BLOCK_TYPES)[number];

export const ANIMATION_PRESETS = [
  "none", "fade", "slide", "zoom", "typewriter", "gradient", "bounce",
  "scroll-reveal",
] as const;
export type AnimationPreset = (typeof ANIMATION_PRESETS)[number];

export const ANIMATION_LABELS: Record<AnimationPreset, string> = {
  none: "কোনো animation নয়",
  fade: "Fade in",
  slide: "Slide up",
  zoom: "Zoom",
  typewriter: "Typewriter",
  gradient: "Gradient shine",
  bounce: "Bounce",
  "scroll-reveal": "Scroll reveal",
};

/** Colour/gradient swatches authors pick from — never raw CSS (§6.2). */
export const BLOCK_THEMES = [
  { id: "none", label: "সাধারণ", background: "transparent", color: "inherit" },
  { id: "cream", label: "Cream", background: "#f5f0e6", color: "#1b1814" },
  { id: "green", label: "সবুজ", background: "#0a3d2c", color: "#ffffff" },
  { id: "gold", label: "সোনালি", background: "linear-gradient(120deg,#b08d4c,#e3c98f)", color: "#1b1814" },
  { id: "rose", label: "গোলাপি", background: "linear-gradient(120deg,#fbe3e8,#f7f1e3)", color: "#1b1814" },
  { id: "sky", label: "আকাশি", background: "linear-gradient(120deg,#dbeafe,#f7f1e3)", color: "#1b1814" },
  { id: "dark", label: "কালো", background: "#171310", color: "#f1e6cf" },
] as const;
export type BlockTheme = (typeof BLOCK_THEMES)[number]["id"];

/** Inline rich-text segment (bold/italic/link) inside text-bearing blocks. */
export interface RichSegment {
  text: string;
  bold?: boolean;
  italic?: boolean;
  strike?: boolean;
  code?: boolean;
  href?: string;
}

/**
 * One stored block. Known fields per type (renderer reads these):
 * paragraph/quote/spoiler: text + rich? · heading: text, level, rich?
 * image: url, alt, caption, media_id · gallery: images[{url,alt,media_id}]
 * code: code, language · table: rows string[][] · button: label, href, variant
 * callout/warning: title, text, rich? · timeline: steps[{title,text}]
 * accordion/tabs: items[{title,text}] · list: items string[], ordered
 * divider: (no fields)
 * Common style: animation, align, theme, radius (px), shadow (0–3).
 */
export interface Block {
  type: string;
  animation?: AnimationPreset;
  align?: "left" | "center" | "right";
  theme?: BlockTheme;
  radius?: number;
  shadow?: number;
  [key: string]: unknown;
}

export const BLOCK_LABELS: Record<BlockType, string> = {
  paragraph: "অনুচ্ছেদ",
  heading: "শিরোনাম",
  image: "ছবি",
  gallery: "ছবির গ্যালারি",
  quote: "উদ্ধৃতি",
  code: "Code",
  table: "Table",
  button: "Button / Download",
  callout: "Callout box",
  warning: "সতর্কতা box",
  timeline: "Timeline / ধাপ",
  accordion: "Accordion",
  tabs: "Tabs",
  spoiler: "Spoiler",
  divider: "Divider",
  list: "তালিকা",
};

export function createBlock(type: BlockType): Block {
  switch (type) {
    case "heading": return { type, level: 2, text: "" };
    case "image": return { type, url: "", alt: "", caption: "" };
    case "gallery": return { type, images: [] };
    case "quote": return { type, text: "", cite: "" };
    case "code": return { type, code: "", language: "" };
    case "table": return { type, rows: [["", ""], ["", ""]] };
    case "button": return { type, label: "", href: "", variant: "primary" };
    case "callout": return { type, title: "", text: "" };
    case "warning": return { type, title: "সতর্কতা:", text: "" };
    case "timeline": return { type, steps: [{ title: "", text: "" }] };
    case "accordion":
    case "tabs": return { type, items: [{ title: "", text: "" }] };
    case "spoiler": return { type, title: "দেখতে ক্লিক করুন", text: "" };
    case "list": return { type, items: [""], ordered: false };
    case "divider": return { type };
    default: return { type, text: "" };
  }
}

const STYLE_KEYS = ["animation", "align", "theme", "radius", "shadow"] as const;

/** Editor blocks carry a local `_id`; storage must not. Also drops empty
 * style values and unknown types so block_json always passes the backend
 * allowlist. */
export function serializeBlocks(blocks: Block[]): Block[] {
  return blocks
    .filter((b) => (BLOCK_TYPES as readonly string[]).includes(b.type))
    .map((b) => {
      const out: Block = { type: b.type };
      for (const [k, v] of Object.entries(b)) {
        if (k === "type" || k === "_id" || v === undefined || v === "") continue;
        if ((STYLE_KEYS as readonly string[]).includes(k)) {
          if (k === "animation" && v === "none") continue;
          if (k === "theme" && v === "none") continue;
          if (k === "align" && v === "left") continue;
          if ((k === "radius" || k === "shadow") && v === 0) continue;
        }
        out[k] = v;
      }
      return out;
    });
}

export function isValidBlockJson(blocks: unknown): blocks is Block[] {
  return (
    Array.isArray(blocks) &&
    blocks.every(
      (b) =>
        b !== null &&
        typeof b === "object" &&
        (BLOCK_TYPES as readonly string[]).includes((b as Block).type),
    )
  );
}

/** Parse the tags input: comma separated, trimmed, deduped, max 10.
 * Backend requires English letters/digits in tags (URL slug). */
export function parseTags(input: string): { tags: string[]; error?: string } {
  const tags: string[] = [];
  const seen = new Set<string>();
  for (const raw of input.split(",")) {
    const tag = raw.trim();
    if (!tag) continue;
    if (!/[a-z0-9]/i.test(tag)) {
      return { tags, error: `Tag "${tag}"-এ English অক্ষর বা সংখ্যা থাকতে হবে।` };
    }
    const key = tag.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    tags.push(tag);
  }
  if (tags.length > 10) {
    return { tags: tags.slice(0, 10), error: "সর্বোচ্চ ১০টা tag দেওয়া যাবে।" };
  }
  return { tags };
}
