import type { Metadata } from "next";
import { DocsBrowser } from "@/components/DocsBrowser";
import { Footer } from "@/components/Footer";
import { JsonLd } from "@/components/JsonLd";
import { Nav } from "@/components/Nav";
import { getDocs } from "@/lib/docs";
import { SITE_URL } from "@/lib/site";

export const metadata: Metadata = {
  title: "Docs: architecture, agent loop, self-healing and evals",
  description:
    "Every GIF design document in one place: architecture, agent loop, self-healing, guardrails, evaluation, providers, self-improvement, editor integration and roadmap. Copy any doc straight into your LLM.",
  alternates: { canonical: "/docs" },
  openGraph: {
    title: "GIF Docs: architecture, agent loop, self-healing and evals",
    description:
      "Every GIF design document in one place: architecture, agent loop, self-healing, guardrails, evaluation, providers, self-improvement, editor integration and roadmap.",
    url: "/docs",
    images: [{ url: "/opengraph-image", width: 1200, height: 630, alt: "GIF documentation" }],
  },
  twitter: {
    card: "summary_large_image",
    title: "GIF Docs: architecture, agent loop, self-healing and evals",
    description:
      "Every GIF design document in one place: architecture, agent loop, self-healing, guardrails, evaluation, providers, self-improvement, editor integration and roadmap.",
    images: ["/opengraph-image"],
  },
};

export default function DocsPage() {
  const docs = getDocs();

  const structuredData = {
    "@context": "https://schema.org",
    "@type": "CollectionPage",
    name: "GIF documentation",
    url: `${SITE_URL}/docs`,
    hasPart: docs.map((doc) => ({
      "@type": "TechArticle",
      headline: doc.title,
      url: `${SITE_URL}/docs/${doc.slug}`,
    })),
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
          <header className="docs-head">
            <p className="label">Documentation</p>
            <h1>
              Every design decision, <em>in the open.</em>
            </h1>
            <p className="section-lede">
              All {docs.length} documents, readable here and copyable in one click as raw markdown
              or as a prompt ready for Claude, ChatGPT, Gemini or any other model.
            </p>
          </header>
          <DocsBrowser docs={docs} activeSlug={docs[0]?.slug ?? ""} />
        </div>
      </main>
      <Footer />
    </>
  );
}
