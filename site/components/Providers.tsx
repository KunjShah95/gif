"use client";

import { motion, type Variants } from "framer-motion";
import { providers } from "@/lib/data";
import { SectionHead } from "./SectionHead";

const EASE: [number, number, number, number] = [0.16, 1, 0.3, 1];

const grid: Variants = {
  hidden: {},
  show: { transition: { staggerChildren: 0.02 } },
};

const cell: Variants = {
  hidden: { opacity: 0 },
  show: { opacity: 1, transition: { duration: 0.5, ease: EASE } },
};

export function Providers() {
  return (
    <section className="section" id="providers">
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

        <motion.ul
          className="provider-grid"
          variants={grid}
          initial="hidden"
          whileInView="show"
          viewport={{ once: true, margin: "0px 0px -10% 0px" }}
        >
          {providers.map((provider) => (
            <motion.li key={provider} variants={cell}>
              {provider}
            </motion.li>
          ))}
          <motion.li className="more" variants={cell}>
            + any OpenAI-compatible endpoint
          </motion.li>
        </motion.ul>
      </div>
    </section>
  );
}
