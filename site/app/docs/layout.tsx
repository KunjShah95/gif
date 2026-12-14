import { DocsShell } from "@/components/docs/DocsShell";
import { Footer } from "@/components/Footer";
import { Nav } from "@/components/Nav";
import { getGroups } from "@/lib/docs";

export default function DocsLayout({ children }: { children: React.ReactNode }) {
  const groups = getGroups().map((g) => ({
    id: g.id,
    title: g.title,
    items: g.docs.map((d) => ({ slug: d.slug, title: d.title })),
  }));

  return (
    <>
      <a className="skip" href="#main">
        Skip to content
      </a>
      <Nav />
      <DocsShell groups={groups}>
        <main id="main">{children}</main>
      </DocsShell>
      <Footer />
    </>
  );
}
