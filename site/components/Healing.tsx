"use client";

import { AnimatePresence, motion, useInView, useReducedMotion, useScroll, useSpring } from "framer-motion";
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { healingLevels } from "@/lib/data";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

const CYCLE_MS = 3600;

const RULES: { title: string; body: ReactNode; icon: string }[] = [
  {
    title: "Cheapest first",
    body: "Model turns are spent only when an error needs reasoning. A 429 costs zero tokens.",
    icon: "M4 19h4v-4h4v-4h4V7h4",
  },
  {
    title: "Logged, not magic",
    body: (
      <>
        Every heal lands in the run store as a <code>heal</code> event, so you can audit what happened and why.
      </>
    ),
    icon: "M5 7h14M5 12h14M5 17h9M3 7h.01M3 12h.01M3 17h.01",
  },
  {
    title: "Ablatable",
    body: (
      <>
        <code>--ablate no-heal</code> switches the ladder off, so its contribution is measured, not assumed.
      </>
    ),
    icon: "M4 8h9M17 8h3M4 16h3M11 16h9M15 8a2 2 0 1 1-4 0 2 2 0 0 1 4 0ZM9 16a2 2 0 1 1-4 0 2 2 0 0 1 4 0Z",
  },
];

/* One small loop per rung: what that level actually does to the failure. */
function LevelVisual({ index }: { index: number }) {
  switch (index) {
    case 0:
      return (
        <div className="hv hv-retry">
          <div className="hv-row">
            <span className="hv-cell r1">
              <i />
              try 1
            </span>
            <span className="hv-cell r2">
              <i />
              try 2
            </span>
            <span className="hv-cell r3">
              <i />
              try 3
            </span>
          </div>
          <div className="hv-foot">
            <span className="hv-code">429 rate_limited</span>
            <span className="hv-ok">ok</span>
          </div>
        </div>
      );
    case 1:
      return (
        <div className="hv hv-recover">
          <span className="hv-ln err">tool error · file not found</span>
          <span className="hv-ln hint">hint · try agent/loop.go</span>
          <span className="hv-ln win">next turn · corrected</span>
        </div>
      );
    case 2:
      return (
        <div className="hv hv-reflect">
          <div className="hv-dial">
            <span className="hv-dial-arc" />
            <span className="hv-dial-n">3×</span>
          </div>
          <div className="hv-stack">
            <span className="hv-ln s1">critic · diagnose</span>
            <span className="hv-ln s2">revise the plan</span>
            <span className="hv-ln s3">retry the step</span>
          </div>
        </div>
      );
    case 3:
      return (
        <div className="hv hv-rewind">
          <div className="hv-track">
            <i className="hv-t t1" />
            <i className="hv-t t2" />
            <i className="hv-t t3" />
            <i className="hv-t t4" />
            <i className="hv-t t5" />
            <span className="hv-cur" />
          </div>
          <div className="hv-foot">
            <span className="hv-bad">bad edit</span>
            <span className="hv-good">ckpt 04</span>
          </div>
        </div>
      );
    case 4:
      return (
        <div className="hv hv-switch">
          <span className="hv-opt a">A · patch the handler</span>
          <span className="hv-opt b">B · rewrite the parser</span>
        </div>
      );
    default:
      return (
        <div className="hv hv-handoff">
          <span className="hv-h done">
            <i>✓</i>done · 2 of 3 steps
          </span>
          <span className="hv-h rem">
            <i>•</i>remaining · verify the fix
          </span>
          <span className="hv-h blk">
            <i>!</i>blocker · missing API key
          </span>
        </div>
      );
  }
}

