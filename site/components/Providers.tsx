"use client";

import { AnimatePresence, motion, useInView, useReducedMotion } from "framer-motion";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { providers } from "@/lib/data";
import { EASE } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

const CYCLE_MS = 2200;

const LOCAL_NOTES: Record<string, string> = {
  Ollama: "localhost server · no key needed",
  vLLM: "self-hosted server · key optional",
  "llama.cpp": "self-hosted server · key optional",
  "LM Studio": "localhost server · no key needed",
  LiteLLM: "local proxy · routes to any provider",
};

type Dest = {
  name: string;
  kind: "cloud" | "local" | "gateway" | "compatible";
  note: string;
  more?: boolean;
};

const DESTS: Dest[] = [
  ...providers.map<Dest>((name) => {
    const local = LOCAL_NOTES[name];
    if (name === "LiteLLM") return { name, kind: "gateway", note: local };
    if (local) return { name, kind: "local", note: local };
    return { name, kind: "cloud", note: "API key from env · not in gif.yaml" };
  }),
  {
    name: "+ any OpenAI-compatible endpoint",
    kind: "compatible",
    note: "base URL + model in config",
    more: true,
  },
];

const KIND_LABEL: Record<Dest["kind"], string> = {
  cloud: "cloud endpoint",
  local: "local endpoint",
  gateway: "gateway",
  compatible: "openai-compatible",
};

export function Providers() {
  const shellRef = useRef<HTMLDivElement>(null);
  const gridRef = useRef<HTMLDivElement>(null);
  const inView = useInView(shellRef, { amount: 0.2 });
  const reduce = useReducedMotion();
  const [active, setActive] = useState(0);
  const [auto, setAuto] = useState(true);
  const [hovering, setHovering] = useState(false);

  const cycling = auto && !reduce;

  // The router scans through its destinations while the console is on screen
  // and stops the moment a pointer or keyboard arrives.
  useEffect(() => {
    if (!cycling || hovering || !inView) return;
    const id = window.setInterval(() => {
      setActive((i) => (i + 1) % DESTS.length);
    }, CYCLE_MS);
    return () => window.clearInterval(id);
  }, [cycling, hovering, inView]);

  const pin = (index: number) => {
    setActive(index);
    setAuto(false);
  };

  const focusCell = (index: number) => {
    const cells = gridRef.current?.querySelectorAll<HTMLButtonElement>(".prov-cell");
    cells?.[index]?.focus();
  };

  const onCellKey = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const last = DESTS.length - 1;
    const el = gridRef.current;
    const cols = el
      ? getComputedStyle(el).gridTemplateColumns.split(" ").filter(Boolean).length || 1
      : 1;
    let next = index;
    if (event.key === "ArrowRight") next = index === last ? 0 : index + 1;
    else if (event.key === "ArrowLeft") next = index === 0 ? last : index - 1;
    else if (event.key === "ArrowDown") next = (index + cols) % DESTS.length;
    else if (event.key === "ArrowUp") next = (index - cols + DESTS.length * cols) % DESTS.length;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = last;
    else return;
    event.preventDefault();
    pin(next);
    focusCell(next);
  };

  const current = DESTS[active];

  return (
    <section className="section prov-section" id="providers">
      <div className="wrap">
        <SectionHead
          label="Providers"
          title={
            <>
              Any model, including <em>the one on your laptop.</em>
            </>
          }
          lede={
            <>
              One provider-agnostic client, 28 registered providers and any OpenAI-compatible
              endpoint. Keys stay out of <code>gif.yaml</code>.
            </>
          }
        />

        <div className="shell prov-shell">
          <div
            className={`window prov-window${cycling && !hovering ? "" : " is-held"}`}
            ref={shellRef}
          >
            <div className="prov-bar">
              <span className="prov-bar-title">
                <i aria-hidden="true" />
                provider router
              </span>
              <span className="prov-bar-hint">one client · keys stay out of gif.yaml</span>
              <button
                type="button"
                className="prov-auto"
                aria-pressed={cycling}
                onClick={() => setAuto((v) => !v)}
                title={cycling ? "Pause the auto-advance" : "Resume the auto-advance"}
              >
                <i aria-hidden="true" />
                {cycling ? "auto" : "paused"}
              </button>
            </div>

            <div className="prov-stage">
              <div className="prov-hub" aria-hidden="true">
                <span className="prov-hub-ring" />
                <span className="prov-hub-core">gif</span>
              </div>

              <div className="prov-wire" aria-hidden="true">
                <span className="prov-wire-line" />
                <span className="prov-packet p1" />
                <span className="prov-packet p2" />
              </div>

              <div className="prov-dest">
                <AnimatePresence mode="wait" initial={false}>
                  <motion.div
                    key={current.name}
                    className="prov-dest-in"
                    initial={{ opacity: 0, y: 8 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -8 }}
                    transition={{ duration: 0.24, ease: EASE }}
                  >
                    <span className={`prov-dest-kind is-${current.kind}`}>{current.kind}</span>
                    <strong className="prov-dest-name">{current.name}</strong>
                    <span className="prov-dest-note">{current.note}</span>
                  </motion.div>
                </AnimatePresence>
              </div>
            </div>

            <div
              className="prov-grid"
              ref={gridRef}
              role="group"
              aria-label="Model providers"
              onPointerEnter={() => setHovering(true)}
              onPointerLeave={() => setHovering(false)}
            >
              {DESTS.map((dest, index) => {
                const isActive = index === active;
                return (
                  <button
                    key={dest.name}
                    type="button"
                    className={`prov-cell${isActive ? " is-active" : ""}${dest.more ? " is-more" : ""}`}
                    aria-pressed={isActive}
                    title={`${dest.name} · ${dest.note}`}
                    onClick={() => pin(index)}
                    onFocus={() => pin(index)}
                    onKeyDown={(event) => onCellKey(event, index)}
                    onPointerEnter={(event) => {
                      if (event.pointerType === "mouse") setActive(index);
                    }}
                  >
                    <span className="prov-cell-name">{dest.name}</span>
                  </button>
                );
              })}
            </div>

            <div className="prov-log">
              <span className="prov-log-k">route</span>
              <span className="prov-log-stream">
                <AnimatePresence mode="wait" initial={false}>
                  <motion.code
                    key={current.name}
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -6 }}
                    transition={{ duration: 0.2, ease: EASE }}
                  >
                    {current.name} · {KIND_LABEL[current.kind]}
                  </motion.code>
                </AnimatePresence>
              </span>
              <span className="prov-log-count">
                {active + 1} / {DESTS.length}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
