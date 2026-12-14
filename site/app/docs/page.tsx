import type { Metadata } from "next";
import Link from "next/link";
import { JsonLd } from "@/components/JsonLd";
import { getDocs, getGroups } from "@/lib/docs";
import { SITE_URL } from "@/lib/site";

const DESCRIPTION =
  "Documentation for GIF, the open-source self-healing coding agent in Go: install, quickstart, guides, concepts, CLI and configuration reference, evaluation and design.";

export const metadata: Metadata = {
  title: "Documentation",
  description: DESCRIPTION,
  alternates: { canonical: "/docs" },
  openGraph: {
    title: "GIF documentation",
    description: DESCRIPTION,
    url: "/docs",
    images: [{ url: "/opengraph-image", width: 1200, height: 630, alt: "GIF documentation" }],
  },
  twitter: { card: "summary_large_image", title: "GIF documentation", description: DESCRIPTION, images: ["/opengraph-image"] },
};

const START = [
  { slug: "quickstart", title: "Quickstart", text: "Install GIF, connect a model and fix a failing test in five minutes." },
  { slug: "cli-reference", title: "CLI reference", text: "Every command and flag, grouped by what you are trying to do." },
  { slug: "configuration", title: "Configuration", text: "gif.yaml, environment variables, permissions and the trust model." },
  { slug: "05-agent-loop-and-patterns", title: "How the agent works", text: "The loop, checkpoints and the six healing levels." },
];

export default function DocsIndex() {
  const docs = getDocs();
  const groups = getGroups();

  const structuredData = {
    "@context": "https://schema.org",
    "@type": "CollectionPage",
    name: "GIF documentation",
    url: `${SITE_URL}/docs`,
    hasPart: docs.map((doc) => ({ "@type": "TechArticle", headline: doc.title, url: `${SITE_URL}/docs/${doc.slug}` })),
  };

  return (
    <div className="dx-page home">
      <JsonLd data={structuredData} />
      <div className="dx-article wide">
        <header className="dx-hero">
          <h1>
            GIF <em>documentation</em>
          </h1>
          <p>
            A coding agent that checkpoints before it changes anything, verifies its own work, and heals when a step
            fails. Start with the quickstart, or jump to the reference.
          </p>
        </header>

        <ul className="dx-cards">
          {START.map((card) => (
            <li key={card.slug}>
              <Link href={`/docs/${card.slug}`}>
                <b>{card.title}</b>
                <span>{card.text}</span>
              </Link>
            </li>
          ))}
        </ul>

        <div className="dx-groups">
          {groups.map((group) => (
            <section key={group.id} aria-labelledby={`g-${group.id}`}>
              <h2 id={`g-${group.id}`}>{group.title}</h2>
              <p>{group.blurb}</p>
              <ul>
                {group.docs.map((doc) => (
                  <li key={doc.slug}>
                    <Link href={`/docs/${doc.slug}`}>{doc.title}</Link>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      </div>
    </div>
  );
}
