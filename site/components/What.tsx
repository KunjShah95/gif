"use client";

import { useState } from "react";
import { AnimatePresence, motion } from "framer-motion";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

type Item = {
  id: string;
  title: string;
  short: string;
  detail: string;
  skill: string;
  tone: "mint" | "amber" | "sky" | "rose" | "ink";
  visual: React.ReactNode;
  className?: string;
};

const ITEMS: Item[] = [
  {
    id: "loop",
    title: "Loop until it works",
    short: "Plan. Edit. Test. Repeat.",
    detail: "GIF keeps going until the real checker passes ? not just when the model sounds confident.",
    skill: "Verifier loop",
    tone: "mint",
    className: "t-7",
    visual: (
      <div className="v-flow">
        <span className="chip on">plan</span>
        <span className="arrow" />
        <span className="chip">edit</span>
        <span className="arrow" />
        <span className="chip">test</span>
        <span className="arrow" />
        <span className="chip on">pass</span>
      </div>
    ),
  },
  {
    id: "heal",
    title: "Heals when it breaks",
    short: "Bad step? Roll back fast.",
    detail: "Every risky move gets a checkpoint. If something breaks, GIF restores and tries a smarter path.",
    skill: "Self-heal",
    tone: "amber",
    className: "t-5",
    visual: (
      <ol className="v-stack">
        <li>checkpoint saved</li>
        <li className="restore">bad edit ? restore</li>
        <li>retry with lesson</li>
      </ol>
    ),
  },
  {
    id: "local",
    title: "Runs in your terminal",
    short: "Local-first. One binary.",
    detail: "Runs where you work: your repo, your terminal, your tools. No heavy setup.",
    skill: "Local runtime",
    tone: "ink",
    className: "t-4",
    visual: (
      <div className="v-local">
        <code>$ gif run -tui</code>
        <span>local files</span>
        <span>your tools</span>
        <span className="v-local-ok">one Go binary</span>
      </div>
    ),
  },
  {
    id: "models",
    title: "Uses any model",
    short: "Cloud or local.",
    detail: "Pick the model that fits the job ? from local Ollama to frontier providers.",
    skill: "Model freedom",
    tone: "sky",
    className: "t-4",
    visual: (
      <div className="v-stat">
        <strong>28</strong>
        <span>model providers</span>
      </div>
    ),
  },
  {
    id: "learn",
    title: "Learns from runs",
    short: "Mistakes become memory.",
    detail: "Failed runs leave behind lessons, so the next run starts smarter.",
    skill: "Sleep & learn",
    tone: "rose",
    className: "t-4",
    visual: (
      <div className="v-lesson">
        <div className="v-lesson-top">
          <span>lesson saved</span>
          <span>used next time</span>
        </div>
        <p>?Run the narrow test first.?</p>
        <div className="v-meter">
          <i style={{ width: "78%" }} />
        </div>
      </div>
    ),
  },
];

function toneLabel(tone: Item["tone"]) {
  return { mint: "Verify", amber: "Recover", ink: "Run", sky: "Choose", rose: "Learn" }[tone];
}

export function What() {
  const [active, setActive] = useState(0);
  const current = ITEMS[active];

  return (
    <section className="section" id="what">
      <div className="wrap">
        <SectionHead
          label="What it does"
          title={
            <>
              Give it a task.
              <br />
              <em>It finishes the proof.</em>
            </>
          }
          lede="Click a skill to see how GIF actually works."
        />

        <div className="what-stage">
          <div className="what-stage-left">
            <p className="what-stage-kicker">
              <span className={`what-dot tone-${current.tone}`} />
              {toneLabel(current.tone)} / {current.skill}
            </p>
            <AnimatePresence mode="wait">
              <motion.div
                key={current.id}
                initial={{ opacity: 0, y: 14 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -10 }}
                transition={{ duration: 0.35, ease: EASE }}
              >
                <h3 className="what-stage-title">{current.title}</h3>
                <p className="what-stage-detail">{current.detail}</p>
              </motion.div>
            </AnimatePresence>
            <div className="what-stage-pills">
              {ITEMS.map((item, i) => (
                <button
                  key={item.id}
                  className={`what-pill ${i === active ? "active" : ""} tone-${item.tone}`}
                  onClick={() => setActive(i)}
                  aria-pressed={i === active}
                >
                  <span className="what-pill-dot" />
                  {item.skill}
                </button>
              ))}
            </div>
          </div>

          <div className={`what-stage-right tone-${current.tone}`}>
            <AnimatePresence mode="wait">
              <motion.div
                key={current.id}
                className="what-stage-visual"
                initial={{ opacity: 0, scale: 0.96, y: 10 }}
                animate={{ opacity: 1, scale: 1, y: 0 }}
                exit={{ opacity: 0, scale: 0.98, y: -8 }}
                transition={{ duration: 0.35, ease: EASE }}
              >
                <div className="what-stage-visual-inner">{current.visual}</div>
                <p className="what-stage-caption">{current.short}</p>
              </motion.div>
            </AnimatePresence>
          </div>
        </div>

        <div className="tiles what-tiles">
          {ITEMS.map((item, i) => (
            <motion.button
              key={item.id}
              type="button"
              className={`tile tile-btn ${item.className ?? ""} tone-${item.tone} ${i === active ? "is-active" : ""}`}
              onClick={() => setActive(i)}
              initial={{ opacity: 0, y: REVEAL_Y }}
              whileInView={{ opacity: 1, y: 0 }}
              viewport={{ once: true, margin: "0px 0px -8% 0px" }}
              transition={{ duration: REVEAL_S, delay: i * 0.04, ease: EASE }}
              aria-pressed={i === active}
            >
              <div className="tile-media" aria-hidden="true">
                <div className="tile-glow" />
                {item.visual}
              </div>
              <div className="tile-cap">
                <span className="tile-skill">{item.skill}</span>
                <h3>{item.title}</h3>
                <p>{item.short}</p>
              </div>
            </motion.button>
          ))}
        </div>
      </div>
    </section>
  );
}
