"use client";

import { motion } from "framer-motion";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

const rows = [
  { agent: "GIF", model: "ornith-1.5:9b (local)", pass: "6/6", time: "25.0s avg", notes: "Checker feedback in-loop; 6/6 recovered" },
  { agent: "OpenCode", model: "ornith-1.5:9b (local)", pass: "6/6", time: "58.1s avg", notes: "External checker after exit; same 6 cards" },
  { agent: "GIF", model: "qwen3.5-coder (local)", pass: "10/12", time: "71.5s avg", notes: "12-card run; 1 fail was env-invalid (-race needs CGO)" },
];

const highlights = [
  { value: "6/6", label: "golden cards passed by GIF on local models" },
  { value: "10/12", label: "harder 12-card run on qwen3.5-coder" },
  { value: "25s", label: "average per card (GIF, ornith-1.5:9b)" },
  { value: "0", label: "telemetry; runs stay under .gif/" },
];

export function Benchmarks() {
  return (
    <section className="section" id="benchmarks">
      <div className="wrap">
        <SectionHead
          label="Benchmarks"
          title={
            <>
              Measured on real tasks, <em>not demos.</em>
            </>
          }
          lede="We run GIF against golden coding tasks with a real checker. A task passes only when the checker exits 0. The numbers below come from local-model runs on the same 6-card set used in our pi-vs-gif report, plus a harder 12-card expansion."
        />

        <div className="bench-grid">
          <div className="bench-stats">
            {highlights.map((h, i) => (
              <motion.div
                key={h.label}
                className="bench-stat"
                initial={{ opacity: 0, y: REVEAL_Y }}
                whileInView={{ opacity: 1, y: 0 }}
                viewport={{ once: true, margin: "0px 0px -10% 0px" }}
                transition={{ duration: REVEAL_S, delay: i * 0.05, ease: EASE }}
              >
                <strong>{h.value}</strong>
                <span>{h.label}</span>
              </motion.div>
            ))}
          </div>

          <motion.div
            className="bench-table-wrap"
            initial={{ opacity: 0, y: REVEAL_Y }}
            whileInView={{ opacity: 1, y: 0 }}
            viewport={{ once: true, margin: "0px 0px -8% 0px" }}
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
                  <tr key={`${r.agent}-${r.model}-${r.pass}`}>
                    <td className="bench-agent">{r.agent}</td>
                    <td>{r.model}</td>
                    <td className="bench-pass">{r.pass}</td>
                    <td>{r.time}</td>
                    <td className="bench-notes">{r.notes}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p className="bench-foot">
              Directional, n=6–12. GIF runs include in-loop checker feedback (the mechanism under test). OpenCode runs were checked after exit. Full reports: <code>docs/reports/</code>.
            </p>
          </motion.div>
        </div>
      </div>
    </section>
  );
}
