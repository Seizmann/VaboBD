"use client";

// Per-block editing fields + style pickers (animation/theme/radius/shadow).
// Structured blocks use labelled inputs; text blocks use Tiptap (RichTextField).
import { useState } from "react";
import {
  ANIMATION_LABELS,
  ANIMATION_PRESETS,
  BLOCK_THEMES,
  type Block,
  type RichSegment,
} from "@vabobd/blocks";
import { ApiError, uploadMedia } from "@/lib/api";
import { RichTextField } from "./rich-text";

export type EditorBlock = Block & { _id: string };

const str = (v: unknown) => (typeof v === "string" ? v : "");
const arr = (v: unknown) => (Array.isArray(v) ? v : []);

function Text({
  label, value, onChange, placeholder,
}: {
  label: string; value: string; placeholder?: string;
  onChange: (v: string) => void;
}) {
  return (
    <label className="ed-field">
      <span>{label}</span>
      <input value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} />
    </label>
  );
}

function Area({
  label, value, onChange, placeholder, rows = 3,
}: {
  label: string; value: string; placeholder?: string; rows?: number;
  onChange: (v: string) => void;
}) {
  return (
    <label className="ed-field">
      <span>{label}</span>
      <textarea rows={rows} value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} />
    </label>
  );
}

export function ImageUpload({
  purpose, url, onUploaded,
}: {
  purpose: "inline" | "featured";
  url: string;
  onUploaded: (media: { id: string; url: string }) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <div className="ed-upload">
      {url ? (
        // eslint-disable-next-line @next/next/no-img-element -- media CDN preview
        <img src={url} alt="" className="ed-upload-preview" />
      ) : null}
      <label className="ed-upload-btn">
        {busy ? "আপলোড হচ্ছে…" : url ? "ছবি বদলান" : "ছবি আপলোড করুন"}
        <input
          type="file"
          accept="image/jpeg,image/png,image/webp,image/gif"
          hidden
          disabled={busy}
          onChange={async (e) => {
            const file = e.target.files?.[0];
            e.target.value = "";
            if (!file) return;
            setBusy(true);
            setError("");
            try {
              const media = await uploadMedia(file, purpose);
              onUploaded({ id: media.id, url: media.url });
            } catch (err) {
              setError(err instanceof ApiError ? err.message : "আপলোড ব্যর্থ হয়েছে।");
            } finally {
              setBusy(false);
            }
          }}
        />
      </label>
      {error ? <p className="ed-error" role="alert">{error}</p> : null}
    </div>
  );
}

/** Title+text item list editor (timeline / accordion / tabs). */
function ItemsEditor({
  items, onChange, titleLabel,
}: {
  items: { title: string; text: string }[];
  titleLabel: string;
  onChange: (items: { title: string; text: string }[]) => void;
}) {
  const set = (i: number, patch: Partial<{ title: string; text: string }>) =>
    onChange(items.map((it, j) => (j === i ? { ...it, ...patch } : it)));
  return (
    <div className="ed-items">
      {items.map((item, i) => (
        <div className="ed-item" key={i}>
          <Text label={`${titleLabel} ${i + 1}`} value={item.title} onChange={(v) => set(i, { title: v })} />
          <Area label="বিবরণ" value={item.text} onChange={(v) => set(i, { text: v })} />
          <button type="button" className="ed-mini" onClick={() => onChange(items.filter((_, j) => j !== i))}>
            মুছুন
          </button>
        </div>
      ))}
      <button type="button" className="ed-mini" onClick={() => onChange([...items, { title: "", text: "" }])}>
        + আরেকটা যোগ করুন
      </button>
    </div>
  );
}

