import { Benchmarks } from "@/components/Benchmarks";
import { Demo } from "@/components/Demo";
import { Faq } from "@/components/Faq";
import { Fit } from "@/components/Fit";
import { Footer } from "@/components/Footer";
import { Healing } from "@/components/Healing";
import { Hero } from "@/components/Hero";
import { Install } from "@/components/Install";
import { JsonLd } from "@/components/JsonLd";
import { Nav } from "@/components/Nav";
import { Providers } from "@/components/Providers";
import { Sleep } from "@/components/Sleep";
import { What } from "@/components/What";
import {
  FAQS,
  KEYWORDS,
  REPO_URL,
  SITE_DESCRIPTION,
  SITE_TITLE,
  SITE_URL,
  UPDATED,
  VERSION,
} from "@/lib/site";

const structuredData = {
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "WebSite",
      "@id": `${SITE_URL}/#website`,
      url: SITE_URL,
      name: "GIF",
      description: SITE_DESCRIPTION,
      inLanguage: "en",
    },
    {
      "@type": "SoftwareApplication",
      "@id": `${SITE_URL}/#software`,
      name: "GIF (Go Intelligent Fixer)",
      alternateName: ["GIF", "gif coding agent"],
      description: SITE_DESCRIPTION,
      url: SITE_URL,
      applicationCategory: "DeveloperApplication",
      applicationSubCategory: "AI coding agent",
      operatingSystem: "Windows, macOS, Linux",
      softwareVersion: VERSION,
      dateModified: UPDATED,
      license: `${REPO_URL}/blob/main/LICENSE`,
      downloadUrl: `${REPO_URL}/releases`,
      installUrl: `${SITE_URL}/#install`,
      sameAs: [REPO_URL],
      keywords: KEYWORDS.join(", "),
      programmingLanguage: "Go",
      featureList: [
        "Checkpoint before every file-changing tool call",
        "Six-level self-healing, cheapest first",
        "Sleep-time lesson consolidation between runs",
        "MCP client and server (stdio and streamable HTTP)",
        "28 model providers plus any OpenAI-compatible endpoint",
        "Local models through Ollama, vLLM, llama.cpp and LM Studio",
        "No telemetry; runs and lessons are plain files under .gif/",
        "Golden-task evaluation harness with ablations, a held-out split and a non-inferiority gate",
        "Gated self-improvement of skills, memory and playbook; held-out cards never trained on",
        "Optional auto-learn: local, model-free lesson consolidation after each run",
        "Editor integration over the Agent Client Protocol",
        "Optional sandboxed shell with network off, Docker/Podman container fallback",
        "Background subagents with worktree isolation and patch apply",
        "Tool Search defers extension schemas; run_code batches tool calls",
        "Self-update via gif update, verified against release checksums",
      ],
      offers: { "@type": "Offer", price: "0", priceCurrency: "USD" },
      author: { "@type": "Person", name: "KunjShah95", url: "https://github.com/KunjShah95" },
    },
    {
      "@type": "SoftwareSourceCode",
      "@id": `${SITE_URL}/#source`,
      name: "gif",
      codeRepository: REPO_URL,
      programmingLanguage: "Go",
      runtimePlatform: "Go 1.27+",
      license: `${REPO_URL}/blob/main/LICENSE`,
      targetProduct: { "@id": `${SITE_URL}/#software` },
    },
    {
      "@type": "FAQPage",
      "@id": `${SITE_URL}/#faq`,
      mainEntity: FAQS.map((item) => ({
        "@type": "Question",
        name: item.q,
        acceptedAnswer: { "@type": "Answer", text: item.a },
      })),
    },
    {
      "@type": "HowTo",
      "@id": `${SITE_URL}/#howto-install`,
      name: "How to install the GIF coding agent",
      totalTime: "PT2M",
      step: [
        {
          "@type": "HowToStep",
          name: "Install the binary",
          text: "Run go install github.com/KunjShah95/gif/cmd/gif@latest, or download a release binary and put it on your PATH.",
        },
        {
          "@type": "HowToStep",
          name: "Check your setup",
          text: "Run gif doctor to verify the provider, model, test command and terminal.",
        },
        {
          "@type": "HowToStep",
          name: "Start a session",
          text: "Run gif run -tui inside any repository, or add -provider ollama to use a local model.",
        },
      ],
    },
  ],
};

export default function Page() {
  return (
    <>
      <JsonLd data={structuredData} />
      <a className="skip" href="#main">
        Skip to content
      </a>
      <Nav />
      <main id="main">
        <span id="top" />
        <Hero />
        <What />
        <Healing />
        <Sleep />
        <Demo />
        <Providers />
        <Fit />
        <Benchmarks />
        <Install />
        <Faq />
      </main>
      <Footer />
    </>
  );
}

export const metadata = {
  title: { absolute: SITE_TITLE },
  alternates: { canonical: "/" },
};
