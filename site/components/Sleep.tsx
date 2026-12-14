"use client";

import { motion, type Variants } from "framer-motion";
import { sleepSteps } from "@/lib/data";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

const cycle: Variants = {
  hidden: {},
  show: { transition: { staggerChildren: 0.07, delayChildren: 0.1 } },
};

const step: Variants = {
  hidden: { opacity: 0, y: REVEAL_Y },
  show: { opacity: 1, y: 0, transition: { duration: REVEAL_S, ease: EASE } },
};

export function Sleep() {
  return (
    <section className="section" id="sleep">
      <div className="wrap">
        <SectionHead
          label="Sleep-time consolidation"
          title={
            <>
              Between runs, it <em>thinks it over.</em>
            </>
          }
          lede="The expensive reflection happens offline. GIF replays its traces, turns each failed step into a lesson, prunes the contradictions, re-indexes the code and probes itself, so the next run starts ahead. Run gif sleep by hand, or switch on auto_learn and the same consolidation happens locally after each run — no model calls."
        />

        <motion.ol
          className="cycle"
          variants={cycle}
          initial="hidden"
          whileInView="show"
          viewport={{ once: true, margin: "0px 0px -12% 0px" }}
        >
          {sleepSteps.map((entry) => (
            <motion.li key={entry.num} className="cycle-step" variants={step}>
              <span className="cycle-num">{entry.num}</span>
              <h3>{entry.title}</h3>
              <p>{entry.body}</p>
            </motion.li>
          ))}
        </motion.ol>
      </div>
    </section>
  );
}
