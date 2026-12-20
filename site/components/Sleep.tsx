"use client";

import { AnimatePresence, motion, useInView, useReducedMotion } from "framer-motion";
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { sleepSteps } from "@/lib/data";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

const CYCLE_MS = 3800;

const RULES: { title: string; body: ReactNode; icon: string }[] = [
  {
    title: "Runs offline, locally",
    body: (
      <>
        <code>gif sleep</code> walks your traces in <code>.gif/runs</code>. <code>auto_learn</code> runs the same
        pass after each run. No model calls.
      </>
    ),
    icon: "M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5Z",
  },
  {
    title: "Evidence stays attached",
    body: "Each lesson keeps its pattern, its source run and its evidence, and counts once per run, so re-running sleep never inflates it.",
    icon: "M7 4h7l4 4v12H7zM14 4v4h4M10 13h5M10 17h4",
  },
  {
    title: "Nothing silent",
    body: "Sleep never touches model weights or rewrites your code. Anything it proposes is a logged, reversible diff a human approves.",
    icon: "M12 4l7 3v5c0 4.4-2.9 7.4-7 8.5C7.9 19.4 5 16.4 5 12V7zM9.5 12.2l1.8 1.8 3.4-3.7",
  },
];

/* One small loop per phase: what that step does to the night's evidence. */
function SleepVisual({ index }: { index: number }) {
  switch (index) {
    case 0:
      return (
        <div className="sv sv-replay">
          <div className="sv-lines">
            <span className="sv-trace r1">
              <i />
              run 7c2a · fail
            </span>
            <span className="sv-trace r2">
              <i />
              run 41b9 · fail
            </span>
            <span className="sv-trace r3">
              <i />
              run e0d4 · fail
            </span>
            <span className="sv-scan" />
          </div>
          <div className="sv-foot">
            <span className="sv-code">events.jsonl</span>
            <span className="sv-ok">431 read</span>
          </div>
        </div>
      );
    case 1:
      return (
        <div className="sv sv-extract">
          <span className="sv-x fail">✕ FAIL loop_test.go:118</span>
          <span className="sv-x lesson">pattern · test-failure</span>
          <span className="sv-x fix">fix · run go test -short</span>
        </div>
      );
    case 2:
      return (
        <div className="sv sv-merge">
          <div className="sv-dups">
            <span className="sv-dup d1">same</span>
            <span className="sv-dup d2">same</span>
            <span className="sv-dup d3">same</span>
            <span className="sv-merged">merged ×3</span>
          </div>
          <div className="sv-foot">
            <span className="sv-stale">1 stale lesson</span>
            <span className="sv-code">pruned</span>
          </div>
        </div>
      );
    case 3:
      return (
        <div className="sv sv-index">
          <div className="sv-files">
            <span className="sv-file f1">
              <i>agent/loop.go</i>
              <b>✓</b>
            </span>
            <span className="sv-file f2">
              <i>agent/plan.go</i>
              <b>✓</b>
            </span>
            <span className="sv-file f3">
              <i>heal/lessons.go</i>
              <b>✓</b>
            </span>
          </div>
          <div className="sv-meter">
            <i />
          </div>
        </div>
      );
    case 4:
      return (
        <div className="sv sv-probe">
          <div className="sv-probes">
            <span className="sv-dot p1">1</span>
            <span className="sv-dot p2">2</span>
            <span className="sv-dot p3">3</span>
          </div>
          <div className="sv-foot">
            <span className="sv-code">self-tests</span>
            <span className="sv-ok">3/3 · Δ +2</span>
          </div>
        </div>
      );
    default:
      return (
        <div className="sv sv-report">
          <span className="sv-rline r1">+2 lessons added</span>
          <span className="sv-rline r2">1 pruned · 14 files indexed</span>
          <span className="sv-rline r3">probe 3/3 · top 5 queued</span>
        </div>
      );
  }
}

