"use client";

import { useEffect, useRef, type PointerEvent } from "react";
import { motion, useReducedMotion, useScroll, useTransform } from "framer-motion";
import { EASE } from "@/lib/motion";
import { CopyInstall } from "./CopyInstall";
import { Terminal } from "./Terminal";

const rise = (delay: number) => ({
  initial: { opacity: 0, y: 16 },
  animate: { opacity: 1, y: 0 },
  transition: { duration: 0.8, delay, ease: EASE },
});

function Session() {
  return (
    <aside className="session" aria-label="Session panel (illustration)">
      <div className="session-block">
        <p className="session-h">Todo</p>
        <ul className="session-todo">
          <li className="done">Reproduce the handler</li>
          <li className="done">Patch the loop guard</li>
          <li className="now">Verify with the checker</li>
        </ul>
      </div>
      <div className="session-block">
        <p className="session-h">Files</p>
        <ul className="session-files">
          <li>
            <span>agent/loop.go</span>
            <span>
              <i className="add">+12</i> <i className="del">-3</i>
            </span>
          </li>
          <li>
            <span>agent/loop_test.go</span>
            <span>
              <i className="add">+4</i>
            </span>
          </li>
        </ul>
      </div>
      <div className="session-block">
        <p className="session-h">Healed</p>
        <p className="session-heal">Restored checkpoint 04 and re-planned</p>
      </div>
      <div className="session-block session-budget">
        <p className="session-h">Budget</p>
        <div className="budget-bar">
          <i style={{ width: "28%" }} />
        </div>
        <p className="session-meta">within the turn budget</p>
      </div>
    </aside>
  );
}

/*
  Hero backdrop: "Buttercream Hills" by Imageory (free image, imageory.in).
  https://imageory.in/image/a-tranquil-abstract-landscape-of-983331
  Stored locally so the page never hotlinks their CDN. Styling and effects
  live in globals.css and polish.css under "hero backdrop".
*/
const HERO_ART = {
  src: "/hero/buttercream-hills.webp",
  width: 1672,
  height: 941,
};

export function Hero() {
  const sectionRef = useRef<HTMLElement>(null);
  const bgRef = useRef<HTMLDivElement>(null);
  const frameRef = useRef(0);
  const reduce = useReducedMotion();

  // depth: the hills drift slower than the page and settle back as you scroll
  const { scrollYProgress } = useScroll({
    target: sectionRef,
    offset: ["start start", "end start"],
  });
  const artY = useTransform(scrollYProgress, [0, 1], ["-2.5%", "5%"]);
  const artScale = useTransform(scrollYProgress, [0, 1], [1.06, 1]);

  useEffect(() => () => cancelAnimationFrame(frameRef.current), []);

  // one rAF per frame: cursor position feeds the healing light and a small drift
  const onPointerMove = (e: PointerEvent<HTMLElement>) => {
    if (e.pointerType !== "mouse" || reduce) return;
    const bg = bgRef.current;
    if (!bg || frameRef.current) return;
    const rect = e.currentTarget.getBoundingClientRect();
    const clientX = e.clientX;
    const clientY = e.clientY;
    frameRef.current = requestAnimationFrame(() => {
      frameRef.current = 0;
      const x = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
      const y = Math.min(1, Math.max(0, (clientY - rect.top) / rect.height));
      bg.style.setProperty("--hero-mx", `${(x * 100).toFixed(1)}%`);
      bg.style.setProperty("--hero-my", `${(y * 100).toFixed(1)}%`);
      bg.style.setProperty("--hero-px", `${((x - 0.5) * -22).toFixed(1)}px`);
      bg.style.setProperty("--hero-py", `${((y - 0.5) * -12).toFixed(1)}px`);
    });
  };

  return (
    <section
      className="hero"
      id="hero"
      ref={sectionRef}
      onPointerMove={onPointerMove}
    >
      <div className="hero-bg" ref={bgRef} aria-hidden="true">
        <motion.div
          className="hero-art"
          style={reduce ? undefined : { y: artY }}
          initial={reduce ? false : { opacity: 0 }}
          animate={{ opacity: 1 }}
          transition={{ duration: 1.5, delay: 0.05, ease: EASE }}
        >
          <motion.div
            className="hero-art-scale"
            style={reduce ? undefined : { scale: artScale }}
          >
            <img
              className="hero-art-img"
              src={HERO_ART.src}
              alt=""
              width={HERO_ART.width}
              height={HERO_ART.height}
              decoding="async"
              fetchPriority="high"
            />
          </motion.div>
        </motion.div>
        <div className="hero-art-light" />
        <div className="hero-art-grain" />
        <div className="hero-bg-wash" />
        <div className="hero-bg-fade" />
      </div>

      <div className="wrap hero-wrap">
        <div className="hero-top">
          <div className="hero-title">
            <motion.p className="hero-kicker" {...rise(0)}>
              Open-source terminal agent
            </motion.p>
            <h1>
              <motion.span className="h-line" {...rise(0.06)}>
                The coding agent
              </motion.span>{" "}
              <motion.span className="h-line" {...rise(0.14)}>
                that <em>heals itself.</em>
              </motion.span>
            </h1>
          </div>

          <motion.div className="hero-side" {...rise(0.26)}>
            <p className="lede">
              GIF plans, edits, and runs your checks.
              <strong> It?s done only when the checker passes.</strong>
            </p>
            <div className="cta-row">
              <a className="btn btn-primary" href="#install">
                Install GIF
              </a>
              <a className="btn btn-secondary" href="https://github.com/KunjShah95/gif">
                View source
              </a>
            </div>
            <CopyInstall />
          </motion.div>
        </div>

        <motion.div
          className="shell hero-shell"
          initial={{ opacity: 0, y: 28 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 1, delay: 0.32, ease: EASE }}
        >
          <div className="window">
            <div className="window-bar" aria-hidden="true">
              <span className="window-title">~/gif ? interactive session</span>
              <span className="window-model">ollama ? qwen3.5-coder</span>
            </div>
            <div className="window-body">
              <Terminal />
              <Session />
            </div>
          </div>
          <p className="shell-note">
            Live demo. Try <kbd>gif doctor</kbd>, <kbd>gif providers</kbd> or <kbd>help</kbd>.
          </p>
        </motion.div>

        <ul className="facts" aria-label="At a glance">
          <li>
            <b>1</b> Go binary
          </li>
          <li>
            <b>28</b> providers
          </li>
          <li>
            <b>60</b> evals
          </li>
          <li>
            <b>0</b> telemetry
          </li>
        </ul>
      </div>
    </section>
  );
}
