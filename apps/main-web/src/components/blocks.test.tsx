import { describe, expect, it } from "vitest";
import { renderToString } from "react-dom/server";
import { Blocks } from "./blocks";

describe("Blocks renderer", () => {
  it("renders paragraph, heading, list, callout", () => {
    const html = renderToString(
      <Blocks
        blocks={[
          { type: "heading", level: 2, text: "শিরোনাম" },
          { type: "paragraph", text: "লেখা" },
          { type: "list", items: ["এক", "দুই"] },
          { type: "callout", title: "টিপস", text: "মনে রাখুন" },
        ]}
      />,
    );
    expect(html).toContain('<h2 id="section-1">শিরোনাম</h2>');
    expect(html).toContain("<p>লেখা</p>");
    expect(html).toContain("<li>এক</li>");
    expect(html).toContain("মনে রাখুন");
  });

  it("escapes raw html blocks, never injects", () => {
    const html = renderToString(
      <Blocks blocks={[{ type: "html", html: "<script>alert(1)</script>" }]} />,
    );
    expect(html).not.toContain("<script>alert(1)</script>");
    expect(html).toContain("&lt;script&gt;");
  });

  it("rejects javascript: button hrefs", () => {
    const html = renderToString(
      <Blocks blocks={[{ type: "button", label: "ক্লিক", href: "javascript:alert(1)" }]} />,
    );
    expect(html).not.toContain("javascript:");
    expect(html).toContain('href="#"');
  });

  it("renders rich segments, animation and theme safely", () => {
    const html = renderToString(
      <Blocks
        blocks={[
          {
            type: "paragraph",
            text: "মোটা লিংক",
            rich: [
              { text: "মোটা", bold: true },
              { text: " লিংক", href: "javascript:alert(1)" },
            ],
            animation: "fade",
            theme: "gold",
            align: "center",
          },
        ]}
      />,
    );
    expect(html).toContain("<strong>মোটা</strong>");
    expect(html).not.toContain("javascript:");
    expect(html).toContain("anim-fade");
    expect(html).toContain("linear-gradient");
  });

  it("renders table and empty state", () => {
    const html = renderToString(
      <Blocks blocks={[{ type: "table", rows: [["নাম", "দাম"], ["ক", "১০"]] }]} />,
    );
    expect(html).toContain("<th>নাম</th>");
    expect(html).toContain("<td>১০</td>");
    expect(renderToString(<Blocks blocks={[]} />)).toContain("এখনো লেখা যোগ হয়নি");
  });
});