export function BlockFields({
  block, onChange,
}: {
  block: EditorBlock;
  onChange: (patch: Partial<Block>) => void;
}) {
  const rich = arr(block.rich) as RichSegment[];
  const richChange = (v: { rich: RichSegment[]; text: string }) =>
    onChange({ text: v.text, rich: v.rich.length ? v.rich : undefined });

  switch (block.type) {
    case "paragraph":
      return <RichTextField rich={rich} text={str(block.text)} placeholder="এখানে লিখুন…" onChange={richChange} />;
    case "heading":
      return (
        <>
          <label className="ed-field">
            <span>আকার</span>
            <select value={Number(block.level ?? 2)} onChange={(e) => onChange({ level: Number(e.target.value) })}>
              <option value={2}>বড় শিরোনাম</option>
              <option value={3}>মাঝারি শিরোনাম</option>
              <option value={4}>ছোট শিরোনাম</option>
            </select>
          </label>
          <RichTextField rich={rich} text={str(block.text)} placeholder="শিরোনাম লিখুন…" className="rich-heading" onChange={richChange} />
        </>
      );
    case "image":
      return (
        <>
          <ImageUpload purpose="inline" url={str(block.url)} onUploaded={(m) => onChange({ url: m.url, media_id: m.id })} />
          <Text label="Alt text (ছবির বর্ণনা)" value={str(block.alt)} onChange={(v) => onChange({ alt: v })} />
          <Text label="Caption" value={str(block.caption)} onChange={(v) => onChange({ caption: v })} />
        </>
      );
    case "gallery": {
      const images = arr(block.images) as { url: string; alt?: string; media_id?: string }[];
      return (
        <>
          <div className="ed-gallery">
            {images.map((img, i) => (
              <figure key={i}>
                {/* eslint-disable-next-line @next/next/no-img-element -- media CDN preview */}
                <img src={img.url} alt={img.alt ?? ""} />
                <button type="button" className="ed-mini" onClick={() => onChange({ images: images.filter((_, j) => j !== i) })}>
                  মুছুন
                </button>
              </figure>
            ))}
          </div>
          <GalleryAdder onAdd={(m) => onChange({ images: [...images, { url: m.url, media_id: m.id, alt: "" }] })} />
        </>
      );
    }
    case "quote":
      return (
        <>
          <RichTextField rich={rich} text={str(block.text)} placeholder="উদ্ধৃতি লিখুন…" onChange={richChange} />
          <Text label="কার কথা (cite)" value={str(block.cite)} onChange={(v) => onChange({ cite: v })} />
        </>
      );
    case "code":
      return (
        <>
          <Text label="Language (যেমন: bash, python)" value={str(block.language)} onChange={(v) => onChange({ language: v })} />
          <Area label="Code" rows={6} value={str(block.code)} onChange={(v) => onChange({ code: v })} />
        </>
      );
    case "table": {
      const rows = (arr(block.rows) as unknown[][]).map((r) => r.map((c) => str(c)));
      const cols = Math.max(1, ...rows.map((r) => r.length));
      const setCell = (i: number, j: number, v: string) =>
        onChange({ rows: rows.map((r, a) => r.map((c, b) => (a === i && b === j ? v : c))) });
      return (
        <div className="ed-table-wrap">
          <table className="ed-table">
            <tbody>
              {rows.map((row, i) => (
                <tr key={i}>
                  {row.map((cell, j) => (
                    <td key={j}>
                      <input
                        aria-label={`সারি ${i + 1} কলাম ${j + 1}${i === 0 ? " (header)" : ""}`}
                        value={cell}
                        placeholder={i === 0 ? "Header" : ""}
                        onChange={(e) => setCell(i, j, e.target.value)}
                      />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
          <div className="ed-row-btns">
            <button type="button" className="ed-mini" onClick={() => onChange({ rows: [...rows, Array(cols).fill("")] })}>+ সারি</button>
            <button type="button" className="ed-mini" onClick={() => onChange({ rows: rows.map((r) => [...r, ""]) })}>+ কলাম</button>
            {rows.length > 1 ? (
              <button type="button" className="ed-mini" onClick={() => onChange({ rows: rows.slice(0, -1) })}>শেষ সারি মুছুন</button>
            ) : null}
            {cols > 1 ? (
              <button type="button" className="ed-mini" onClick={() => onChange({ rows: rows.map((r) => r.slice(0, -1)) })}>শেষ কলাম মুছুন</button>
            ) : null}
          </div>
        </div>
      );
    }
    case "button":
      return (
        <>
          <Text label="Button-এর লেখা" value={str(block.label)} placeholder="যেমন: ডাউনলোড করুন" onChange={(v) => onChange({ label: v })} />
          <Text label="Link (https://…)" value={str(block.href)} onChange={(v) => onChange({ href: v })} />
          <label className="ed-field">
            <span>Style</span>
            <select value={str(block.variant) || "primary"} onChange={(e) => onChange({ variant: e.target.value })}>
              <option value="primary">সবুজ</option>
              <option value="gold">সোনালি</option>
              <option value="outline">Outline</option>
            </select>
          </label>
        </>
      );
    case "callout":
    case "warning":
    case "spoiler":
      return (
        <>
          <Text label="শিরোনাম" value={str(block.title)} onChange={(v) => onChange({ title: v })} />
          <RichTextField rich={rich} text={str(block.text)} placeholder="এখানে লিখুন…" onChange={richChange} />
        </>
      );
    case "timeline":
      return (
        <ItemsEditor
          titleLabel="ধাপ"
          items={(arr(block.steps) as { title: string; text: string }[]).map((s) => ({ title: str(s.title), text: str(s.text) }))}
          onChange={(steps) => onChange({ steps })}
        />
      );
    case "accordion":
    case "tabs":
      return (
        <ItemsEditor
          titleLabel={block.type === "tabs" ? "Tab" : "অংশ"}
          items={(arr(block.items) as { title: string; text: string }[]).map((s) => ({ title: str(s.title), text: str(s.text) }))}
          onChange={(items) => onChange({ items })}
        />
      );
    case "list": {
      const items = arr(block.items).map((i) => str(i));
      return (
        <>
          <label className="ed-check">
            <input type="checkbox" checked={Boolean(block.ordered)} onChange={(e) => onChange({ ordered: e.target.checked })} />
            সংখ্যা দিয়ে তালিকা (১, ২, ৩…)
          </label>
          <Area
            label="প্রতি লাইনে একটা করে"
            rows={Math.max(3, items.length)}
            value={items.join("\n")}
            onChange={(v) => onChange({ items: v.split("\n") })}
          />
        </>
      );
    }
    case "divider":
      return <p className="ed-note">— বিভাজক রেখা —</p>;
    default:
      return <p className="ed-note">এই block সম্পাদনা করা যায় না।</p>;
  }
}

function GalleryAdder({ onAdd }: { onAdd: (m: { id: string; url: string }) => void }) {
  return <ImageUpload purpose="inline" url="" onUploaded={onAdd} />;
}

/** Animation / align / theme / radius / shadow pickers for one block. */
export function BlockStyleControls({
  block, onChange,
}: {
  block: EditorBlock;
  onChange: (patch: Partial<Block>) => void;
}) {
  return (
    <div className="ed-style">
      <label className="ed-field">
        <span>Animation</span>
        <select
          value={block.animation ?? "none"}
          onChange={(e) => onChange({ animation: e.target.value as Block["animation"] })}
        >
          {ANIMATION_PRESETS.map((a) => (
            <option key={a} value={a}>{ANIMATION_LABELS[a]}</option>
          ))}
        </select>
      </label>
      <div className="ed-field">
        <span>সাজানো (align)</span>
        <div className="ed-align">
          {(["left", "center", "right"] as const).map((a) => (
            <button
              key={a}
              type="button"
              aria-pressed={(block.align ?? "left") === a}
              className={(block.align ?? "left") === a ? "active" : ""}
              onClick={() => onChange({ align: a })}
            >
              {a === "left" ? "বামে" : a === "center" ? "মাঝে" : "ডানে"}
            </button>
          ))}
        </div>
      </div>
      <div className="ed-field">
        <span>রঙ / gradient</span>
        <div className="ed-swatches">
          {BLOCK_THEMES.map((t) => (
            <button
              key={t.id}
              type="button"
              title={t.label}
              aria-label={t.label}
              aria-pressed={(block.theme ?? "none") === t.id}
              className={(block.theme ?? "none") === t.id ? "ed-swatch active" : "ed-swatch"}
              style={{ background: t.id === "none" ? "#fff" : t.background }}
              onClick={() => onChange({ theme: t.id })}
            />
          ))}
        </div>
      </div>
      <label className="ed-field">
        <span>কোণার গোলভাব: {block.radius ?? 0}px</span>
        <input
          type="range" min={0} max={32} step={2} value={block.radius ?? 0}
          onChange={(e) => onChange({ radius: Number(e.target.value) })}
        />
      </label>
      <label className="ed-field">
        <span>ছায়া (shadow): {block.shadow ?? 0}</span>
        <input
          type="range" min={0} max={3} step={1} value={block.shadow ?? 0}
          onChange={(e) => onChange({ shadow: Number(e.target.value) })}
        />
      </label>
    </div>
  );
}