export function Sleep() {
  const cycleRef = useRef<HTMLOListElement>(null);
  const inView = useInView(cycleRef, { amount: 0.3 });
  const reduce = useReducedMotion();
  const [active, setActive] = useState(0);
  const [auto, setAuto] = useState(true);
  const [hovering, setHovering] = useState(false);

  const cycling = auto && !reduce;

  // The night loop advances on its own while on screen and yields at the
  // first sign of a pointer or keyboard, the same way the heal ladder does.
  useEffect(() => {
    if (!cycling || hovering || !inView) return;
    const id = window.setInterval(() => {
      setActive((i) => (i + 1) % sleepSteps.length);
    }, CYCLE_MS);
    return () => window.clearInterval(id);
  }, [cycling, hovering, inView]);

  const pin = (index: number) => {
    setActive(index);
    setAuto(false);
  };

  const focusStep = (index: number) => {
    const buttons = cycleRef.current?.querySelectorAll<HTMLButtonElement>(".sleep-step-btn");
    buttons?.[index]?.focus();
  };

  const onStepKey = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const last = sleepSteps.length - 1;
    let next = index;
    if (event.key === "ArrowRight" || event.key === "ArrowDown") next = index === last ? 0 : index + 1;
    else if (event.key === "ArrowLeft" || event.key === "ArrowUp") next = index === 0 ? last : index - 1;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = last;
    else return;
    event.preventDefault();
    pin(next);
    focusStep(next);
  };

  const current = sleepSteps[active];

  return (
    <section className="section sleep-section" id="sleep">
      <div className="wrap">
        <SectionHead
          label="Sleep-time consolidation"
          title={
            <>
              Between runs, it <em>thinks it over.</em>
            </>
          }
          lede={
            <>
              GIF learns offline, after the run. It replays failures into lessons and consolidates locally (
              <code>gif sleep</code> or <code>auto_learn</code>), no model calls.
            </>
          }
        />

        <motion.ul
          className="sleep-rules"
          initial="hidden"
          whileInView="show"
          viewport={{ once: true, margin: "0px 0px -10% 0px" }}
          variants={{ hidden: {}, show: { transition: { staggerChildren: 0.07 } } }}
        >
          {RULES.map((rule) => (
            <motion.li
              key={rule.title}
              className="sleep-rule"
              data-glow
              variants={{
                hidden: { opacity: 0, y: REVEAL_Y },
                show: { opacity: 1, y: 0, transition: { duration: REVEAL_S, ease: EASE } },
              }}
            >
              <span className="sleep-rule-icon" aria-hidden="true">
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

        <div className="shell sleep-shell">
          <div className={`window sleep-window${cycling && !hovering ? "" : " is-held"}`}>
            <div className="sleep-aurora" aria-hidden="true">
              <i />
              <i />
              <i />
            </div>

            <div className="sleep-bar">
              <span className="sleep-bar-title">
                <i aria-hidden="true" />
                sleep cycle
              </span>
              <span className="sleep-bar-hint">gif sleep · auto_learn · no model calls</span>
              <button
                type="button"
                className="sleep-auto"
                aria-pressed={cycling}
                onClick={() => setAuto((v) => !v)}
                title={cycling ? "Pause the auto-advance" : "Resume the auto-advance"}
              >
                <i aria-hidden="true" />
                {cycling ? "auto" : "paused"}
              </button>
            </div>

            <ol
              className="sleep-cycle"
              ref={cycleRef}
              onPointerEnter={() => setHovering(true)}
              onPointerLeave={() => setHovering(false)}
            >
              {sleepSteps.map((step, index) => {
                const isActive = index === active;
                return (
                  <motion.li
                    key={step.num}
                    className={`sleep-step${isActive ? " is-active" : ""}`}
                    data-glow
                    initial={{ opacity: 0, y: REVEAL_Y }}
                    whileInView={{ opacity: 1, y: 0 }}
                    viewport={{ once: true, margin: "0px 0px -8% 0px" }}
                    transition={{ duration: REVEAL_S, delay: (index % 3) * 0.05 + Math.floor(index / 3) * 0.08, ease: EASE }}
                    onPointerEnter={(event) => {
                      if (event.pointerType === "mouse") setActive(index);
                    }}
                  >
                    <div className="sleep-step-top">
                      <span className="sleep-step-num">{step.num}</span>
                      <span className="sleep-tag">{step.tag}</span>
                    </div>

                    <h3>
                      <button
                        type="button"
                        className="sleep-step-btn"
                        aria-pressed={isActive}
                        onClick={() => pin(index)}
                        onFocus={() => pin(index)}
                        onKeyDown={(event) => onStepKey(event, index)}
                      >
                        {step.title}
                      </button>
                    </h3>
                    <p className="sleep-step-body">{step.body}</p>

                    <div className="sleep-step-visual" aria-hidden="true">
                      <SleepVisual index={index} />
                    </div>
                  </motion.li>
                );
              })}
            </ol>

            <div className="sleep-log">
              <span className="sleep-log-k">sleep report</span>
              <span className="sleep-log-stream">
                <AnimatePresence mode="wait" initial={false}>
                  <motion.code
                    key={current.num}
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -6 }}
                    transition={{ duration: 0.22, ease: EASE }}
                  >
                    {current.log}
                  </motion.code>
                </AnimatePresence>
              </span>
              <span className="sleep-log-count">
                {active + 1} / {sleepSteps.length}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
