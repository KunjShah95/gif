"use client";

import { useState } from "react";
import { Reveal } from "./Reveal";
import { SectionHead } from "./SectionHead";

const SHOTS: [string, string][] = [
  ["gif-tui-home.png", "Home: command palette, leader chords, quick-start prompt"],
  ["gif-tui-session.png", "Session: transcript, highlighted file views, run panel"],
  ["gif-tui-dialog.png", "Concurrent sessions, one in an isolated git worktree"],
  ["gif-tui-changes.png", "Changes tab: per-run diff review"],
  ["gif-tui-theme.png", "Theme picker, applied live"],
];

export function Demo() {
  const [loaded, setLoaded] = useState(false);

  return (
    <section className="section" id="demo">
      <div className="wrap">
        <SectionHead
          label="See it run"
          title={
            <>
              The real TUI, <em>unedited.</em>
            </>
          }
          lede="Compose a task and watch the transcript, with the TODO list and changed files beside the run instead of in another window."
        />

        <Reveal delay={0.08}>
          <figure className="shell">
            <div className={`demo-media${loaded ? " loaded" : ""}`}>
              {!loaded ? <span className="demo-skeleton" aria-hidden="true" /> : null}
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img
                src="/assets/gif-demo.gif"
                alt="Animated demo of the GIF terminal UI: typing a task, the run transcript with tool calls, and the session panel showing TODO and FILES."
                loading="lazy"
                onLoad={() => setLoaded(true)}
              />
            </div>
            <figcaption className="shell-note">
              <span>Bubble Tea TUI · OpenCode-style layout</span>
              <span>compose, run, session</span>
            </figcaption>
          </figure>
        </Reveal>

        <Reveal delay={0.12}>
          <div className="shots">
            {SHOTS.map(([src, cap]) => (
              <figure className="shell" key={src}>
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img src={`/docs/assets/${src}`} alt={cap} loading="lazy" />
                <figcaption className="shell-note">
                  <span>{cap}</span>
                </figcaption>
              </figure>
            ))}
          </div>
        </Reveal>
      </div>
    </section>
  );
}
