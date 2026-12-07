import { getDocs } from "@/lib/docs";
import { SITE_DESCRIPTION, SITE_URL } from "@/lib/site";

export const dynamic = "force-static";

// Every design document in one file, so an assistant can load the whole
// project context with a single fetch.
export function GET() {
  const docs = getDocs();
  const body = [
    `# GIF (Go Intelligent Fixer): full documentation\n\n> ${SITE_DESCRIPTION}\n`,
    ...docs.map((doc) => `---\n\nSource: ${SITE_URL}/docs/${doc.slug}\n\n${doc.content.trim()}\n`),
  ].join("\n");

  return new Response(body, {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
