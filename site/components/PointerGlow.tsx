"use client";

import { useEffect } from "react";

// One delegated listener drives the cursor light on every surface that opts in
// with [data-glow] or a known card class. It writes --mx/--my on the hovered
// surface only, inside one rAF, so nothing re-renders and nothing shifts.
const SELECTOR = "[data-glow], .tile, .bench-stat, .cycle-step";

export function PointerGlow() {
  useEffect(() => {
    if (window.matchMedia("(hover: none)").matches) return;
    let frame = 0;
    let last: PointerEvent | null = null;

    const apply = () => {
      frame = 0;
      if (!last) return;
      const target = (last.target as Element | null)?.closest<HTMLElement>(SELECTOR);
      if (!target) return;
      const r = target.getBoundingClientRect();
      target.style.setProperty("--mx", `${last.clientX - r.left}px`);
      target.style.setProperty("--my", `${last.clientY - r.top}px`);
    };

    const onMove = (e: PointerEvent) => {
      last = e;
      if (!frame) frame = requestAnimationFrame(apply);
    };

    document.addEventListener("pointermove", onMove, { passive: true });
    return () => {
      document.removeEventListener("pointermove", onMove);
      if (frame) cancelAnimationFrame(frame);
    };
  }, []);

  return null;
}
