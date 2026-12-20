"use client";

import { AnimatePresence, motion } from "framer-motion";
import { useEffect, useRef, useState } from "react";

const CMD = "go install github.com/KunjShah95/gif/cmd/gif@latest";

// Click-to-copy install line. The icon morphs copy → check in place; the
// button never changes size, so nothing moves under the cursor.
export function CopyInstall() {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => () => window.clearTimeout(timer.current), []);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(CMD);
      setCopied(true);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setCopied(false), 1800);
    } catch {
      setCopied(false);
    }
  };

  return (
    <button type="button" className="copy-install" onClick={copy} aria-label={`Copy install command: ${CMD}`}>
      <span className="copy-install-prompt" aria-hidden="true">
        $
      </span>
      <code>{CMD}</code>
      <span className="copy-install-icon" aria-hidden="true">
        <AnimatePresence mode="popLayout" initial={false}>
          {copied ? (
            <motion.svg
              key="ok"
              viewBox="0 0 16 16"
              initial={{ opacity: 0, scale: 0.6, filter: "blur(2px)" }}
              animate={{ opacity: 1, scale: 1, filter: "blur(0px)" }}
              exit={{ opacity: 0, scale: 0.6 }}
              transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
            >
              <path d="M3.5 8.5l3 3 6-7" />
            </motion.svg>
          ) : (
            <motion.svg
              key="copy"
              viewBox="0 0 16 16"
              initial={{ opacity: 0, scale: 0.6, filter: "blur(2px)" }}
              animate={{ opacity: 1, scale: 1, filter: "blur(0px)" }}
              exit={{ opacity: 0, scale: 0.6 }}
              transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
            >
              <rect x="5" y="5" width="8" height="8" rx="2" />
              <path d="M3 10.5V4.5A1.5 1.5 0 0 1 4.5 3h6" />
            </motion.svg>
          )}
        </AnimatePresence>
      </span>
      <span className="sr-only" aria-live="polite">
        {copied ? "Copied to clipboard" : ""}
      </span>
    </button>
  );
}
