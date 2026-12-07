"use client";

import { motion } from "framer-motion";
import { Terminal } from "./Terminal";

const EASE: [number, number, number, number] = [0.16, 1, 0.3, 1];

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
              <i className="add">+12</i> <i className="del">−3</i>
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
        <p className="session-heal">
          Restored checkpoint 04 and re-planned
        </p>
      </div>
      <div className="session-block session-budget">
        <p className="session-h">Budget</p>
        <div className="budget-bar">
          <i style={{ width: "28%" }} />
        </div>
        <p className="session-meta">14.2k of 50k tok · $0.03</p>
      </div>
    </aside>
  );
}

export function Hero() {
  return (
    <section className="hero" id="hero">
      <div className="wrap">
        <div className="hero-top">
          <div className="hero-title">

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
              GIF is an open-source AI coding agent for your terminal, written from scratch in Go. It
              plans, edits, runs your tests, and when a run goes wrong it restores a checkpoint and
              tries again from what it learned.
            </p>
            <div className="cta-row">
              <a className="btn btn-primary" href="#install">
                Install GIF
              </a>
              <a className="btn btn-secondary" href="https://github.com/KunjShah95/gif">
                View source
              </a>
            </div>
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
              <span className="dots">
                <i />
                <i />
                <i />
              </span>
              <span className="window-title">~/gif · interactive session</span>
              <span className="window-model">ollama · qwen3.5-coder</span>
            </div>
            <div className="window-body">
              <Terminal />
              <Session />
            </div>
          </div>
          <p className="shell-note">
            This terminal works. Try <kbd>gif doctor</kbd>, <kbd>gif providers</kbd> or{" "}
            <kbd>help</kbd>.
          </p>
        </motion.div>

        <ul className="facts" aria-label="At a glance">
          <li>
            <b>1</b> static binary
          </li>
          <li>
            <b>28</b> model providers
          </li>
          <li>
            <b>6</b> levels of recovery
          </li>
          <li>
            <b>0</b> telemetry
          </li>
        </ul>
      </div>
    </section>
  );
}
