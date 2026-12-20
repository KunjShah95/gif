import Link from "next/link";

export default function NotFound() {
  return (
    <main className="notfound">
      <p className="notfound-code">404</p>
      <h1>
        This path <em>does not exist.</em>
      </h1>
      <p className="section-lede">
        The page you are looking for was moved, renamed, or never shipped.
      </p>
      <div className="cta-row">
        <Link className="btn btn-primary" href="/">
          Back to GIF
        </Link>
        <Link className="btn btn-secondary" href="/docs">
          Browse the docs
        </Link>
      </div>
    </main>
  );
}
