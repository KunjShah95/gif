"use client";

import { AnimatePresence, motion } from "framer-motion";
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { installTabs } from "@/lib/data";
import { Reveal } from "./Reveal";
import { SectionHead } from "./SectionHead";

export function Install() {
  const [active, setActive] = useState(installTabs[0].id);
  const [copied, setCopied] = useState(false);
  const copyTimer = useRef<number | null>(null);

  const tab = installTabs.find((entry) => entry.id === active) ?? installTabs[0];

  const code = useMemo(
    () =>
      tab.lines
        .map((line) => line.map((segment) => segment.text).join(""))
        .join("\n"),
    [tab],
  );

  useEffect(
    () => () => {
      if (copyTimer.current) window.clearTimeout(copyTimer.current);
    },
    [],
  );

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code.trim());
      setCopied(true);
    } catch {
      setCopied(false);
    }
    if (copyTimer.current) window.clearTimeout(copyTimer.current);
    copyTimer.current = window.setTimeout(() => setCopied(false), 1800);
  };

  const onTabKeyDown = (event: KeyboardEvent, index: number) => {
    if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return;
    event.preventDefault();
    const next =
      installTabs[
        (index + (event.key === "ArrowRight" ? 1 : installTabs.length - 1)) % installTabs.length
      ];
    setActive(next.id);
    document.getElementById(`tab-${next.id}`)?.focus();
  };

  return (
    <section className="section" id="install">
      <div className="wrap">
        <SectionHead
          label="Install"
          title={
            <>
              One binary, <em>no runtime.</em>
            </>
          }
          lede="No Node, no Python, no virtualenv. Grab a release for Windows, macOS or Linux, or build it with Go 1.27+. Already installed? gif update installs the latest release in place after verifying its checksum."
        />

        <Reveal delay={0.08} className="shell install-shell">
          <div className="install-card">
            <div className="tabs" role="tablist" aria-label="Install methods">
              {installTabs.map((entry, index) => (
                <button
                  key={entry.id}
                  id={`tab-${entry.id}`}
                  type="button"
                  role="tab"
                  aria-selected={entry.id === tab.id}
                  aria-controls={`panel-${entry.id}`}
                  tabIndex={entry.id === tab.id ? 0 : -1}
                  className={`tab${entry.id === tab.id ? " active" : ""}`}
                  onClick={() => setActive(entry.id)}
                  onKeyDown={(event) => onTabKeyDown(event, index)}
                >
                  {entry.label}
                  {entry.id === tab.id ? (
                    <motion.span
                      layoutId="tab-underline"
                      className="tab-underline"
                      transition={{ type: "spring", stiffness: 420, damping: 34 }}
                    />
                  ) : null}
                </button>
              ))}
              <button type="button" className="copy" onClick={copy}>
                <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
                  <rect
                    x="5.5"
                    y="5.5"
                    width="8"
                    height="8"
                    rx="1.5"
                    stroke="currentColor"
                    strokeWidth="1.3"
                  />
                  <path
                    d="M10.5 5.5v-1a1.5 1.5 0 0 0-1.5-1.5H4.5A1.5 1.5 0 0 0 3 4.5V9a1.5 1.5 0 0 0 1.5 1.5h1"
                    stroke="currentColor"
                    strokeWidth="1.3"
                  />
                </svg>
                <span aria-live="polite">{copied ? "Copied" : "Copy"}</span>
              </button>
            </div>

            <AnimatePresence mode="wait" initial={false}>
              <motion.div
                key={tab.id}
                id={`panel-${tab.id}`}
                role="tabpanel"
                aria-labelledby={`tab-${tab.id}`}
                initial={{ opacity: 0, y: 8 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -8 }}
                transition={{ duration: 0.22, ease: "easeOut" }}
              >
                <div className="code-panel">
                  <pre>
                    {tab.lines.map((line, index) => (
                      <span className="code-line" key={index}>
                        {line.length
                          ? line.map((segment, segmentIndex) => (
                              <span key={segmentIndex} className={segment.tone}>
                                {segment.text}
                              </span>
                            ))
                          : "\u00a0"}
                      </span>
                    ))}
                  </pre>
                </div>
              </motion.div>
            </AnimatePresence>

            <div className="install-foot">
              <span>
                <b>{tab.foot.left.split(" · ")[0]}</b>
                {tab.foot.left.includes(" · ")
                  ? ` · ${tab.foot.left.split(" · ").slice(1).join(" · ")}`
                  : ""}
              </span>
              <span>{tab.foot.right}</span>
            </div>
          </div>
        </Reveal>
      </div>
    </section>
  );
}
