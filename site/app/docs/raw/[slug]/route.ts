import { getDocs } from "@/lib/docs";

export const dynamic = "force-static";
export const dynamicParams = false;

export function generateStaticParams() {
  return getDocs().map((doc) => ({ slug: doc.slug }));
}

export async function GET(_req: Request, { params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params;
  const doc = getDocs().find((d) => d.slug === slug);
  if (!doc) return new Response("Not found", { status: 404 });
  return new Response(doc.content, { headers: { "Content-Type": "text/markdown; charset=utf-8" } });
}
