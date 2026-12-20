"use client";

import { useEffect, useRef, useState } from "react";
import { Reveal } from "./Reveal";
import { SectionHead } from "./SectionHead";

const SHOTS: [string, string][] = [
  ["gif-tui-home.png", "Home: command palette, leader chords, quick-start prompt"],
  ["gif-tui-session.png", "Session: transcript, highlighted file views, run panel"],
  ["gif-tui-dialog.png", "Concurrent sessions, one in an isolated git worktree"],
  ["gif-tui-changes.png", "Changes tab: per-run diff review"],
  ["gif-tui-theme.png", "Theme picker, applied live"],
];

const DEMO_PHASES = [
  { id: "compose", label: "Compose", time: 0 },
  { id: "run", label: "Run", time: 1.6 },
  { id: "session", label: "Session", time: 4.0 },
] as const;

const VIDEO_SRC = "/docs/assets/gif-demo.mp4";
const GIF_FALLBACK_SRC = "/assets/gif-demo.gif";
const POSTER_SRC = "/assets/gif-demo-poster.png";

export function Demo() {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [useFallback, setUseFallback] = useState(false);
  const [isPlaying, setIsPlaying] = useState(false);
  const [hasError, setHasError] = useState(false);
  const [progress, setProgress] = useState(0);
  const [activePhase, setActivePhase] = useState<string>("compose");
  const [imgLoaded, setImgLoaded] = useState(false);
  const fallbackImgRef = useRef<HTMLImageElement | null>(null);

  useEffect(() => {
    if (useFallback) {
      const img = fallbackImgRef.current;
      if (img && img.complete && img.naturalWidth > 0) {
        setImgLoaded(true);
      }
      return;
    }

    const video = videoRef.current;
    if (!video) return;

    const prefersReduced =
      typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    const syncFromVideo = () => {
      setIsPlaying(!video.paused && !video.ended);
      if (video.duration && Number.isFinite(video.duration)) {
        const t = video.currentTime;
        setProgress(Math.min(1, Math.max(0, t / video.duration)));
        if (t >= 3.8) setActivePhase("session");
        else if (t >= 1.5) setActivePhase("run");
        else setActivePhase("compose");
      }
    };

    if (video.readyState >= 2) {
      syncFromVideo();
    }

    if (!prefersReduced) {
      const playPromise = video.play();
      if (playPromise && typeof playPromise.then === "function") {
        playPromise
          .then(() => setIsPlaying(true))
          .catch(() => {
            // Autoplay blocked by browser policy; keep poster visible with Play control
            setIsPlaying(false);
          });
      }
    }

    video.addEventListener("loadeddata", syncFromVideo);
    video.addEventListener("canplay", syncFromVideo);
    video.addEventListener("play", syncFromVideo);
    video.addEventListener("pause", syncFromVideo);
    video.addEventListener("timeupdate", syncFromVideo);

    return () => {
      video.removeEventListener("loadeddata", syncFromVideo);
      video.removeEventListener("canplay", syncFromVideo);
      video.removeEventListener("play", syncFromVideo);
      video.removeEventListener("pause", syncFromVideo);
      video.removeEventListener("timeupdate", syncFromVideo);
    };
  }, [useFallback]);

  const togglePlay = () => {
    const video = videoRef.current;
    if (!video) return;
    if (video.paused || video.ended) {
      const p = video.play();
      if (p && typeof p.catch === "function") {
        p.catch(() => {
          setUseFallback(true);
        });
      }
    } else {
      video.pause();
    }
  };

  const restart = () => {
    const video = videoRef.current;
    if (!video) return;
    video.currentTime = 0;
    setProgress(0);
    setActivePhase("compose");
    const p = video.play();
    if (p && typeof p.catch === "function") {
      p.catch(() => setIsPlaying(false));
    }
  };

  const jumpTo = (time: number, id: string) => {
    const video = videoRef.current;
    if (!video) return;
    video.currentTime = time;
    setActivePhase(id);
    if (video.duration && Number.isFinite(video.duration)) {
      setProgress(Math.min(1, Math.max(0, time / video.duration)));
    }
    if (video.paused) {
      const p = video.play();
      if (p && typeof p.catch === "function") {
        p.catch(() => setIsPlaying(false));
      }
    }
  };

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
          <figure className="shell demo-shell">
            <div className={`demo-media${useFallback ? (imgLoaded ? " loaded" : "") : " loaded is-video"}`}>
              {!useFallback ? (
                <video
                  ref={videoRef}
                  className="demo-video"
                  src={VIDEO_SRC}
                  poster={POSTER_SRC}
                  autoPlay
                  loop
                  muted
                  playsInline
                  preload="auto"
                  aria-label="Animated demo of the GIF terminal UI: typing a task, the run transcript with tool calls, and the session panel showing TODO and FILES."
                  onError={() => {
                    setUseFallback(true);
                  }}
                />
              ) : (
                /* eslint-disable-next-line @next/next/no-img-element */
                <img
                  ref={fallbackImgRef}
                  src={hasError ? POSTER_SRC : GIF_FALLBACK_SRC}
                  alt="Animated demo of the GIF terminal UI: typing a task, the run transcript with tool calls, and the session panel showing TODO and FILES."
                  loading="eager"
                  decoding="async"
                  onLoad={() => setImgLoaded(true)}
                  onError={() => {
                    setHasError(true);
                    setImgLoaded(true);
                  }}
                />
              )}

              {!useFallback ? (
                <div className="demo-progress" aria-hidden="true">
                  <span style={{ transform: `scaleX(${progress})` }} />
                </div>
              ) : null}
            </div>

            <figcaption className="shell-note demo-note">
              <span className="demo-note-meta">
                Bubble Tea TUI · OpenCode-style layout
              </span>

              {!useFallback ? (
                <div className="demo-controls" aria-label="Demo playback controls">
                  <div className="demo-phases" role="group" aria-label="Jump to demo step">
                    {DEMO_PHASES.map((phase, idx) => (
                      <button
                        key={phase.id}
                        type="button"
                        className={`demo-phase${activePhase === phase.id ? " is-active" : ""}`}
                        onClick={() => jumpTo(phase.time, phase.id)}
                        aria-pressed={activePhase === phase.id}
                      >
                        <span className="demo-phase-num">0{idx + 1}</span>
                        {phase.label}
                      </button>
                    ))}
                  </div>
                  <div className="demo-actions">
                    <button
                      type="button"
                      className="demo-btn"
                      onClick={togglePlay}
                      aria-label={isPlaying ? "Pause demo video" : "Play demo video"}
                    >
                      {isPlaying ? "Pause" : "Play"}
                    </button>
                    <button
                      type="button"
                      className="demo-btn"
                      onClick={restart}
                      aria-label="Replay demo video"
                    >
                      Replay
                    </button>
                  </div>
                </div>
              ) : (
                <span>compose, run, session</span>
              )}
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
