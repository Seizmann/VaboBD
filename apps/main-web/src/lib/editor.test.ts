import { describe, expect, it, vi } from "vitest";
import {
  BLOCK_TYPES,
  createBlock,
  isValidBlockJson,
  parseTags,
  serializeBlocks,
} from "@vabobd/blocks";
import { createDebouncer, docToSegments, segmentsToHtml } from "./editor";

describe("block serialization (editor -> block_json)", () => {
  it("every editor block type passes the backend allowlist shape", () => {
    const blocks = BLOCK_TYPES.map((t) => ({ ...createBlock(t), _id: "x" }));
    const out = serializeBlocks(blocks);
    expect(out).toHaveLength(BLOCK_TYPES.length);
    expect(isValidBlockJson(out)).toBe(true);
    expect(out.every((b) => !("_id" in b))).toBe(true);
    expect(out.some((b) => b.type === "html")).toBe(false);
  });

  it("drops unknown types and default style values, keeps real style", () => {
    const out = serializeBlocks([
      { type: "html", html: "<b>x</b>" },
      { type: "paragraph", text: "হাই", animation: "none", theme: "none", align: "left", radius: 0, shadow: 0 },
      { type: "callout", title: "টিপস", text: "মনে রাখুন", animation: "fade", theme: "gold", align: "center", radius: 16, shadow: 2 },
    ]);
    expect(out).toHaveLength(2);
    expect(out[0]).toEqual({ type: "paragraph", text: "হাই" });
    expect(out[1]).toMatchObject({ animation: "fade", theme: "gold", align: "center", radius: 16, shadow: 2 });
  });
});

describe("rich text conversion", () => {
  it("tiptap doc -> segments + plain text", () => {
    const doc = {
      type: "doc",
      content: [{
        type: "paragraph",
        content: [
          { type: "text", text: "সাধারণ " },
          { type: "text", text: "মোটা", marks: [{ type: "bold" }] },
          { type: "text", text: " লিংক", marks: [{ type: "link", attrs: { href: "https://example.com" } }] },
        ],
      }],
    };
    const { rich, text } = docToSegments(doc);
    expect(text).toBe("সাধারণ মোটা লিংক");
    expect(rich[1]).toEqual({ text: "মোটা", bold: true });
    expect(rich[2].href).toBe("https://example.com");
  });

  it("plain text stores no rich array; html seeding escapes", () => {
    const doc = { type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "শুধু লেখা" }] }] };
    expect(docToSegments(doc).rich).toEqual([]);
    expect(segmentsToHtml(undefined, "<script>")).toContain("&lt;script&gt;");
    expect(segmentsToHtml([{ text: "x", href: "javascript:alert(1)" }], "")).not.toContain("javascript:");
  });
});

describe("parseTags", () => {
  it("trims, dedupes, caps", () => {
    expect(parseTags("bkash, Tips, bkash, , nagad").tags).toEqual(["bkash", "Tips", "nagad"]);
    expect(parseTags("বিকাশ").error).toBeTruthy();
    expect(parseTags(Array.from({ length: 12 }, (_, i) => `t${i}`).join(",")).tags).toHaveLength(10);
  });
});

describe("autosave debouncer", () => {
  it("fires once after delay, flush runs immediately", () => {
    vi.useFakeTimers();
    const fn = vi.fn();
    const d = createDebouncer(5000, fn);
    d.schedule(); d.schedule(); d.schedule();
    vi.advanceTimersByTime(4999);
    expect(fn).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(fn).toHaveBeenCalledTimes(1);
    d.schedule();
    d.flush();
    expect(fn).toHaveBeenCalledTimes(2);
    d.schedule();
    d.cancel();
    vi.advanceTimersByTime(10000);
    expect(fn).toHaveBeenCalledTimes(2);
    vi.useRealTimers();
  });
});
