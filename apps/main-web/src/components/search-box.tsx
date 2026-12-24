"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { API_BASE } from "@/lib/api";

interface Suggestion {
  type: "post" | "tag" | "category";
  label: string;
  href: string;
}

const TYPE_LABEL: Record<Suggestion["type"], string> = {
  post: "পোস্ট",
  tag: "Tag",
  category: "Category",
};

// Header/page search box with debounced autocomplete (step 11).
// Submitting goes to /search?q=; suggestions link directly.
export function SearchBox({ defaultValue = "" }: { defaultValue?: string }) {
  const router = useRouter();
  const [value, setValue] = useState(defaultValue);
  const [suggestions, setSuggestions] = useState<Suggestion[]>([]);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const requestSeq = useRef(0);

  useEffect(() => () => {
    if (timer.current) clearTimeout(timer.current);
  }, []);

  const onChange = (v: string) => {
    setValue(v);
    setActive(-1);
    if (timer.current) clearTimeout(timer.current);
    if (v.trim().length < 2) {
      setSuggestions([]);
      setOpen(false);
      return;
    }
    const seq = ++requestSeq.current;
    timer.current = setTimeout(async () => {
      try {
        const res = await fetch(
          `${API_BASE}/api/v1/search/suggest?q=${encodeURIComponent(v.trim())}`,
        );
        if (!res.ok || seq !== requestSeq.current) return;
        const data = (await res.json()) as { suggestions: Suggestion[] };
        if (seq !== requestSeq.current) return;
        setSuggestions(data.suggestions ?? []);
        setOpen((data.suggestions ?? []).length > 0);
      } catch {
        /* autocomplete is best-effort */
      }
    }, 250);
  };

  return (
    <div className="search-wrap">
      <form
        className="search-box"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          setOpen(false);
          if (active >= 0 && suggestions[active]) {
            router.push(suggestions[active].href);
          } else if (value.trim()) {
            router.push(`/search?q=${encodeURIComponent(value.trim())}`);
          }
        }}
      >
        <input
          type="search"
          name="q"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onFocus={() => suggestions.length > 0 && setOpen(true)}
          onBlur={() => setTimeout(() => setOpen(false), 150)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setActive((a) => Math.min(a + 1, suggestions.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setActive((a) => Math.max(a - 1, -1));
            } else if (e.key === "Escape") {
              setOpen(false);
            }
          }}
          placeholder="খুঁজুন..."
          aria-label="খুঁজুন"
          role="combobox"
          aria-expanded={open}
          aria-controls="search-suggestions"
          aria-activedescendant={
            open && active >= 0 ? `search-suggestion-${active}` : undefined
          }
          autoComplete="off"
        />
        <button type="submit" aria-label="খুঁজুন">
          <svg
            width="21"
            height="21"
            viewBox="0 0 24 24"
            fill="none"
            stroke="#ffffff"
            strokeWidth="2.4"
            strokeLinecap="round"
            aria-hidden="true"
          >
            <circle cx="10.5" cy="10.5" r="6.5" />
            <path d="M15.8 15.8 21 21" />
          </svg>
        </button>
      </form>
      {open ? (
        <ul className="search-suggest" role="listbox" id="search-suggestions">
          {suggestions.map((s, i) => (
            <li key={`${s.type}-${s.href}`} id={`search-suggestion-${i}`} role="option" aria-selected={i === active}>
              <a
                href={s.href}
                className={i === active ? "active" : ""}
                onMouseEnter={() => setActive(i)}
              >
                <span>{s.label}</span>
                <small>{TYPE_LABEL[s.type]}</small>
              </a>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
