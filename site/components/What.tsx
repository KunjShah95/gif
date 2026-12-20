"use client";

import { motion } from "framer-motion";
import type { ReactNode } from "react";
import { EASE, REVEAL_S, REVEAL_Y } from "@/lib/motion";
import { SectionHead } from "./SectionHead";

function Tile({
  className,
  title,
  delay = 0,
  children,
  visual,
}: {
  className?: string;
  title: string;
  delay?: number;
  children: ReactNode;
  visual: ReactNode;
}) {
  return (
    <motion.article
      className={`tile ${className ?? ""}`}
      initial={{ opacity: 0, y: REVEAL_Y }}
      whileInView={{ opacity: 1, y: 0 }}
      viewport={{ once: true, margin: "0px 0px -8% 0px" }}
      transition={{ duration: REVEAL_S, delay, ease: EASE }}
    >
      <div className="tile-media" aria-hidden="true">
        {visual}
      </div>
      <div className="tile-cap">
        <h3>{title}</h3>
        <p>{children}</p>
      </div>
    </motion.article>
  );
}

export function What() {
  return (
    <section className="section" id="what">
      <div className="wrap">
        <SectionHead
          label="What it does"
          title={
            <>
              The harness <em>is</em> the product.
            </>
          }
          lede="GIF is the loop, the tools, the recovery, and the evaluation harness, written in Go. Every mechanism is measured against the same golden tasks, so a new feature has to earn its place by making runs pass more often, faster, or for fewer tokens."
        />

        <div className="tiles">
          <Tile
            className="t-7"
            title="The loop, with receipts"
            visual={
              <div className="v-flow">
                <span className="chip on">plan</span>
                <span className="arrow" />
                <span className="chip">act</span>
                <span className="arrow" />
                <span className="chip">verify</span>
                <span className="arrow" />
                <span className="chip">reflect</span>
              </div>
            }
          >
            ReAct by default, plan-and-execute with <code>-plan</code>, and a reflection pass when a
            step fails. Every turn lands in a replayable transcript.
          </Tile>

          <Tile
            className="t-5"
            title="MCP in both directions"
            delay={0.06}
            visual={
              <div className="v-mcp">
                <span className="node">external servers</span>
                <span className="link" />
                <span className="node core">gif</span>
                <span className="link" />
                <span className="node">your editor</span>
              </div>
            }
          >
            It consumes MCP tool servers and ships its own. Plugins from <code>gif.yaml</code> join
            the same tool interface.
          </Tile>

          <Tile
            className="t-4"
            title="Checkpoint before every write"
            visual={
              <ol className="v-stack">
                <li>checkpoint 03</li>
                <li>checkpoint 04</li>
                <li className="restore">restore 04 · re-plan</li>
                <li className="dim">checkpoint 05</li>
              </ol>
            }
          >
            Each mutating tool call snapshots the workspace first, so a bad edit costs one call to
            undo.
          </Tile>

          <Tile
            className="t-8"
            title="It sleeps on its failures"
            delay={0.06}
            visual={
              <div className="v-lesson">
                <div className="v-lesson-top">
                  <span>lesson · loop-guard</span>
                  <span>reinforced · kept</span>
                </div>
                <p>
                  “<code>go test</code> times out in this repo. Target the package and pass{" "}
                  <code>-short</code>.”
                </p>
                <div className="v-meter">
                  <i style={{ width: "78%" }} />
                </div>
              </div>
            }
          >
            Between tasks it replays old traces into lessons, decays the ones that stopped working,
            and feeds the good ones into your next run.
          </Tile>

          <Tile
            className="t-4"
            title="Any model you like"
            visual={
              <div className="v-stat">
                <strong>28</strong>
                <span>providers behind one client</span>
              </div>
            }
          >
            Frontier, open-weight or local, chosen per role without touching the harness.
          </Tile>

          <Tile
            className="t-4"
            title="Stays on your machine"
            delay={0.06}
            visual={
              <div className="v-local">
                <code>$ gif privacy</code>
                <span>sessions · .gif/ plain jsonl</span>
                <span>traces · .gif/ plain jsonl</span>
                <span>lessons · .gif/ plain files</span>
                <span className="v-local-ok">nothing leaves except model calls</span>
              </div>
            }
          >
            Runs, traces, checkpoints and lessons are plain files under <code>.gif/</code> in your
            workspace, and one command shows exactly what can leave.
          </Tile>

          <Tile
            className="t-4"
            title="Measured, not assumed"
            delay={0.12}
            visual={
              <div className="v-bars">
                <span style={{ height: "34%" }} />
                <span style={{ height: "52%" }} />
                <span className="on" style={{ height: "86%" }} />
                <span style={{ height: "61%" }} />
                <span style={{ height: "43%" }} />
              </div>
            }
          >
            Sixty golden tasks with portable checkers on Windows, macOS and Linux, ablations, a
            held-out split that never feeds learning, and flaky cards quarantined instead of hidden.
          </Tile>

          <Tile
            className="t-7"
            title="It improves itself, with a gate"
            delay={0.06}
            visual={
              <div className="v-flow">
                <span className="chip">propose</span>
                <span className="arrow" />
                <span className="chip">eval</span>
                <span className="arrow" />
                <span className="chip on">keep</span>
              </div>
            }
          >
            <code>gif improve</code> mines its own usage for a needs brief, proposes edits to its
            skills and playbook, re-runs the golden tasks, and keeps a change only when the score
            goes up — marginal gains get re-confirmed first.
          </Tile>

          <Tile
            className="t-5"
            title="Your editor can drive it"
            visual={
              <div className="v-mcp">
                <span className="node">editor</span>
                <span className="link" />
                <span className="node core">gif acp</span>
                <span className="link" />
                <span className="node">workspace</span>
              </div>
            }
          >
            <code>gif acp</code> speaks Agent Client Protocol over stdio, streaming messages, diffs
            and permission prompts into the editor.
          </Tile>

          <Tile
            className="t-7"
            title="Token-efficient by design"
            visual={
              <div className="v-flow">
                <span className="chip on">tool_search</span>
                <span className="arrow" />
                <span className="chip">run_code</span>
                <span className="arrow" />
                <span className="chip">τ weighted</span>
              </div>
            }
          >
            Tool Search keeps extension schemas out of every prompt until the model asks for them,
            and <code>run_code</code> batches several tool calls into one sandboxed program. Usage
            is reported in cache-aware weighted tokens, so cost is measured, not guessed.
          </Tile>

          <Tile
            className="t-5"
            title="Parallel work, isolated"
            delay={0.06}
            visual={
              <div className="v-mcp">
                <span className="node">task</span>
                <span className="link" />
                <span className="node core">worktree</span>
                <span className="link" />
                <span className="node">patch apply</span>
              </div>
            }
          >
            Sub-agents run with fresh contexts. With <code>-coord</code>, background tasks get a
            queue, per-task budgets and their own git worktrees — steerable mid-run, merged back as
            patches with conflicts reported.
          </Tile>
        </div>
      </div>
    </section>
  );
}
