import type { CSSProperties, ReactNode } from "react";
import { BLOCK_THEMES, type Block, type RichSegment } from "@vabobd/blocks";

/*
 * Published-post block renderer (REQUIREMENT §6.2) — same component the
 * editor live-preview uses, so preview == published. Schema lives in
 * packages/blocks; fields still read defensively for older/AI posts.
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

/** Rich segments -> safe React nodes (never raw HTML). */
function Rich({ block }: { block: Block }) {
  const rich = arr(block.rich) as RichSegment[];
  if (rich.length === 0) return <>{str(block.text) || str(block.content)}</>;
  return (
    <>
      {rich.map((seg, i) => {
        let node: ReactNode = seg.text ?? "";
        if (seg.code) node = <code key={i}>{node}</code>;
        if (seg.strike) node = <s key={i}>{node}</s>;
        if (seg.italic) node = <em key={i}>{node}</em>;
        if (seg.bold) node = <strong key={i}>{node}</strong>;
        if (seg.href) {
          node = (
            <a key={i} href={safeHref(seg.href)} rel="noopener noreferrer">
              {node}
            </a>
          );
        }
        return <span key={i}>{node}</span>;
      })}
    </>
  );
}

const SHADOWS = ["none", "0 2px 14px rgba(60,45,20,.12)", "0 8px 28px rgba(60,45,20,.18)", "0 16px 44px rgba(60,45,20,.26)"];

// Blocks with their own surface (button pill, divider line, code panel,
// media) must not get the theme panel wrapper: it turned a button into a
// full-width coloured slab and a divider into an empty gold box, and the
// inner surface then hid the theme-coloured text (white on white).
const SELF_SURFACED = new Set(["button", "divider", "code", "html", "image", "gallery"]);
// Gradient-text animation only works on bare text; on a themed panel or a
// block with its own background it makes the text transparent/invisible.
const GRADIENT_TEXT = new Set(["paragraph", "heading"]);

/** Animation preset + theme/align/radius/shadow wrapper (editor pickers). */
function blockStyle(block: Block): { className: string; style: CSSProperties } {
  const theme = BLOCK_THEMES.find((t) => t.id === block.theme);
  const themed = Boolean(theme && theme.id !== "none" && !SELF_SURFACED.has(block.type));
  const animation =
    block.animation && block.animation !== "none" &&
    !(block.animation === "gradient" && (themed || !GRADIENT_TEXT.has(block.type)))
      ? `anim-${block.animation}`
      : "";
  return {
    className: [animation, themed ? "block-themed" : ""].filter(Boolean).join(" "),
    style: {
      textAlign: block.align,
      ...(themed && theme
        ? { background: theme.background, color: theme.color, padding: "18px 20px", borderRadius: block.radius ?? 18, margin: "22px 0" }
        : block.radius
          ? { borderRadius: block.radius }
          : {}),
      ...(block.shadow ? { boxShadow: SHADOWS[Math.min(3, block.shadow)] } : {}),
    },
  };
}

function BlockView({ block, index }: { block: Block; index: number }) {
  switch (block.type) {
    case "paragraph":
      return <p><Rich block={block} /></p>;
    case "heading": {
      const level = typeof block.level === "number" ? block.level : 2;
      const id = `section-${index + 1}`;
      if (level <= 2) return <h2 id={id}><Rich block={block} /></h2>;
      if (level === 3) return <h3 id={id}><Rich block={block} /></h3>;
      return <h4 id={id}><Rich block={block} /></h4>;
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
          <Rich block={block} />
          {str(block.cite) ? <footer>— {str(block.cite)}</footer> : null}
        </blockquote>
      );
    case "code":
      return (
        <pre className="block-code" data-language={str(block.language) || undefined}>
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
          <a
            className={`block-btn${block.variant === "gold" ? " block-btn-gold" : block.variant === "outline" ? " block-btn-outline" : ""}`}
            href={safeHref(block.href ?? block.url)}
            rel="noopener noreferrer"
          >
            {str(block.label) || str(block.text) || "খুলুন"}
          </a>
        </p>
      );
    case "callout":
      return (
        <div className="callout-box">
          {str(block.title) ? <h3>{str(block.title)}</h3> : null}
          <p><Rich block={block} /></p>
        </div>
      );
    case "warning":
      return (
        <div className="block-warning" role="note">
          {str(block.title) ? <strong>{str(block.title)} </strong> : null}
          <Rich block={block} />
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
      {blocks.map((b, i) => {
        const { className, style } = blockStyle(b);
        return (
          <div key={i} className={className || undefined} style={style}>
            <BlockView block={b} index={i} />
          </div>
        );
      })}
    </>
  );
}
