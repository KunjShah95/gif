"use client";

import { useEffect, useRef, useState } from "react";

/*
  Dot-matrix shader behind each capability tile.

  Each tile gets its own field, chosen to explain the feature (flow for the
  loop, two-way streams for MCP, rising bands for checkpoints, drifting noise
  for sleep, parallel lanes for worktrees...). Shared behaviour:
  - hover: dots brighten and a cursor-centred reveal follows the pointer
  - click: a heal-mint ripple rings out from the click point

  Cost control: the canvas (and its WebGL context) exists only while the tile
  is near the viewport, so at most a handful of contexts are alive. DPR is
  capped, the loop stops off-screen, and reduced motion renders a still frame.
*/

export type ShaderMode =
  | "flow"
  | "streams"
  | "stack"
  | "dream"
  | "twinkle"
  | "vault"
  | "bars"
  | "gate"
  | "sparse"
  | "lanes"
  | "scan";

const MODES: Record<ShaderMode, number> = {
  flow: 0,
  streams: 1,
  stack: 2,
  dream: 3,
  twinkle: 4,
  vault: 5,
  bars: 6,
  gate: 7,
  sparse: 8,
  lanes: 9,
  scan: 10,
};

const VERT = `attribute vec2 p;void main(){gl_Position=vec4(p,0.,1.);}`;

const FRAG = `
precision mediump float;
uniform vec2 uRes;
uniform float uTime;
uniform float uCell;
uniform vec2 uMouse;
uniform float uHover;
uniform vec3 uClick;
uniform float uMode;
uniform vec3 uColor;

float hash(vec2 p){ return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
float noise(vec2 p){
  vec2 i = floor(p), f = fract(p);
  f = f * f * (3. - 2. * f);
  return mix(mix(hash(i), hash(i + vec2(1., 0.)), f.x),
             mix(hash(i + vec2(0., 1.)), hash(i + vec2(1., 1.)), f.x), f.y);
}
float fbm(vec2 p){
  float v = 0., a = .5;
  for (int i = 0; i < 4; i++) { v += a * noise(p); p *= 2.03; a *= .5; }
  return v;
}

void main(){
  vec2 frag = gl_FragCoord.xy;
  vec2 id = floor(frag / uCell);
  vec2 c = (id + .5) * uCell;
  vec2 uv = c / uRes;
  float aspect = uRes.x / uRes.y;
  float t = uTime;
  float r = hash(id);
  float f = 0.;

  if (uMode < .5) {                 // flow: plan -> act -> verify, sweeping right
    float w = sin(uv.x * 9. - t * 2. + sin(uv.y * 5. + t * .7) * .9);
    f = smoothstep(.72, 1., w * .5 + .5);
  } else if (uMode < 1.5) {         // streams: data both ways through one hub
    float col = floor(id.x / 3.);
    float dir = mod(col, 2.) * 2. - 1.;
    float sp = .25 + hash(vec2(col, 1.)) * .35;
    float y = fract(uv.y + dir * t * sp + hash(vec2(col, 7.)));
    f = smoothstep(.82, 1., y) * step(.45, hash(vec2(col, 3.)));
  } else if (uMode < 2.5) {         // stack: snapshots rising
    f = smoothstep(.86, 1., fract(uv.y * 4. - t * .22)) * (.6 + .4 * r);
  } else if (uMode < 3.5) {         // dream: slow drifting noise
    f = smoothstep(.48, .78, fbm(uv * vec2(aspect, 1.) * 2.6 + vec2(t * .04, -t * .06)));
  } else if (uMode < 4.5) {         // twinkle: many providers, one client
    f = pow(.5 + .5 * sin(t * (.5 + r * 1.6) + r * 40.), 14.);
  } else if (uMode < 5.5) {         // vault: dark until you look
    f = 0.;
  } else if (uMode < 6.5) {         // bars: scores, one clear winner
    float col = floor(id.x / 4.);
    float h = .2 + .55 * (.5 + .5 * sin(t * .6 + hash(vec2(col, 2.)) * 6.283));
    f = step(uv.y, h) * (.35 + .4 * (1. - uv.y / max(h, .01)));
  } else if (uMode < 7.5) {         // gate: proposals converge, few pass
    float d = distance(uv * vec2(aspect, 1.), vec2(.5 * aspect, .5));
    f = smoothstep(.85, 1., fract(d * 3. + t * .35)) * (1. - smoothstep(.2, .9, d));
  } else if (uMode < 8.5) {         // sparse: only what is needed lights up
    f = step(.975, hash(id + floor(t * 1.5))) ;
  } else if (uMode < 9.5) {         // lanes: parallel work at its own pace
    float lane = floor(uv.y * 5.);
    float sp = .08 + hash(vec2(lane, 4.)) * .18;
    float x = fract(uv.x - t * sp + hash(vec2(lane, 9.)));
    f = smoothstep(.8, 1., x) * step(.5, fract(uv.y * 5.)) ;
  } else {                          // scan: an editor streaming diffs
    f = smoothstep(.9, 1., fract(1. - uv.y - t * .18)) * (.5 + .5 * r);
  }

  // cursor reveal
  float d = distance(c, uMouse) / uRes.y;
  float reveal = uHover * smoothstep(.6, 0., d);

  // click ripple
  float ct = uTime - uClick.z;
  float ring = 0.;
  if (ct > 0. && ct < 1.4) {
    float rd = distance(c, uClick.xy) / uRes.y;
    ring = smoothstep(.09, 0., abs(rd - ct * 1.25)) * (1. - ct / 1.4);
  }

  float idle = .05 + .05 * r;
  float a = idle + f * (.22 + .3 * uHover) + reveal * (.18 + .3 * r) + ring;
  a = clamp(a, 0., 1.);

  vec2 q = abs(frag - c);
  float s = uCell * .26;
  float shape = 1. - smoothstep(s - .75, s + .75, max(q.x, q.y));

  float tint = clamp(f * .9 + reveal * .8 + ring * 1.5, 0., 1.);
  vec3 col = mix(vec3(.62, .64, .68), uColor, tint);
  float alpha = shape * a;
  gl_FragColor = vec4(col * alpha, alpha);
}
`;

