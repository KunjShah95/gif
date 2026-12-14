"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

export type SidebarGroup = { id: string; title: string; items: { slug: string; title: string }[] };

type SearchDoc = {
  slug: string;
  title: string;
  group: string;
  summary: string;
  headings: { text: string; id: string }[];
  text: string;
};

type Hit = { slug: string; title: string; group: string; anchor?: string; heading?: string; snippet: string; score: number };

function search(index: SearchDoc[], query: string): Hit[] {
  const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!terms.length) return [];
  const hits: Hit[] = [];
  for (const doc of index) {
    const title = doc.title.toLowerCase();
    let score = 0;
    let best: { text: string; id: string } | undefined;
    for (const t of terms) {
      if (title.includes(t)) score += title.startsWith(t) ? 14 : 10;
      if (doc.summary.toLowerCase().includes(t)) score += 3;
      if (doc.text.toLowerCase().includes(t)) score += 1;
    }
    for (const h of doc.headings) {
      const lower = h.text.toLowerCase();
      if (terms.every((t) => lower.includes(t))) {
        score += 6;
        best ??= h;
      }
    }
    if (!score) continue;
    if (!terms.every((t) => `${title} ${doc.summary} ${doc.text}`.toLowerCase().includes(t))) continue;
    let snippet = doc.summary;
    const at = doc.text.toLowerCase().indexOf(terms[0]);
    if (at >= 0 && !title.includes(terms[0])) {
      const start = Math.max(0, at - 50);
      snippet = `${start ? "…" : ""}${doc.text.slice(start, at + 110).trim()}…`;
    }
    hits.push({ slug: doc.slug, title: doc.title, group: doc.group, anchor: best?.id, heading: best?.text, snippet, score });
  }
  return hits.sort((a, b) => b.score - a.score).slice(0, 8);
}

function SearchDialog({ onClose }: { onClose: () => void }) {
  const router = useRouter();
  const [index, setIndex] = useState<SearchDoc[]>([]);
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => {
    input.current?.focus();
    fetch("/docs/search-index.json")
      .then((r) => r.json())
      .then(setIndex)
      .catch(() => setIndex([]));
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = prev;
    };
  }, []);

  const hits = useMemo(() => search(index, query), [index, query]);

  const go = (hit: Hit) => {
    router.push(`/docs/${hit.slug}${hit.anchor ? `#${hit.anchor}` : ""}`);
    onClose();
  };

  return (
    <div className="dx-search-overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="dx-search" role="dialog" aria-modal="true" aria-label="Search documentation">
        <input
          ref={input}
          value={query}
          placeholder="Search the docs"
          aria-label="Search the docs"
          role="combobox"
          aria-expanded={hits.length > 0}
          aria-controls="dx-results"
          onChange={(e) => {
            setQuery(e.target.value);
            setCursor(0);
          }}
          onKeyDown={(e) => {
            if (e.key === "Escape") onClose();
            else if (e.key === "ArrowDown") {
              e.preventDefault();
              setCursor((c) => Math.min(c + 1, hits.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setCursor((c) => Math.max(c - 1, 0));
            } else if (e.key === "Enter" && hits[cursor]) go(hits[cursor]);
          }}
        />
        <ul id="dx-results" role="listbox">
          {hits.map((hit, i) => (
            <li key={`${hit.slug}-${hit.anchor ?? ""}`} role="option" aria-selected={i === cursor}>
              <button type="button" className={i === cursor ? "on" : undefined} onMouseEnter={() => setCursor(i)} onClick={() => go(hit)}>
                <span className="dx-hit-group">{hit.group}</span>
                <b>
                  {hit.title}
                  {hit.heading ? <i> › {hit.heading}</i> : null}
                </b>
                <span className="dx-hit-snip">{hit.snippet}</span>
              </button>
            </li>
          ))}
        </ul>
        {query && !hits.length ? <p className="dx-search-empty">Nothing matches “{query}”.</p> : null}
        {!query ? <p className="dx-search-empty">Type to search every page. Use ↑ ↓ to move and Enter to open.</p> : null}
      </div>
    </div>
  );
}

export function DocsShell({ groups, children }: { groups: SidebarGroup[]; children: ReactNode }) {
  const pathname = usePathname();
  const [searchOpen, setSearchOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const activeSlug = pathname.startsWith("/docs/") ? pathname.slice(6) : "";

  const closeSearch = useCallback(() => setSearchOpen(false), []);

  useEffect(() => setMenuOpen(false), [pathname]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      const typing = t?.tagName === "INPUT" || t?.tagName === "TEXTAREA" || t?.isContentEditable;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchOpen(true);
      } else if (e.key === "/" && !typing) {
        e.preventDefault();
        setSearchOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // keep the active link visible inside the sidebar
  useEffect(() => {
    document.querySelector(".dx-side a[aria-current='page']")?.scrollIntoView({ block: "nearest" });
  }, [activeSlug]);

  return (
    <div className="dx">
      <div className="dx-bar">
        <button type="button" className="dx-menu-btn" aria-expanded={menuOpen} aria-controls="dx-side" onClick={() => setMenuOpen((v) => !v)}>
          <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
            <path d="M2 4h12M2 8h12M2 12h12" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
          Menu
        </button>
        <button type="button" className="dx-find" onClick={() => setSearchOpen(true)}>
          <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
            <circle cx="7" cy="7" r="4.6" fill="none" stroke="currentColor" strokeWidth="1.5" />
            <path d="m10.5 10.5 3.5 3.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
          <span>Search docs</span>
          <kbd aria-hidden="true">⌘K</kbd>
        </button>
      </div>

      <aside id="dx-side" className={`dx-side${menuOpen ? " open" : ""}`} aria-label="Documentation">
        <button type="button" className="dx-find side" onClick={() => setSearchOpen(true)}>
          <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
            <circle cx="7" cy="7" r="4.6" fill="none" stroke="currentColor" strokeWidth="1.5" />
            <path d="m10.5 10.5 3.5 3.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
          <span>Search docs</span>
          <kbd aria-hidden="true">⌘K</kbd>
        </button>
        <nav>
          {groups.map((group) => (
            <section key={group.id}>
              <h2>{group.title}</h2>
              <ul>
                {group.items.map((item) => (
                  <li key={item.slug}>
                    <Link href={`/docs/${item.slug}`} aria-current={item.slug === activeSlug ? "page" : undefined}>
                      {item.title}
                    </Link>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </nav>
      </aside>

      <div className="dx-main">{children}</div>

      {searchOpen ? <SearchDialog onClose={closeSearch} /> : null}
    </div>
  );
}
