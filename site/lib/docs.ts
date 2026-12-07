import fs from "node:fs";
import path from "node:path";

export type DocEntry = {
  slug: string;
  file: string;
  number: string;
  title: string;
  summary: string;
  content: string;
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
    if (line.startsWith("```") || line.startsWith("---")) continue;
    const text = line.replace(/[*_`\[\]]/g, "").replace(/\s+/g, " ").trim();
    if (text) return text.length > 140 ? `${text.slice(0, 137)}…` : text;
  }
  return "";
}

export function getDocs(): DocEntry[] {
  const files = fs
    .readdirSync(DOCS_DIR)
    .filter((file) => file.endsWith(".md"))
    .sort((a, b) => a.localeCompare(b));

  return files.map((file) => {
    const content = fs.readFileSync(path.join(DOCS_DIR, file), "utf8");
    const number = file.slice(0, 2);
    const heading = firstHeading(content);
    const title = heading
      ? heading.replace(/^\d+\s*[\u2014\u2013-]\s*/, "")
      : file.replace(/^\d+-/, "").replace(/\.md$/, "").replace(/-/g, " ");

    return {
      slug: file.replace(/\.md$/, ""),
      file,
      number,
      title,
      summary: firstParagraph(content),
      content,
    };
  });
}