function compile(gl: WebGLRenderingContext, type: number, src: string) {
  const sh = gl.createShader(type)!;
  gl.shaderSource(sh, src);
  gl.compileShader(sh);
  if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
    gl.deleteShader(sh);
    return null;
  }
  return sh;
}

function Canvas({ mode }: { mode: ShaderMode }) {
  const ref = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = ref.current;
    const tile = canvas?.closest<HTMLElement>(".tile");
    if (!canvas || !tile) return;
    const gl = canvas.getContext("webgl", { premultipliedAlpha: true, antialias: false, alpha: true });
    if (!gl) return;

    const vs = compile(gl, gl.VERTEX_SHADER, VERT);
    const fs = compile(gl, gl.FRAGMENT_SHADER, FRAG);
    if (!vs || !fs) return;
    const prog = gl.createProgram()!;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return;
    gl.useProgram(prog);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const loc = gl.getAttribLocation(prog, "p");
    gl.enableVertexAttribArray(loc);
    gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);

    const u = (n: string) => gl.getUniformLocation(prog, n);
    const uRes = u("uRes");
    const uTime = u("uTime");
    const uCell = u("uCell");
    const uMouse = u("uMouse");
    const uHover = u("uHover");
    const uClick = u("uClick");
    gl.uniform1f(u("uMode"), MODES[mode]);
    gl.uniform3f(u("uColor"), 0.243, 0.902, 0.706); // --accent #3ee6b4
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);

    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
    let w = 1;
    let h = 1;
    const resize = () => {
      const rect = canvas.getBoundingClientRect();
      w = Math.max(1, Math.round(rect.width * dpr));
      h = Math.max(1, Math.round(rect.height * dpr));
      canvas.width = w;
      canvas.height = h;
      gl.viewport(0, 0, w, h);
      gl.uniform2f(uRes, w, h);
      gl.uniform1f(uCell, Math.round(9 * dpr));
      if (reduced) draw(0);
    };

    const mouse = { x: -9999, y: -9999 };
    let hover = 0;
    let hoverTarget = 0;
    let click = { x: 0, y: 0, t: -10 };
    const start = performance.now();
    const now = () => (performance.now() - start) / 1000;

    const toLocal = (e: PointerEvent) => {
      const rect = canvas.getBoundingClientRect();
      return { x: (e.clientX - rect.left) * dpr, y: (rect.bottom - e.clientY) * dpr };
    };

    function draw(time: number) {
      gl!.uniform1f(uTime, time);
      gl!.uniform2f(uMouse, mouse.x, mouse.y);
      gl!.uniform1f(uHover, hover);
      gl!.uniform3f(uClick, click.x, click.y, click.t);
      gl!.clearColor(0, 0, 0, 0);
      gl!.clear(gl!.COLOR_BUFFER_BIT);
      gl!.drawArrays(gl!.TRIANGLE_STRIP, 0, 4);
    }

    let raf = 0;
    const loop = () => {
      hover += (hoverTarget - hover) * 0.12;
      draw(now());
      raf = requestAnimationFrame(loop);
    };

    const onMove = (e: PointerEvent) => {
      const p = toLocal(e);
      mouse.x = p.x;
      mouse.y = p.y;
    };
    const onEnter = () => (hoverTarget = 1);
    const onLeave = () => (hoverTarget = 0);
    const onDown = (e: PointerEvent) => {
      const p = toLocal(e);
      click = { x: p.x, y: p.y, t: now() };
    };

    const ro = new ResizeObserver(resize);
    ro.observe(canvas);
    resize();

    if (!reduced) {
      tile.addEventListener("pointermove", onMove);
      tile.addEventListener("pointerenter", onEnter);
      tile.addEventListener("pointerleave", onLeave);
      tile.addEventListener("pointerdown", onDown);
      raf = requestAnimationFrame(loop);
    } else {
      draw(0);
    }

    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      tile.removeEventListener("pointermove", onMove);
      tile.removeEventListener("pointerenter", onEnter);
      tile.removeEventListener("pointerleave", onLeave);
      tile.removeEventListener("pointerdown", onDown);
      gl.getExtension("WEBGL_lose_context")?.loseContext();
    };
  }, [mode]);

  return <canvas ref={ref} className="tile-shader-canvas" />;
}

export function TileShader({ mode }: { mode: ShaderMode }) {
  const host = useRef<HTMLDivElement>(null);
  const [live, setLive] = useState(false);

  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const io = new IntersectionObserver(([entry]) => setLive(entry.isIntersecting), {
      rootMargin: "120px 0px",
    });
    io.observe(el);
    return () => io.disconnect();
  }, []);

  return (
    <div ref={host} className="tile-shader" aria-hidden="true">
      {live ? <Canvas mode={mode} /> : null}
    </div>
  );
}
