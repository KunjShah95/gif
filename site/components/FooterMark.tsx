"use client";

import { useEffect, useRef, useState } from "react";

const LETTERS = ["g", "i", "f"] as const;

export function FooterMark() {
  const stageRef = useRef<HTMLDivElement | null>(null);
  const layersRef = useRef<HTMLDivElement | null>(null);
  const pulseTimerRef = useRef<number | null>(null);
  const [hovering, setHovering] = useState(false);
  const [pulsing, setPulsing] = useState(false);
  const [pulseCount, setPulseCount] = useState(0);

  useEffect(() => {
    return () => {
      if (pulseTimerRef.current !== null) {
        window.clearTimeout(pulseTimerRef.current);
      }
    };
  }, []);

  const updatePointer = (clientX: number, clientY: number) => {
    const el = stageRef.current;
    const layers = layersRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (rect.width === 0 || rect.height === 0) return;

    const x = clientX - rect.left;
    const y = clientY - rect.top;
    const nx = (x / rect.width) * 2 - 1;
    const ny = (y / rect.height) * 2 - 1;

    el.style.setProperty("--hx", `${x}px`);
    el.style.setProperty("--hy", `${y}px`);
    el.style.setProperty("--tilt-x", `${(-ny * 4.5).toFixed(2)}deg`);
    el.style.setProperty("--tilt-y", `${(nx * 5.5).toFixed(2)}deg`);
    el.style.setProperty("--shift-x", `${(nx * 9).toFixed(1)}px`);

    if (layers) {
      const lr = layers.getBoundingClientRect();
      el.style.setProperty("--fx", `${clientX - lr.left}px`);
      el.style.setProperty("--fy", `${clientY - lr.top}px`);
    }
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.pointerType === "touch") return;
    updatePointer(e.clientX, e.clientY);
  };

  const handlePointerEnter = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.pointerType === "touch") return;
    setHovering(true);
    updatePointer(e.clientX, e.clientY);
  };

  const handlePointerLeave = () => {
    setHovering(false);
    const el = stageRef.current;
    if (!el) return;
    el.style.setProperty("--tilt-x", "0deg");
    el.style.setProperty("--tilt-y", "0deg");
    el.style.setProperty("--shift-x", "0px");
  };

  const triggerPulse = () => {
    if (pulseTimerRef.current !== null) {
      window.clearTimeout(pulseTimerRef.current);
    }
    setPulsing(false);
    setPulseCount((c) => c + 1);
    requestAnimationFrame(() => {
      setPulsing(true);
      pulseTimerRef.current = window.setTimeout(() => {
        setPulsing(false);
      }, 1500);
    });
  };

  return (
    <div
      ref={stageRef}
      className={`footer-mark-stage${hovering ? " is-hover" : ""}${pulsing ? " is-pulsing" : ""}`}
      onPointerEnter={handlePointerEnter}
      onPointerMove={handlePointerMove}
      onPointerLeave={handlePointerLeave}
      onClick={triggerPulse}
      role="presentation"
      title="Click to run a heal pulse"
    >
      <div className="footer-mark-grid" aria-hidden="true" />
      <div className="footer-mark-halo" aria-hidden="true" />
      <span className="footer-mark-tick tl" aria-hidden="true">+</span>
      <span className="footer-mark-tick tr" aria-hidden="true">+</span>
      <span className="footer-mark-tick bl" aria-hidden="true">+</span>
      <span className="footer-mark-tick br" aria-hidden="true">+</span>

      <div className="footer-mark-perspective" aria-hidden="true">
        <div
          ref={layersRef}
          className="footer-mark-layers"
          key={pulseCount}
        >
          {/* Layer 1: Architectural offset blueprint shadow */}
          <span className="footer-mark-layer footer-mark-echo">
            {LETTERS.map((ch, i) => (
              <span key={ch} style={{ ["--i" as string]: i }}>{ch}</span>
            ))}
          </span>

          {/* Layer 2: Outlined ink stroke + subtle ambient shimmer */}
          <span className="footer-mark-layer footer-mark-stroke">
            {LETTERS.map((ch, i) => (
              <span key={ch} style={{ ["--i" as string]: i }}>{ch}</span>
            ))}
          </span>

          {/* Layer 3: Cursor-tracked mint-to-ink spotlight fill */}
          <span className="footer-mark-layer footer-mark-spot">
            {LETTERS.map((ch, i) => (
              <span key={ch} style={{ ["--i" as string]: i }}>{ch}</span>
            ))}
          </span>

          {/* Layer 4: Horizontal heal scanline on click */}
          <span className="footer-mark-scan" />
        </div>
      </div>

      <div className="footer-mark-meta" aria-hidden="true">
        <span className="footer-mark-dot" />
        <span>
          {pulsing
            ? "check passed · 0 errors · local first"
            : "go intelligent fixer · click wordmark to pulse"}
        </span>
      </div>
    </div>
  );
}
