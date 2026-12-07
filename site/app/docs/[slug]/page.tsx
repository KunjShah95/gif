import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { DocsBrowser } from "@/components/DocsBrowser";
import { Footer } from "@/components/Footer";
import { JsonLd } from "@/components/JsonLd";
import { Nav } from "@/components/Nav";
import { getDocs } from "@/lib/docs";
import { SITE_URL, UPDATED } from "@/lib/site";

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
    : `${doc.title}: a design document for GIF, the open-source self-healing coding agent in Go.`;
  const description = full.length > 158 ? `${full.slice(0, 155).trimEnd()}…` : full;

  return {
    title: doc.title,
    description,
    alternates: { canonical: `/docs/${doc.slug}` },
    openGraph: {
      type: "article",
      url: `/docs/${doc.slug}`,
      title: doc.title,
      description,
      images: ["/opengraph-image"],
    },
    twitter: { title: doc.title, description, images: ["/opengraph-image"] },
  };
}

export default async function DocPage({ params }: Props) {
  const { slug } = await params;
  const docs = getDocs();
  const doc = docs.find((entry) => entry.slug === slug);
  if (!doc) notFound();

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
          { "@type": "ListItem", position: 3, name: doc.title, item: url },
        ],
      },
    ],
  };

  return (
    <>
      <JsonLd data={structuredData} />
      <a className="skip" href="#main">
        Skip to content
      </a>
      <Nav />
      <main id="main" className="docs">
        <div className="wrap">
          <nav className="crumbs" aria-label="Breadcrumb">
            <Link href="/">GIF</Link>
            <span aria-hidden="true">/</span>
            <Link href="/docs">Docs</Link>
            <span aria-hidden="true">/</span>
            <span aria-current="page">{doc.title}</span>
          </nav>
          <DocsBrowser docs={docs} activeSlug={doc.slug} docTitleIsH1 />
        </div>
      </main>
      <Footer />
    </>
  );
}
