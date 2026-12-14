"use client";

import Link from "next/link";
import { useRef, useState, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { remarkCallouts } from "@/lib/remark-callouts";

export type DocRef = { slug: string; file: string };
export type HeadingRef = { depth: 2 | 3; id: string; line: number };

function textOf(node: ReactNode): string {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (typeof node === "object" && "props" in node) return textOf((node as { props: { children?: ReactNode } }).props.children);
  return "";
}

const CALLOUT_LABEL: Record<string, string> = {
  note: "Note",
  tip: "Tip",
  important: "Important",
  warning: "Warning",
  caution: "Caution",
};

function CodeBlock({ children }: { children: ReactNode }) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | null>(null);
  const code = (children as { props?: { className?: string; children?: ReactNode } } | undefined)?.props;
  const lang = /language-([\w-]+)/.exec(code?.className ?? "")?.[1] ?? "";
  const raw = textOf(code?.children).replace(/\n$/, "");

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(raw);
      setCopied(true);
    } catch {
      setCopied(false);
    }
    if (timer.current) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(false), 1600);
  };

  return (
    <figure className="dx-code">
      <figcaption>
        <span>{lang || "text"}</span>
        <button type="button" onClick={copy} aria-label={copied ? "Copied" : `Copy ${lang || "code"}`}>
          {copied ? "Copied" : "Copy"}
        </button>
      </figcaption>
      <pre tabIndex={0}>{children}</pre>
    </figure>
  );
}

export function DocContent({
  body,
  docs,
  headings,
}: {
  body: string;
  docs: DocRef[];
  headings: HeadingRef[];
}) {
  const byLine = new Map(headings.map((h) => [h.line, h]));

  const resolve = (href: string): string | null => {
    if (href.startsWith("/docs/") || href === "/docs") return href;
    if (/^[a-z]+:/i.test(href) || href.startsWith("#")) return null;
    const [pathPart, hash] = href.split("#");
    const base = pathPart.replace(/^\.?\//, "").split("/").pop() ?? "";
    const hit = docs.find((d) => d.file === base || d.slug === base.replace(/\.md$/, ""));
    return hit ? `/docs/${hit.slug}${hash ? `#${hash}` : ""}` : null;
  };

  const heading = (Tag: "h2" | "h3") =>
    function Heading({ node, children }: { node?: { position?: { start: { line: number } } }; children?: ReactNode }) {
      const meta = node?.position ? byLine.get(node.position.start.line) : undefined;
      if (!meta) return <Tag>{children}</Tag>;
      return (
        <Tag id={meta.id}>
          <a className="dx-anchor" href={`#${meta.id}`} aria-label={`Link to ${textOf(children)}`}>
            {children}
          </a>
        </Tag>
      );
    };

  return (
    <div className="md dx-md">
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkCallouts]}
        components={{
          h2: heading("h2"),
          h3: heading("h3"),
          pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
          table: ({ children }) => (
            <div className="dx-table" tabIndex={0}>
              <table>{children}</table>
            </div>
          ),
          aside: ({ children, ...props }) => {
            const kind = String((props as Record<string, unknown>)["data-kind"] ?? "note");
            return (
              <aside className={`callout callout-${kind}`} role="note">
                <p className="callout-title">{CALLOUT_LABEL[kind] ?? "Note"}</p>
                <div>{children}</div>
              </aside>
            );
          },
          a: ({ href = "", children }) => {
            const internal = resolve(href);
            if (internal) return <Link href={internal}>{children}</Link>;
            const external = /^https?:/.test(href);
            return (
              <a href={href} target={external ? "_blank" : undefined} rel={external ? "noreferrer" : undefined}>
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
        {body}
      </ReactMarkdown>
    </div>
  );
}
