import type { Block } from "@/lib/api";

/*
 * Published-post block renderer (REQUIREMENT §6.2). Block shapes are loose
 * until packages/blocks lands in step 8 (editor) — fields read defensively:
 * text/content, heading level, image url/src + caption/alt, list items,
 * table rows, button label+href, accordion/tabs items, timeline steps.
 * Raw `html` blocks are NEVER injected unsanitized: rendered as escaped
 * text until a sanitizer is added (TODO step 17 hardening).
 */

function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}
function arr(v: unknown): unknown[] {
  return Array.isArray(v) ? v : [];
}
function safeHref(v: unknown): string {
  const href = str(v);
  return /^(https?:\/\/|mailto:|\/)/.test(href) ? href : "#";
}

function BlockView({ block }: { block: Block }) {
  switch (block.type) {
    case "paragraph":
      return <p>{str(block.text) || str(block.content)}</p>;
    case "heading": {
      const level = typeof block.level === "number" ? block.level : 2;
      const text = str(block.text) || str(block.heading) || str(block.content);
      if (level <= 2) return <h2>{text}</h2>;
      if (level === 3) return <h3>{text}</h3>;
      return <h4>{text}</h4>;
    }
    case "image": {
      const src = str(block.url) || str(block.src);
      if (!src) return null;
      return (
        <figure className="post-image">
          {/* eslint-disable-next-line @next/next/no-img-element -- author media CDN URL */}
          <img
            src={src}
            alt={str(block.alt) || str(block.caption)}
            loading="lazy"
            style={{ width: "100%", borderRadius: 18 }}
          />
          {str(block.caption) ? <figcaption>{str(block.caption)}</figcaption> : null}
        </figure>
      );
    }
    case "gallery":
      return (
        <div className="block-gallery">
          {arr(block.images).map((img, i) => {
            const o = (img ?? {}) as Record<string, unknown>;
            const src = typeof img === "string" ? img : str(o.url) || str(o.src);
            if (!src) return null;
            // eslint-disable-next-line @next/next/no-img-element -- author media CDN URL
            return <img key={i} src={src} alt={str(o.alt)} loading="lazy" />;
          })}
        </div>
      );
    case "quote":
      return (
        <blockquote className="block-quote">
          {str(block.text) || str(block.quote) || str(block.content)}
          {str(block.cite) ? <footer>— {str(block.cite)}</footer> : null}
        </blockquote>
      );
    case "code":
      return (
        <pre className="block-code">
          <code>{str(block.code) || str(block.text) || str(block.content)}</code>
        </pre>
      );
    case "table": {
      const rows = arr(block.rows).map((r) => arr(r).map((c) => str(c)));
      if (rows.length === 0) return null;
      const [head, ...body] = rows;
      return (
        <table className="block-table">
          <thead>
            <tr>
              {head.map((c, i) => (
                <th key={i}>{c}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {body.map((row, i) => (
              <tr key={i}>
                {row.map((c, j) => (
                  <td key={j}>{c}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      );
    }
    case "button":
      return (
        <p>
          <a className="block-btn" href={safeHref(block.href ?? block.url)}>
            {str(block.label) || str(block.text) || "খুলুন"}
          </a>
        </p>
      );
    case "callout":
      return (
        <div className="callout-box">
          {str(block.title) ? <h3>{str(block.title)}</h3> : null}
          <p>{str(block.text) || str(block.content)}</p>
        </div>
      );
    case "warning":
      return (
        <div className="block-warning" role="note">
          {str(block.title) ? <strong>{str(block.title)} </strong> : null}
          {str(block.text) || str(block.content)}
        </div>
      );
    case "timeline":
      return (
        <div className="timeline">
          {arr(block.steps ?? block.items).map((s, i) => {
            const o = (s ?? {}) as Record<string, unknown>;
            return (
              <div className="timeline-step" key={i}>
                {str(o.title) ? <b>{str(o.title)}</b> : null}
                <span>{str(o.text) || str(o.content)}</span>
              </div>
            );
          })}
        </div>
      );
    case "accordion":
    case "tabs":
      return (
        <div>
          {arr(block.items).map((s, i) => {
            const o = (s ?? {}) as Record<string, unknown>;
            return (
              <details className="block-details" key={i} open={block.type === "tabs" && i === 0}>
                <summary>{str(o.title) || str(o.label)}</summary>
                <p>{str(o.text) || str(o.content)}</p>
              </details>
            );
          })}
        </div>
      );
    case "spoiler":
      return (
        <details className="block-details">
          <summary>{str(block.title) || "দেখতে ক্লিক করুন"}</summary>
          <p>{str(block.text) || str(block.content)}</p>
        </details>
      );
    case "divider":
      return <hr style={{ border: "none", borderTop: "1px solid var(--line)", margin: "26px 0" }} />;
    case "list": {
      const items = arr(block.items).map((i) =>
        typeof i === "string" ? i : str((i as Record<string, unknown>)?.text),
      );
      const List = block.ordered ? "ol" : "ul";
      return (
        <List>
          {items.map((item, i) => (
            <li key={i}>{item}</li>
          ))}
        </List>
      );
    }
    case "html":
      // TODO(step 17): sanitize + scope, then render. Until then escaped.
      return <pre className="block-code">{str(block.html) || str(block.text)}</pre>;
    default:
      return str(block.text) ? <p>{str(block.text)}</p> : null;
  }
}

export function Blocks({ blocks }: { blocks: Block[] | undefined }) {
  if (!blocks || blocks.length === 0) {
    return <p>এই পোস্টে এখনো লেখা যোগ হয়নি।</p>;
  }
  return (
    <>
      {blocks.map((b, i) => (
        <BlockView key={i} block={b} />
      ))}
    </>
  );
}
