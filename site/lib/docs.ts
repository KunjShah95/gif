import fs from "node:fs";
import path from "node:path";
import { NAV, type NavGroup } from "./docs-nav";
import { createSlugger, plainHeading } from "./slug";

export type Heading = { depth: 2 | 3; text: string; id: string; line: number };

export type DocEntry = {
  slug: string;
  file: string;
  title: string;
  summary: string;
  groupId: string;
  groupTitle: string;
  /** full markdown source, including the H1 */
  content: string;
  /** markdown without the leading H1 (the page header renders the title) */
  body: string;
  headings: Heading[];
};

const DOCS_DIR = path.join(process.cwd(), "content", "docs");

function firstHeading(markdown: string): string {
  const match = markdown.match(/^#\s+(.+)$/m);
  return match ? match[1].trim() : "";
}

function firstParagraph(markdown: string): string {
  const body = markdown.replace(/^#\s+.+$/m, "");
  for (const block of body.split(/\n\s*\n/)) {
    const line = block.trim();
    if (!line || line.startsWith(">") || line.startsWith("|") || line.startsWith("#")) continue;
    if (line.startsWith("```") || line.startsWith("---") || /^[-*\d]/.test(line)) continue;
    const text = line
      .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
      .replace(/[*`\[\]]/g, "")
      .replace(/\s+/g, " ")
      .trim();
    if (text) return text.length > 160 ? `${text.slice(0, 157)}…` : text;
  }
  return "";
}

export function extractHeadings(markdown: string): Heading[] {
  const slug = createSlugger();
  const out: Heading[] = [];
  let fenced = false;
  const lines = markdown.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (/^\s*(```|~~~)/.test(line)) {
      fenced = !fenced;
      continue;
    }
    if (fenced) continue;
    const m = line.match(/^(#{2,3})\s+(.+?)\s*#*\s*$/);
    if (!m) continue;
    const text = plainHeading(m[2]);
    out.push({ depth: m[1].length as 2 | 3, text, id: slug(text), line: i + 1 });
  }
  return out;
}

let cache: DocEntry[] | null = null;

export function getDocs(): DocEntry[] {
  if (cache) return cache;

  const bySlug = new Map<string, DocEntry>();
  for (const file of fs.readdirSync(DOCS_DIR).filter((f) => f.endsWith(".md"))) {
    const content = fs.readFileSync(path.join(DOCS_DIR, file), "utf8");
    const heading = firstHeading(content);
    const title = heading
      ? heading.replace(/^\d+\s*[—–-]\s*/, "")
      : file.replace(/^\d+-/, "").replace(/\.md$/, "").replace(/-/g, " ");
    const body = content.replace(/^#\s+.+\n?/m, "").replace(/^\s+/, "");
    const slug = file.replace(/\.md$/, "");
    bySlug.set(slug, {
      slug,
      file,
      title,
      summary: firstParagraph(content),
      groupId: "project",
      groupTitle: "Project",
      content,
      body,
      headings: extractHeadings(body),
    });
  }

  const ordered: DocEntry[] = [];
  for (const group of NAV) {
    for (const item of group.items) {
      const doc = bySlug.get(item.slug);
      if (!doc) throw new Error(`docs-nav lists ${item.slug} but content/docs has no such file`);
      ordered.push({
        ...doc,
        title: item.title ?? doc.title,
        groupId: group.id,
        groupTitle: group.title,
      });
      bySlug.delete(item.slug);
    }
  }
  // anything not yet placed in the nav still gets published, at the end
  for (const doc of bySlug.values()) ordered.push(doc);

  cache = ordered;
  return ordered;
}

export type DocGroup = NavGroup & { docs: DocEntry[] };

export function getGroups(): DocGroup[] {
  const docs = getDocs();
  return NAV.map((group) => ({
    ...group,
    docs: group.items.map((i) => docs.find((d) => d.slug === i.slug)!),
  }));
}

export function repoPathFor(doc: DocEntry): string {
  return `docs/${doc.file}`;
}
