"use client";

import { motion } from "framer-motion";
import type { ReactNode } from "react";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";

export function Reveal({
  children,
  className,
  delay = 0,
}: {
  children: ReactNode;
  className?: string;
  delay?: number;
}) {
  return (
    <motion.div
      className={className}
      initial={{ opacity: 0, y: REVEAL_Y }}
      whileInView={{ opacity: 1, y: 0 }}
      viewport={{ once: true, margin: "0px 0px -8% 0px" }}
      transition={{ duration: REVEAL_S, delay, ease: EASE }}
    >
      {children}
    </motion.div>
  );
}
