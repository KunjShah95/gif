"use client";

import { motion, useReducedMotion } from "framer-motion";
import Link from "next/link";
import { useEffect, useMemo, useRef, useState } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { DocEntry } from "@/lib/docs";

const PROMPT_HEADER =
  "You are helping me with GIF (Go Intelligent Fixer), a self-healing, MCP-native coding agent written in Go. " +
  "Here is one of the project's design documents for context. Read it, then answer my question:\n\n";

function slugFromHref(href: string, docs: DocEntry[]): DocEntry | undefined {
  const clean = href.split("#")[0].replace(/^\.?\//, "");
  const base = clean.split("/").pop() ?? "";
  return docs.find((doc) => doc.file === base || doc.slug === base.replace(/\.md$/, ""));
}

export function DocsBrowser({
  docs,
  activeSlug,
  docTitleIsH1 = false,
}: {
  docs: DocEntry[];
  activeSlug: string;
  docTitleIsH1?: boolean;
}) {
  const firstRender = useRef(true);
  const reduceMotion = useReducedMotion();
  const [query, setQuery] = useState("");
  const [copied, setCopied] = useState<"none" | "raw" | "prompt">("none");
  const copyTimer = useRef<number | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) return docs;
    return docs.filter(
      (doc) =>
        doc.title.toLowerCase().includes(needle) ||
        doc.file.toLowerCase().includes(needle) ||
        doc.content.toLowerCase().includes(needle),
    );
  }, [docs, query]);

  const index = docs.findIndex((doc) => doc.slug === activeSlug);
  const active = docs[index] ?? docs[0];
  const prev = index > 0 ? docs[index - 1] : undefined;
  const next = index >= 0 && index < docs.length - 1 ? docs[index + 1] : undefined;

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      const typing =
        target?.tagName === "INPUT" || target?.tagName === "TEXTAREA" || target?.isContentEditable;
      if (event.key === "/" && !typing) {
        event.preventDefault();
        searchRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(
    () => () => {
      if (copyTimer.current) window.clearTimeout(copyTimer.current);
    },
    [],
  );

  const href = (slug: string) => `/docs/${slug}`;


  // after client-side navigation, bring the reading panel into view if the
  // reader has scrolled past its top
  useEffect(() => {
    if (firstRender.current) {
      firstRender.current = false;
      return;
    }
    const panel = panelRef.current;
    if (panel && panel.getBoundingClientRect().top < 0) {
      panel.scrollIntoView({ block: "start", behavior: "smooth" });
    }
  }, [activeSlug]);

  const copy = async (value: string, kind: "raw" | "prompt") => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(kind);
    } catch {
      setCopied("none");
    }
    if (copyTimer.current) window.clearTimeout(copyTimer.current);
    copyTimer.current = window.setTimeout(() => setCopied("none"), 1800);
  };


  if (!active) return null;

  return (
    <div className="docs-layout">
      <aside className="docs-index" aria-label="Document index">
        <div className="docs-index-head">
          <span>
            Index · <b>{filtered.length}</b>
            {filtered.length !== docs.length ? ` of ${docs.length}` : ""} docs
          </span>
          <span>md</span>
        </div>
        <label className="docs-search">
          <span className="sr-only">Search documents</span>
          <input
            ref={searchRef}
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape") {
                setQuery("");
                event.currentTarget.blur();
              }
            }}
            placeholder="Search docs…"
          />
          <kbd aria-hidden="true">/</kbd>
        </label>
        <nav>
          {filtered.map((doc) => (
            <Link
              key={doc.slug}
              href={href(doc.slug)}
              scroll={false}
              className={`docs-link${doc.slug === active.slug ? " active" : ""}`}
              aria-current={doc.slug === active.slug ? "page" : undefined}
            >
              <span className="n">{doc.number}</span>
              <span>{doc.title}</span>
            </Link>
          ))}
          {!filtered.length ? <p className="docs-empty">No document matches “{query}”.</p> : null}
        </nav>
      </aside>

      <div className="docs-main" ref={panelRef}>
        <div className="docs-toolbar">
          <span className="docs-file">
            docs/{active.file}
            <span className="docs-position">
              · {String(index + 1).padStart(2, "0")} / {docs.length}
            </span>
          </span>
          <div className="docs-actions">
            <button type="button" className="docs-copy" onClick={() => copy(active.content, "raw")}>
              {copied === "raw" ? "Copied" : "Copy markdown"}
            </button>
            <button
              type="button"
              className="docs-copy primary"
              onClick={() => copy(`${PROMPT_HEADER}${active.content}`, "prompt")}
            >
              {copied === "prompt" ? "Copied" : "Copy as prompt"}
            </button>
            <span className="sr-only" aria-live="polite">
              {copied === "none" ? "" : copied === "raw" ? "Markdown copied" : "Prompt copied"}
            </span>
          </div>
        </div>

        <motion.div
          key={active.slug}
          className="docs-body"
          initial={reduceMotion ? false : { opacity: 0, y: 10 }}
          animate={{ opacity: 1, y: 0 }}
          transition={reduceMotion ? { duration: 0 } : { duration: 0.35, ease: [0.16, 1, 0.3, 1] }}
        >
          <article className="md">
            <ReactMarkdown
              remarkPlugins={[remarkGfm]}
              components={{
                h1: ({ children }) =>
                  docTitleIsH1 ? <h1>{children}</h1> : <h2 className="md-title">{children}</h2>,
                a: ({ href, children, ...props }) => {
                  const target = href ? slugFromHref(href, docs) : undefined;
                  if (target && href) {
                    return (
                      <Link href={`/docs/${target.slug}`} scroll={false}>
                        {children}
                      </Link>
                    );
                  }
                  const external = href?.startsWith("http");
                  return (
                    <a
                      href={href}
                      target={external ? "_blank" : undefined}
                      rel={external ? "noreferrer" : undefined}
                      {...props}
                    >
                      {children}
                    </a>
                  );
                },
                img: ({ src, alt }) => {
                  const name = typeof src === "string" ? src.split("/").pop() : "";
                  // eslint-disable-next-line @next/next/no-img-element
                  return <img src={name ? `/docs/assets/${name}` : ""} alt={alt ?? ""} loading="lazy" />;
                },
              }}
            >
              {active.content}
            </ReactMarkdown>
          </article>

          <div className="docs-pager">
            {prev ? (
              <Link className="pager-btn" href={href(prev.slug)} scroll={false} rel="prev">
                <span className="pager-dir">← Previous</span>
                <span className="pager-title">{prev.title}</span>
              </Link>
            ) : (
              <span />
            )}
            {next ? (
              <Link className="pager-btn next" href={href(next.slug)} scroll={false} rel="next">
                <span className="pager-dir">Next →</span>
                <span className="pager-title">{next.title}</span>
              </Link>
            ) : null}
          </div>
        </motion.div>
      </div>
    </div>
  );
}
