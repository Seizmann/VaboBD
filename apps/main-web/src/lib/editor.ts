// Pure editor helpers (unit-tested): rich-text conversion between Tiptap
// documents and stored RichSegments, and the autosave debouncer.
import type { RichSegment } from "@vabobd/blocks";

export function escapeHtml(s: string): string {
  return s
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

/** Stored segments (or plain text) -> HTML to seed a Tiptap instance. */
export function segmentsToHtml(rich: RichSegment[] | undefined, text: string): string {
  if (!rich || rich.length === 0) {
    return text ? `<p>${escapeHtml(text).replaceAll("\n", "<br>")}</p>` : "<p></p>";
  }
  const inner = rich
    .map((seg) => {
      let html = escapeHtml(seg.text).replaceAll("\n", "<br>");
      if (seg.code) html = `<code>${html}</code>`;
      if (seg.strike) html = `<s>${html}</s>`;
      if (seg.italic) html = `<em>${html}</em>`;
      if (seg.bold) html = `<strong>${html}</strong>`;
      if (seg.href && /^(https?:\/\/|mailto:|\/)/.test(seg.href)) {
        html = `<a href="${escapeHtml(seg.href)}">${html}</a>`;
      }
      return html;
    })
    .join("");
  return `<p>${inner}</p>`;
}

interface TiptapNode {
  type: string;
  text?: string;
  marks?: { type: string; attrs?: Record<string, unknown> }[];
  content?: TiptapNode[];
}

/** Tiptap document JSON -> stored segments + plain text fallback. */
export function docToSegments(doc: unknown): { rich: RichSegment[]; text: string } {
  const rich: RichSegment[] = [];
  const walk = (node: TiptapNode) => {
    if (node.type === "text" && node.text) {
      const seg: RichSegment = { text: node.text };
      for (const mark of node.marks ?? []) {
        if (mark.type === "bold") seg.bold = true;
        if (mark.type === "italic") seg.italic = true;
        if (mark.type === "strike") seg.strike = true;
        if (mark.type === "code") seg.code = true;
        if (mark.type === "link" && typeof mark.attrs?.href === "string") {
          seg.href = mark.attrs.href;
        }
      }
      rich.push(seg);
      return;
    }
    if (node.type === "hardBreak") {
      rich.push({ text: "\n" });
      return;
    }
    const isBlock = node.type === "paragraph" || node.type === "heading";
    node.content?.forEach(walk);
    if (isBlock && rich.length > 0 && !rich[rich.length - 1].text.endsWith("\n")) {
      rich.push({ text: "\n" });
    }
  };
  if (doc && typeof doc === "object") walk(doc as TiptapNode);
  while (rich.length > 0 && rich[rich.length - 1].text === "\n") rich.pop();
  const text = rich.map((s) => s.text).join("").trim();
  // Plain unmarked text needs no rich array in storage.
  const hasMarks = rich.some((s) => s.bold || s.italic || s.strike || s.code || s.href);
  return { rich: hasMarks ? rich : [], text };
}

/** Debounce with flush/cancel — autosave fires ~5s after the last change. */
export function createDebouncer(delayMs: number, fn: () => void) {
  let timer: ReturnType<typeof setTimeout> | null = null;
  return {
    schedule() {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        fn();
      }, delayMs);
    },
    flush() {
      if (timer) {
        clearTimeout(timer);
        timer = null;
        fn();
      }
    },
    cancel() {
      if (timer) clearTimeout(timer);
      timer = null;
    },
    get pending() {
      return timer !== null;
    },
  };
}
