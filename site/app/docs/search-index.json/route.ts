import { getDocs } from "@/lib/docs";

export const dynamic = "force-static";

function plain(markdown: string): string {
  return markdown
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/[#>*_`|]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

export function GET() {
  const index = getDocs().map((doc) => ({
    slug: doc.slug,
    title: doc.title,
    group: doc.groupTitle,
    summary: doc.summary,
    headings: doc.headings.map((h) => ({ text: h.text, id: h.id })),
    text: plain(doc.body).slice(0, 5000),
  }));
  return Response.json(index);
}
