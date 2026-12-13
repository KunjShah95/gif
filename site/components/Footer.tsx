import { BrandMark } from "./BrandMark";

const repo = "https://github.com/KunjShah95/gif";

export function Footer() {
  return (
    <footer className="footer">
      <div className="wrap">
        <div className="footer-cta">
          <h2>
            Point it at a failing test <em>and watch.</em>
          </h2>
          <div className="cta-row">
            <a className="btn btn-primary" href="/#install">
              Install GIF
            </a>
            <a className="btn btn-secondary" href="/docs">
              Read the docs
            </a>
          </div>
        </div>

        <div className="footer-grid">
          <div className="footer-brand">
            <a className="brand" href="/" aria-label="GIF home">
              <BrandMark />
              <span className="brand-word">gif</span>
            </a>
            <p>Go Intelligent Fixer. A self-healing, MCP-native coding agent, built in Go from the loop up.</p>
          </div>

          <nav className="footer-col" aria-label="Product">
            <h4>Product</h4>
            <a href="/#what">What it does</a>
            <a href="/#heal">Self-healing</a>
            <a href="/#sleep">Sleep cycle</a>
            <a href="/#providers">Providers</a>
            <a href="/#compare">Where it fits</a>
            <a href="/#faq">FAQ</a>
          </nav>

          <nav className="footer-col" aria-label="Documentation">
            <h4>Docs</h4>
            <a href="/docs">All documents</a>
            <a href="/docs/21-install-and-run">Install and run</a>
            <a href="/docs/03-hld">Architecture</a>
            <a href="/docs/09-evaluation-and-observability">Evaluations</a>
            <a href="/docs/34-local-model-benchmarks">Local model benchmarks</a>
          </nav>

          <nav className="footer-col" aria-label="Elsewhere">
            <h4>Elsewhere</h4>
            <a href={repo}>GitHub</a>
            <a href={`${repo}/releases`}>Releases</a>
            <a href={`${repo}/blob/main/LICENSE`}>MIT License</a>
          </nav>
        </div>

        <div className="footer-bottom">
          <span>© 2026 GIF</span>
          <span>No telemetry. Local by default.</span>
        </div>

        <div className="footer-mark" aria-hidden="true">
          gif
        </div>
      </div>
    </footer>
  );
}
