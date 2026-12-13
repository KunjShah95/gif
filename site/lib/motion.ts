// Shared motion presets (Manu Arora cheat sheet, tuned to the framed-paper
// tokens): one ease-out everywhere, section reveals travel 10px in 0.55s.
// The hero keeps its slower premium timing inline; everything else is instant
// and quiet. Only transform/opacity animate, per DESIGN.md.

export const EASE: [number, number, number, number] = [0.16, 1, 0.3, 1];

export const REVEAL_Y = 10;
export const REVEAL_S = 0.55;
