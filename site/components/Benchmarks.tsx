"use client";

import { motion, useInView, useReducedMotion } from "framer-motion";
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

type Row = {
  agent: string;
  model: string;
  got: number;
  total: number;
  timeSec: number;
  time: string;
  notes: string;
  gif: boolean;
};

const rows: Row[] = [
  {
    agent: "GIF",
    model: "ornith-1.5:9b (local)",
    got: 6,
    total: 6,
    timeSec: 25.0,
    time: "25.0s avg",
    notes: "Checker feedback in-loop; 6/6 recovered",
    gif: true,
  },
  {
    agent: "OpenCode",
    model: "ornith-1.5:9b (local)",
    got: 6,
    total: 6,
    timeSec: 58.1,
    time: "58.1s avg",
    notes: "External checker after exit; same 6 cards",
    gif: false,
  },
  {
    agent: "GIF",
    model: "qwen3.5-coder (local)",
    got: 10,
    total: 12,
    timeSec: 71.5,
    time: "71.5s avg",
    notes: "12-card run; 1 fail was env-invalid (-race needs CGO)",
    gif: true,
  },
];

const MAX_TIME = 71.5;

/* Counts up to the real number when the stat scrolls into view. Server
   renders and reduced-motion users see the final figure immediately. */
function CountUp({ to, suffix = "" }: { to: number; suffix?: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  const inView = useInView(ref, { once: true, amount: 0.6 });
  const reduce = useReducedMotion();
  const [val, setVal] = useState(to);

  useEffect(() => {
    if (!inView) return;
    if (reduce) {
      setVal(to);
      return;
    }
    let raf = 0;
    let start: number | null = null;
    const duration = 900;
    setVal(0);
    const tick = (t: number) => {
      if (start === null) start = t;
      const p = Math.min(1, (t - start) / duration);
      const eased = 1 - Math.pow(1 - p, 3);
      setVal(Math.round(to * eased));
      if (p < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [inView, reduce, to]);

  return (
    <span ref={ref} className="bench-num">
      {val}
      {suffix}
    </span>
  );
}

function Pips({ total, ok, delay = 140 }: { total: number; ok?: number; delay?: number }) {
  const good = ok ?? total;
  return (
    <span className="bench-pips" aria-hidden="true">
      {Array.from({ length: total }, (_, i) => (
        <i
          key={i}
          className={i < good ? "ok" : "miss"}
          style={{ "--i": i, "--pd": `${delay}ms` } as CSSProperties}
        />
      ))}
    </span>
  );
}

const highlights = [
  { value: "6/6", label: "golden cards passed by GIF on local models" },
  { value: "10/12", label: "harder 12-card run on qwen3.5-coder" },
  { value: "25s", label: "average per card (GIF, ornith-1.5:9b)" },
  { value: "0", label: "telemetry; runs stay under .gif/" },
];

export function Benchmarks() {
  const windowRef = useRef<HTMLDivElement>(null);
  const live = useInView(windowRef, { once: true, amount: 0.2 });

  return (
    <section className="section bench-section" id="benchmarks">
      <div className="wrap">
        <SectionHead
          label="Benchmarks"
          title={
            <>
              Measured on real tasks, <em>not demos.</em>
            </>
          }
          lede="Every task is checked by a real test, not the model's claim. Same 6-task suite, same budget -- pass means the checker exited 0."
        />

        <div className="shell bench-shell">
          <div
            className={`window bench-window${live ? " is-live" : ""}`}
            ref={windowRef}
          >
            <div className="bench-bar">
              <span className="bench-bar-title">
                <i aria-hidden="true" />
                benchmarks · golden tasks
              </span>
              <span className="bench-bar-hint">same suite · same budget · checker exit 0</span>
              <span className="bench-bar-meta">n = 6–12</span>
            </div>

            <div className="bench-grid">
              <div className="bench-stats">
                {highlights.map((h, i) => (
                  <motion.div
                    key={h.label}
                    className="bench-stat"
                    initial={{ opacity: 0, y: REVEAL_Y }}
                    whileInView={{ opacity: 1, y: 0 }}
                    viewport={{ once: true, margin: "0px 0px -6% 0px" }}
                    transition={{ duration: REVEAL_S, delay: i * 0.06, ease: EASE }}
                  >
                    {i === 0 && (
                      <>
                        <span className="bench-stat-k">golden suite</span>
                        <strong>
                          <CountUp to={6} />
                          <em>/</em>
                          <CountUp to={6} />
                        </strong>
                        <span className="bench-stat-label">{h.label}</span>
                        <div className="bm">
                          <Pips total={6} />
                          <span className="bm-note">ornith-1.5:9b · local</span>
                        </div>
                      </>
                    )}
                    {i === 1 && (
                      <>
                        <span className="bench-stat-k">harder run</span>
                        <strong>
                          <CountUp to={10} />
                          <em>/</em>
                          <CountUp to={12} />
                        </strong>
                        <span className="bench-stat-label">{h.label}</span>
                        <div className="bm">
                          <Pips total={12} ok={10} />
                          <span className="bm-note">1 miss was env-invalid</span>
                        </div>
                      </>
                    )}
                    {i === 2 && (
                      <>
                        <span className="bench-stat-k">per card</span>
                        <strong>
                          <CountUp to={25} suffix="s" />
                        </strong>
                        <span className="bench-stat-label">{h.label}</span>
                        <div className="bm bm-speed">
                          <div className="bm-speed-row">
                            <span className="bm-speed-k">gif</span>
                            <div className="bm-speed-bar">
                              <i style={{ "--w": "43%" } as CSSProperties} />
                            </div>
                            <b>25.0s</b>
                          </div>
                          <div className="bm-speed-row is-base">
                            <span className="bm-speed-k">opencode</span>
                            <div className="bm-speed-bar">
                              <i style={{ "--w": "100%" } as CSSProperties} />
                            </div>
                            <b>58.1s</b>
                          </div>
                        </div>
                      </>
                    )}
                    {i === 3 && (
                      <>
                        <span className="bench-stat-k">egress</span>
                        <strong>0</strong>
                        <span className="bench-stat-label">{h.label}</span>
                        <div className="bm bm-zero-wrap">
                          <div className="bm-zero">
                            <span className="bm-zero-node">gif</span>
                            <span className="bm-zero-wire">
                              <i />
                            </span>
                            <span className="bm-zero-x">✕</span>
                            <span className="bm-zero-node dim">cloud</span>
                          </div>
                          <span className="bm-note">0 bytes out · plain files under .gif/</span>
                        </div>
                      </>
                    )}
                  </motion.div>
                ))}
              </div>

              <motion.div
                className="bench-table-wrap"
                initial={{ opacity: 0, y: REVEAL_Y }}
                whileInView={{ opacity: 1, y: 0 }}
                viewport={{ once: true, margin: "0px 0px -6% 0px" }}
                transition={{ duration: REVEAL_S, delay: 0.1, ease: EASE }}
              >
                <table className="bench-table">
                  <thead>
                    <tr>
                      <th>Agent</th>
                      <th>Model</th>
                      <th>Pass rate</th>
                      <th>Time</th>
                      <th>Notes</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r) => (
                      <tr
                        key={`${r.agent}-${r.model}-${r.total}`}
                        className={`bench-row${r.gif ? " is-gif" : " is-base"}`}
                      >
                        <td className="bench-agent">
                          <span className={`bench-badge${r.gif ? "" : " alt"}`}>{r.agent}</span>
                        </td>
                        <td className="bench-model">{r.model}</td>
                        <td className="bench-pass">
                          <div className="bench-pass-in">
                            <span className="bench-pass-val">
                              <b>{r.got}</b>/{r.total}
                            </span>
                            <Pips total={r.total} ok={r.got} delay={220} />
                          </div>
                        </td>
                        <td className="bench-time">
                          <span className="bench-time-val">{r.time}</span>
                          <div className="bench-time-bar">
                            <i
                              style={
                                {
                                  "--w": `${Math.round((r.timeSec / MAX_TIME) * 100)}%`,
                                } as CSSProperties
                              }
                            />
                          </div>
                        </td>
                        <td className="bench-notes">{r.notes}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <p className="bench-foot">
                  Directional, n=6–12. GIF runs include in-loop checker feedback (the mechanism under
                  test). OpenCode runs were checked after exit. Full reports:{" "}
                  <code>docs/reports/</code>.
                </p>
              </motion.div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
