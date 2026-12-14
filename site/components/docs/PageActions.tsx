"use client";

import { useEffect, useRef, useState } from "react";

const PROMPT_HEADER =
  "You are helping me with GIF (Go Intelligent Fixer), a self-healing coding agent written in Go. " +
  "Here is one page of its documentation for context. Read it, then answer my question:\n\n";

export function PageActions({
  markdown,
  slug,
  siteUrl,
  editUrl,
}: {
  markdown: string;
  slug: string;
  siteUrl: string;
  editUrl: string;
}) {
  const [copied, setCopied] = useState<"" | "page" | "prompt">("");
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const timer = useRef<number | null>(null);
  const pageUrl = `${siteUrl}/docs/${slug}`;
  const ask = encodeURIComponent(`Read ${pageUrl} and help me with questions about it.`);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const copy = async (value: string, kind: "page" | "prompt") => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(kind);
    } catch {
      setCopied("");
    }
    setOpen(false);
    if (timer.current) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(""), 1800);
  };

  return (
    <div className="dx-actions" ref={root}>
      <div className="dx-split">
        <button type="button" onClick={() => copy(markdown, "page")}>
          {copied === "page" ? "Copied" : "Copy page"}
        </button>
        <button type="button" className="dx-chev" aria-haspopup="menu" aria-expanded={open} aria-label="More page actions" onClick={() => setOpen((v) => !v)}>
          <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
            <path d="M3 4.5 6 7.5 9 4.5" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </button>
      </div>
      {open ? (
        <div className="dx-menu" role="menu">
          <button type="button" role="menuitem" onClick={() => copy(`${PROMPT_HEADER}${markdown}`, "prompt")}>
            <b>Copy as prompt</b>
            <span>Markdown with instructions, ready for any LLM</span>
          </button>
          <a role="menuitem" href={`/docs/raw/${slug}`} target="_blank" rel="noreferrer">
            <b>View as markdown</b>
            <span>Plain text of this page</span>
          </a>
          <a role="menuitem" href={`https://claude.ai/new?q=${ask}`} target="_blank" rel="noreferrer">
            <b>Open in Claude</b>
            <span>Ask about this page</span>
          </a>
          <a role="menuitem" href={`https://chatgpt.com/?q=${ask}`} target="_blank" rel="noreferrer">
            <b>Open in ChatGPT</b>
            <span>Ask about this page</span>
          </a>
          <a role="menuitem" href={editUrl} target="_blank" rel="noreferrer">
            <b>Edit on GitHub</b>
            <span>Propose a change</span>
          </a>
        </div>
      ) : null}
      <span className="sr-only" aria-live="polite">
        {copied ? "Copied to clipboard" : ""}
      </span>
    </div>
  );
}