export function Healing() {
  const ladderRef = useRef<HTMLOListElement>(null);
  const inView = useInView(ladderRef, { amount: 0.3 });
  const reduce = useReducedMotion();
  const [active, setActive] = useState(0);
  const [auto, setAuto] = useState(true);
  const [hovering, setHovering] = useState(false);

  const cycling = auto && !reduce;

  const { scrollYProgress } = useScroll({
    target: ladderRef,
    offset: ["start 0.8", "end 0.55"],
  });
  const scaleY = useSpring(scrollYProgress, { stiffness: 90, damping: 26, restDelta: 0.001 });

  // Advance on its own while the ladder is on screen, and pause the moment a
  // pointer or keyboard lands on it so the visitor is always in control.
  useEffect(() => {
    if (!cycling || hovering || !inView) return;
    const id = window.setInterval(() => {
      setActive((i) => (i + 1) % healingLevels.length);
    }, CYCLE_MS);
    return () => window.clearInterval(id);
  }, [cycling, hovering, inView]);

  const pin = (index: number) => {
    setActive(index);
    setAuto(false);
  };

  const focusRung = (index: number) => {
    const buttons = ladderRef.current?.querySelectorAll<HTMLButtonElement>(".heal-rung-btn");
    buttons?.[index]?.focus();
  };

  const onRungKey = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const last = healingLevels.length - 1;
    let next = index;
    if (event.key === "ArrowDown" || event.key === "ArrowRight") next = index === last ? 0 : index + 1;
    else if (event.key === "ArrowUp" || event.key === "ArrowLeft") next = index === 0 ? last : index - 1;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = last;
    else return;
    event.preventDefault();
    pin(next);
    focusRung(next);
  };

  const current = healingLevels[active];

  return (
    <section className="section heal-section" id="heal">
      <div className="wrap">
        <SectionHead
          label="Self-healing"
          title={
            <>
              Six ways to recover, <em>cheapest first.</em>
            </>
          }
          lede="A network blip should not cost a model turn, and a wrong plan should not cost your afternoon. Each level is logged, and each can be switched off in an ablation."
        />

        <motion.ul
          className="heal-rules"
          initial="hidden"
          whileInView="show"
          viewport={{ once: true, margin: "0px 0px -10% 0px" }}
          variants={{ hidden: {}, show: { transition: { staggerChildren: 0.07 } } }}
        >
          {RULES.map((rule) => (
            <motion.li
              key={rule.title}
              className="heal-rule"
              data-glow
              variants={{
                hidden: { opacity: 0, y: REVEAL_Y },
                show: { opacity: 1, y: 0, transition: { duration: REVEAL_S, ease: EASE } },
              }}
            >
              <span className="heal-rule-icon" aria-hidden="true">
                <svg viewBox="0 0 24 24">
                  <path d={rule.icon} />
                </svg>
              </span>
              <div>
                <h3>{rule.title}</h3>
                <p>{rule.body}</p>
              </div>
            </motion.li>
          ))}
        </motion.ul>

        <div className="shell heal-shell">
          <div className="window heal-window">
            <div className="heal-bar">
              <span className="heal-bar-title">
                <i aria-hidden="true" />
                self-healing ladder
              </span>
              <span className="heal-bar-hint">hover a rung to inspect</span>
              <button
                type="button"
                className="heal-auto"
                aria-pressed={cycling}
                onClick={() => setAuto((v) => !v)}
                title={cycling ? "Pause the auto-advance" : "Resume the auto-advance"}
              >
                <i aria-hidden="true" />
                {cycling ? "auto" : "paused"}
              </button>
            </div>

            <ol
              className="heal-ladder"
              ref={ladderRef}
              onPointerEnter={() => setHovering(true)}
              onPointerLeave={() => setHovering(false)}
            >
              <motion.span
                className="heal-rail-line"
                style={{ scaleY }}
                aria-hidden="true"
              />
              {healingLevels.map((level, index) => {
                const isActive = index === active;
                const isDone = index < active;
                return (
                  <motion.li
                    key={level.level}
                    className={`heal-rung${isActive ? " is-active" : ""}${isDone ? " is-done" : ""}`}
                    initial={{ opacity: 0, y: REVEAL_Y }}
                    whileInView={{ opacity: 1, y: 0 }}
                    viewport={{ once: true, margin: "0px 0px -10% 0px" }}
                    transition={{ duration: REVEAL_S, delay: index * 0.04, ease: EASE }}
                    onPointerEnter={(event) => {
                      if (event.pointerType === "mouse") setActive(index);
                    }}
                  >
                    <span className="heal-rung-node" aria-hidden="true">
                      {level.level}
                    </span>

                    <div className="heal-rung-main">
                      <h3>
                        <button
                          type="button"
                          className="heal-rung-btn"
                          aria-pressed={isActive}
                          onClick={() => pin(index)}
                          onFocus={() => pin(index)}
                          onKeyDown={(event) => onRungKey(event, index)}
                        >
                          {level.title}
                        </button>
                      </h3>
                      <p className="heal-rung-body">{level.body}</p>
                      <div className="heal-rung-meta">
                        <span className="heal-tag">{level.tag}</span>
                        <span className="heal-fire">fires on {level.trigger}</span>
                      </div>
                      <p className="heal-rung-next">
                        <span aria-hidden="true">↳</span> {level.next}
                      </p>
                    </div>

                    <div className="heal-rung-visual" aria-hidden="true">
                      <LevelVisual index={index} />
                    </div>
                  </motion.li>
                );
              })}
            </ol>

            <div className="heal-log">
              <span className="heal-log-k">run store</span>
              <span className="heal-log-stream">
                <AnimatePresence mode="wait" initial={false}>
                  <motion.code
                    key={current.level}
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -6 }}
                    transition={{ duration: 0.22, ease: EASE }}
                  >
                    {current.log}
                  </motion.code>
                </AnimatePresence>
              </span>
              <span className="heal-log-count">
                {active + 1} / {healingLevels.length}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
