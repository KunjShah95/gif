import { ImageResponse } from "next/og";

export const alt = "GIF: the open-source, self-healing AI coding agent for your terminal";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

const dim = "#8a8a93";
const heal = "#3ee6b4";
const fail = "#ff6b6b";
const paperInk = "#e8e8ea";

function termLine(text: string, color: string, indent = 0) {
  return (
    <div key={text} style={{ display: "flex", paddingLeft: indent, color, fontSize: 19, lineHeight: 1.75 }}>
      {text}
    </div>
  );
}

export default function OpengraphImage() {
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          display: "flex",
          flexDirection: "row",
          alignItems: "center",
          padding: "64px 72px",
          background: "#050506",
          color: "#f5f5f6",
          fontFamily: "sans-serif",
          gap: 56,
        }}
      >
        {/* soft accent glow behind the terminal */}
        <div
          style={{
            position: "absolute",
            right: -240,
            top: -240,
            width: 560,
            height: 560,
            borderRadius: 999,
            background: "#3ee6b4",
            opacity: 0.07,
            display: "flex",
          }}
        />

        {/* left: brand + headline */}
        <div style={{ display: "flex", flexDirection: "column", width: 592 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 14, fontSize: 34, fontWeight: 700 }}>
            <div
              style={{
                width: 32,
                height: 32,
                borderRadius: 999,
                border: "6px solid #3ee6b4",
                display: "flex",
              }}
            />
            gif
            <div style={{ fontSize: 19, fontWeight: 400, color: "#a1a1aa", marginLeft: 6 }}>
              Go Intelligent Fixer
            </div>
          </div>

          <div style={{ display: "flex", flexDirection: "column", marginTop: 40 }}>
            <div style={{ display: "flex", fontSize: 78, fontWeight: 700, letterSpacing: -2.5, lineHeight: 1.04 }}>
              The coding agent
            </div>
            <div style={{ display: "flex", fontSize: 78, fontWeight: 700, letterSpacing: -2.5, lineHeight: 1.04 }}>
              that&nbsp;<span style={{ color: "#3ee6b4", fontStyle: "normal" }}>heals itself.</span>
            </div>
          </div>

          <div style={{ display: "flex", marginTop: 24, fontSize: 25, lineHeight: 1.4, color: "#a1a1aa", width: 560 }}>
            Open-source terminal coding agent in Go. Checkpoints every edit, heals failed runs.
          </div>

          <div style={{ display: "flex", gap: 12, marginTop: 28 }}>
            {["MIT · Open source", "Written in Go", "No telemetry"].map((chip) => (
              <div
                key={chip}
                style={{
                  display: "flex",
                  padding: "8px 16px",
                  borderRadius: 999,
                  border: "2px solid #3f3f46",
                  fontSize: 19,
                  color: "#52525b",
                }}
              >
                {chip}
              </div>
            ))}
          </div>
        </div>

        {/* right: terminal card */}
        <div
          style={{
            display: "flex",
            flexDirection: "column",
            width: 408,
            background: "#0b0b0e",
            borderRadius: 18,
            border: "2px solid #2c2c28",
            overflow: "hidden",
          }}
        >
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 10,
              padding: "14px 18px",
              borderBottom: "2px solid #26261f",
            }}
          >
            <div style={{ width: 11, height: 11, borderRadius: 999, background: "#3f3f46", display: "flex" }} />
            <div style={{ width: 11, height: 11, borderRadius: 999, background: "#3f3f46", display: "flex" }} />
            <div style={{ width: 11, height: 11, borderRadius: 999, background: "#3f3f46", display: "flex" }} />
            <div style={{ fontSize: 17, color: dim, marginLeft: 8 }}>gif — session</div>
          </div>

          <div style={{ display: "flex", flexDirection: "column", padding: "20px 22px 18px", fontFamily: "monospace" }}>
            <div style={{ display: "flex", fontSize: 19, lineHeight: 1.75, color: paperInk }}>
              <span style={{ color: heal }}>~/gif&nbsp;$</span>&nbsp;gif run -tui
            </div>
            {termLine("plan 3 steps", dim)}
            {termLine("1 reproduce the handler", dim, 18)}
            {termLine("exec go test ./...", paperInk)}
            {termLine("FAIL loop_test.go:118", fail, 18)}
            {termLine("heal · restore checkpoint 04", heal)}
            {termLine("ok github.com/KunjShah95/gif", heal, 18)}
            {termLine("done verified · checker passed", heal)}
          </div>

          <div
            style={{
              display: "flex",
              padding: "13px 18px",
              borderTop: "2px solid #26261f",
              fontFamily: "monospace",
              fontSize: 18,
              color: paperInk,
            }}
          >
            <span style={{ color: heal }}>~/gif&nbsp;$</span>&nbsp;
            <span style={{ color: "#71717a" }}>type a command</span>
          </div>
        </div>
      </div>
    ),
    size,
  );
}
