"use client";

import { AnimatePresence, motion, useMotionValueEvent, useScroll } from "framer-motion";
import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import { BrandMark } from "./BrandMark";

// Resizable floating navbar (Aceternity pattern, rebuilt on this site's tokens):
// full-width bar at the top of the page; past 80px it springs into a narrower
// floating pill with blur and a shadow-as-border. A shared-layout pill slides
// under the hovered link. Below 920px the same pill holds a toggle and a sheet.

const links = [
  { href: "/#what", label: "Features" },
  { href: "/#heal", label: "Self-healing" },
  { href: "/#providers", label: "Providers" },
  { href: "/#benchmarks", label: "Benchmarks" },
  { href: "/docs", label: "Docs" },
];

const sectionIds = ["what", "heal", "providers", "benchmarks"];
const SHRINK_AT = 80;
const SPRING = { type: "spring", stiffness: 260, damping: 34, mass: 0.8 } as const;
const EASE_OUT: [number, number, number, number] = [0.22, 1, 0.36, 1];

export function Nav() {
  const { scrollY } = useScroll();
  const pathname = usePathname();
  const [floating, setFloating] = useState(false);
  const [hovered, setHovered] = useState<number | null>(null);
  const [activeSection, setActiveSection] = useState("");
  const [open, setOpen] = useState(false);

  useMotionValueEvent(scrollY, "change", (value) => {
    setFloating(value > SHRINK_AT);
  });

  useEffect(() => {
    setOpen(false);
  }, [pathname]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  useEffect(() => {
    if (pathname !== "/") return;
    const sections = sectionIds
      .map((id) => document.getElementById(id))
      .filter((node): node is HTMLElement => Boolean(node));

    const observer = new IntersectionObserver(
      (entries) => {
        entries.forEach((entry) => {
          if (entry.isIntersecting) setActiveSection(`/#${entry.target.id}`);
        });
      },
      { rootMargin: "-25% 0px -60% 0px" },
    );

    sections.forEach((section) => observer.observe(section));
    return () => observer.disconnect();
  }, [pathname]);

  const isActive = (href: string) =>
    href === "/docs" ? pathname.startsWith("/docs") : pathname === "/" && activeSection === href;

  const compact = floating || open;

  return (
    <header className="rnav">
      <motion.div
        className={`rnav-body${compact ? " is-floating" : ""}`}
        initial={false}
        animate={{ maxWidth: floating ? 880 : 1200, y: floating ? 10 : 0 }}
        transition={SPRING}
      >
        <div className="rnav-row">
          <a className="rnav-brand" href="/" aria-label="GIF home">
            <BrandMark />
            <span className="rnav-word">gif</span>
          </a>

          <nav className="rnav-links" aria-label="Primary" onMouseLeave={() => setHovered(null)}>
            {links.map((link, i) => {
              const active = isActive(link.href);
              return (
                <a
                  key={link.href}
                  href={link.href}
                  className={active ? "is-active" : undefined}
                  aria-current={active ? "page" : undefined}
                  onMouseEnter={() => setHovered(i)}
                  onFocus={() => setHovered(i)}
                  onBlur={() => setHovered(null)}
                >
                  {hovered === i ? (
                    <motion.span
                      layoutId="rnav-hover"
                      className="rnav-pill"
                      aria-hidden="true"
                      transition={{ type: "spring", stiffness: 420, damping: 34 }}
                    />
                  ) : null}
                  <span className="rnav-label">{link.label}</span>
                </a>
              );
            })}
          </nav>

          <div className="rnav-actions">
            <a className="rnav-gh" href="https://github.com/KunjShah95/gif">
              GitHub
            </a>
            <a className="btn btn-primary btn-sm" href="/#install">
              Install
            </a>
            <button
              type="button"
              className="rnav-toggle"
              aria-expanded={open}
              aria-controls="rnav-sheet"
              aria-label={open ? "Close menu" : "Open menu"}
              onClick={() => setOpen((value) => !value)}
            >
              <span />
              <span />
            </button>
          </div>
        </div>

        <AnimatePresence initial={false}>
          {open ? (
            <motion.nav
              id="rnav-sheet"
              key="sheet"
              className="rnav-sheet"
              aria-label="Mobile"
              initial={{ opacity: 0, y: -6, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1, transition: { duration: 0.22, ease: EASE_OUT } }}
              exit={{ opacity: 0, y: -4, scale: 0.98, transition: { duration: 0.15, ease: EASE_OUT } }}
            >
              {links.map((link, i) => (
                <motion.a
                  key={link.href}
                  href={link.href}
                  className={isActive(link.href) ? "is-active" : undefined}
                  onClick={() => setOpen(false)}
                  initial={{ opacity: 0, y: 4 }}
                  animate={{ opacity: 1, y: 0 }}
                  transition={{ duration: 0.2, delay: 0.04 + i * 0.03, ease: EASE_OUT }}
                >
                  {link.label}
                  <span aria-hidden="true">→</span>
                </motion.a>
              ))}
              <div className="rnav-sheet-cta">
                <a className="btn btn-secondary" href="https://github.com/KunjShah95/gif">
                  GitHub
                </a>
                <a className="btn btn-primary" href="/#install" onClick={() => setOpen(false)}>
                  Install GIF
                </a>
              </div>
            </motion.nav>
          ) : null}
        </AnimatePresence>
      </motion.div>
    </header>
  );
}
