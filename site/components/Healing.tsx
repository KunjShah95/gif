"use client";

import { motion, useScroll, useSpring } from "framer-motion";
import { useRef } from "react";
import { healingLevels } from "@/lib/data";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

export function Healing() {
  const ladderRef = useRef<HTMLOListElement>(null);
  const { scrollYProgress } = useScroll({
    target: ladderRef,
    offset: ["start 0.8", "end 0.55"],
  });
  const scaleY = useSpring(scrollYProgress, { stiffness: 90, damping: 26, restDelta: 0.001 });

  return (
    <section className="section" id="heal">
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

        <ol className="ladder" ref={ladderRef}>
          <motion.span className="ladder-line" style={{ scaleY }} aria-hidden="true" />
          {healingLevels.map((level, index) => (
            <motion.li
              key={level.level}
              className="rung"
              initial={{ opacity: 0, y: REVEAL_Y }}
              whileInView={{ opacity: 1, y: 0 }}
              viewport={{ once: true, margin: "0px 0px -10% 0px" }}
              transition={{ duration: REVEAL_S, delay: index * 0.04, ease: EASE }}
            >
              <span className="rung-lvl">{level.level}</span>
              <div>
                <h3>{level.title}</h3>
                <p>{level.body}</p>
              </div>
            </motion.li>
          ))}
        </ol>
      </div>
    </section>
  );
}
