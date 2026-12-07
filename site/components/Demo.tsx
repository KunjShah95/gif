"use client";

import { useState } from "react";
import { Reveal } from "./Reveal";
import { SectionHead } from "./SectionHead";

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
              <span>gif 0.11 · Bubble Tea TUI</span>
              <span>compose, run, session</span>
            </figcaption>
          </figure>
        </Reveal>
      </div>
    </section>
  );
}
