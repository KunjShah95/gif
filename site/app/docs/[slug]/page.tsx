import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { DocContent } from "@/components/docs/DocContent";
import { OnThisPage } from "@/components/docs/OnThisPage";
import { PageActions } from "@/components/docs/PageActions";
import { JsonLd } from "@/components/JsonLd";
import { getDocs, repoPathFor } from "@/lib/docs";
import { REPO_URL, SITE_URL, UPDATED } from "@/lib/site";

export const dynamicParams = false;

export function generateStaticParams() {
  return getDocs().map((doc) => ({ slug: doc.slug }));
}

type Props = { params: Promise<{ slug: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const doc = getDocs().find((entry) => entry.slug === slug);
  if (!doc) return {};

  const full = doc.summary
    ? `${doc.title}. ${doc.summary}`
    : `${doc.title}: documentation for GIF, the open-source self-healing coding agent in Go.`;
  const description = full.length > 158 ? `${full.slice(0, 155).trimEnd()}…` : full;

  return {
    title: doc.title,
    description,
    alternates: { canonical: `/docs/${doc.slug}` },
    openGraph: { type: "article", url: `/docs/${doc.slug}`, title: doc.title, description, images: ["/opengraph-image"] },
    twitter: { title: doc.title, description, images: ["/opengraph-image"] },
  };
}

export default async function DocPage({ params }: Props) {
  const { slug } = await params;
  const docs = getDocs();
  const index = docs.findIndex((entry) => entry.slug === slug);
  if (index < 0) notFound();
  const doc = docs[index];
  const prev = docs[index - 1];
  const next = docs[index + 1];

  const url = `${SITE_URL}/docs/${doc.slug}`;
  const structuredData = {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "TechArticle",
        headline: doc.title,
        description: doc.summary,
        url,
        mainEntityOfPage: url,
        dateModified: UPDATED,
        inLanguage: "en",
        isPartOf: { "@type": "WebSite", name: "GIF", url: SITE_URL },
        about: { "@type": "SoftwareApplication", name: "GIF (Go Intelligent Fixer)", url: SITE_URL },
        author: { "@type": "Person", name: "KunjShah95", url: "https://github.com/KunjShah95" },
      },
      {
        "@type": "BreadcrumbList",
        itemListElement: [
          { "@type": "ListItem", position: 1, name: "GIF", item: SITE_URL },
          { "@type": "ListItem", position: 2, name: "Docs", item: `${SITE_URL}/docs` },
          { "@type": "ListItem", position: 3, name: doc.groupTitle, item: `${SITE_URL}/docs` },
          { "@type": "ListItem", position: 4, name: doc.title, item: url },
        ],
      },
    ],
  };

  return (
    <div className="dx-page">
      <JsonLd data={structuredData} />
      <article className="dx-article">
        <nav className="dx-crumbs" aria-label="Breadcrumb">
          <Link href="/docs">Docs</Link>
          <span aria-hidden="true">/</span>
          <span>{doc.groupTitle}</span>
        </nav>
        <header className="dx-head">
          <h1>{doc.title}</h1>
          <PageActions
            markdown={doc.content}
            slug={doc.slug}
            siteUrl={SITE_URL}
            editUrl={`${REPO_URL}/edit/main/${repoPathFor(doc)}`}
          />
        </header>
        <DocContent
          body={doc.body}
          docs={docs.map((d) => ({ slug: d.slug, file: d.file }))}
          headings={doc.headings.map((h) => ({ depth: h.depth, id: h.id, line: h.line }))}
        />

        <footer className="dx-foot">
          <a href={`${REPO_URL}/edit/main/${repoPathFor(doc)}`} target="_blank" rel="noreferrer">
            Edit this page on GitHub
          </a>
          <span>Updated {UPDATED}</span>
        </footer>

        <div className="docs-pager">
          {prev ? (
            <Link className="pager-btn" href={`/docs/${prev.slug}`} rel="prev">
              <span className="pager-dir">← {prev.groupTitle}</span>
              <span className="pager-title">{prev.title}</span>
            </Link>
          ) : (
            <span />
          )}
          {next ? (
            <Link className="pager-btn next" href={`/docs/${next.slug}`} rel="next">
              <span className="pager-dir">{next.groupTitle} →</span>
              <span className="pager-title">{next.title}</span>
            </Link>
          ) : null}
        </div>
      </article>
      <OnThisPage items={doc.headings.map((h) => ({ depth: h.depth, text: h.text, id: h.id }))} />
    </div>
  );
}
