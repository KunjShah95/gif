import { ImageResponse } from "next/og";

export const alt = "GIF: the open-source, self-healing AI coding agent for your terminal";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

const dim = "#8a867c";
const heal = "#ff6a2a";
const fail = "#ff7a6b";
const paperInk = "#e9e5da";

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
          background: "#f5f4f0",
          color: "#17160f",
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
            background: "#e2470d",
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
                border: "6px solid #e2470d",
                display: "flex",
              }}
            />
            gif
            <div style={{ fontSize: 19, fontWeight: 400, color: "#6b6960", marginLeft: 6 }}>
              Go Intelligent Fixer
            </div>
          </div>

          <div style={{ display: "flex", flexDirection: "column", marginTop: 40 }}>
            <div style={{ display: "flex", fontSize: 78, fontWeight: 700, letterSpacing: -2.5, lineHeight: 1.04 }}>
              The coding agent
            </div>
            <div style={{ display: "flex", fontSize: 78, fontWeight: 700, letterSpacing: -2.5, lineHeight: 1.04 }}>
              that&nbsp;<span style={{ color: "#e2470d", fontStyle: "italic" }}>heals itself.</span>
            </div>
          </div>

          <div style={{ display: "flex", marginTop: 24, fontSize: 25, lineHeight: 1.4, color: "#55534b", width: 560 }}>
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
                  border: "2px solid #d9d6cc",
                  fontSize: 19,
                  color: "#3c3a33",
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
            background: "#121210",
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
            <div style={{ width: 11, height: 11, borderRadius: 999, background: "#6b3a2e", display: "flex" }} />
            <div style={{ width: 11, height: 11, borderRadius: 999, background: "#6b5a2e", display: "flex" }} />
            <div style={{ width: 11, height: 11, borderRadius: 999, background: "#37503c", display: "flex" }} />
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
            {termLine("done verified · 14.2k tok · $0.03", heal)}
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
            <span style={{ color: "#6d6a61" }}>type a command</span>
          </div>
        </div>
      </div>
    ),
    size,
  );
}
