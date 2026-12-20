"use client";

import { useEffect, useRef, useState } from "react";
import { AnimatePresence, motion } from "framer-motion";
import { FAQS } from "@/lib/site";
import { SectionHead } from "./SectionHead";

function PlusIcon({ open }: { open: boolean }) {
  return (
    <span className={`faq-icon ${open ? "open" : ""}`} aria-hidden="true">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8">
        <path d="M12 5v14M5 12h14" />
      </svg>
    </span>
  );
}

function DashedFrame() {
  return (
    <div className="faq-dashes" aria-hidden="true">
      <span className="faq-dash top" />
      <span className="faq-dash bottom" />
      <span className="faq-dash left" />
      <span className="faq-dash right" />
    </div>
  );
}

export function Faq() {
  const [openIndex, setOpenIndex] = useState<number | null>(0);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    function onDown(e: MouseEvent) {
      if (!rootRef.current?.contains(e.target as Node)) setOpenIndex(null);
    }
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, []);

  return (
    <section className="section" id="faq">
      <div className="wrap">
        <SectionHead
          label="Questions"
          title={
            <>
              Clear answers.
              <br />
              <em>No noise.</em>
            </>
          }
          lede="The important things, explained simply."
        />

        <div className="faq-shell" ref={rootRef}>
          <div className="faq-list">
            {FAQS.map((item, i) => {
              const open = openIndex === i;
              return (
                <div key={item.q} className={`faq-item ${open ? "is-open" : ""}`}>
                  {open ? <DashedFrame /> : null}
                  <button
                    className="faq-q"
                    aria-expanded={open}
                    aria-controls={`faq-a-${i}`}
                    id={`faq-q-${i}`}
                    onClick={() => setOpenIndex(open ? null : i)}
                  >
                    <span className="faq-q-text">{item.q}</span>
                    <PlusIcon open={open} />
                  </button>
                  <AnimatePresence initial={false}>
                    {open ? (
                      <motion.div
                        id={`faq-a-${i}`}
                        role="region"
                        aria-labelledby={`faq-q-${i}`}
                        className="faq-a"
                        initial={{ height: 0, opacity: 0 }}
                        animate={{ height: "auto", opacity: 1 }}
                        exit={{ height: 0, opacity: 0 }}
                        transition={{ duration: 0.28, ease: [0.16, 1, 0.3, 1] }}
                      >
                        <div className="faq-a-inner">
                          <p>{item.a}</p>
                        </div>
                      </motion.div>
                    ) : null}
                  </AnimatePresence>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </section>
  );
}
