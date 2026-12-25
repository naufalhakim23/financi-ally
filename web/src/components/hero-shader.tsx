import { useEffect, useRef } from "react";

// The landing page's background: slow, dark contour lines, like a price chart
// seen from far away. Raw WebGL2, one fragment shader, no library (three.js
// alone would be ~150 KB for one quad). Skipped entirely under
// prefers-reduced-motion or without WebGL2; the CSS gradient under it stays.
// Pauses when the tab is hidden or the canvas is off-screen.

const VERT = `#version 300 es
in vec2 p;
void main() { gl_Position = vec4(p, 0.0, 1.0); }`;

const FRAG = `#version 300 es
precision mediump float;
uniform vec2 res;
uniform float t;
uniform vec3 ink;
uniform vec3 accent;
out vec4 o;

float hash(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
float noise(vec2 p) {
  vec2 i = floor(p), f = fract(p);
  vec2 u = f * f * (3.0 - 2.0 * f);
  return mix(mix(hash(i), hash(i + vec2(1, 0)), u.x), mix(hash(i + vec2(0, 1)), hash(i + vec2(1, 1)), u.x), u.y);
}
float fbm(vec2 p) {
  float v = 0.0, a = 0.5;
  for (int i = 0; i < 4; i++) { v += a * noise(p); p *= 2.0; a *= 0.5; }
  return v;
}

void main() {
  vec2 uv = gl_FragCoord.xy / res.y;
  float h = fbm(uv * 1.6 + vec2(t * 0.03, t * 0.015));
  // Contour lines at 14 levels, thin and anti-aliased.
  float lv = h * 14.0;
  float line = 1.0 - smoothstep(0.0, fwidth(lv) * 1.2, abs(fract(lv + 0.5) - 0.5));
  // Fade towards the edges and the centre, where the headline sits.
  vec2 c = gl_FragCoord.xy / res - 0.5;
  float vignette = smoothstep(0.75, 0.15, length(c * vec2(1.0, 1.4)));
  float hole = smoothstep(0.08, 0.35, length(c * vec2(1.2, 2.4)));
  float a = line * vignette * hole * 0.35;
  vec3 col = mix(ink, accent, smoothstep(0.45, 0.75, h));
  o = vec4(col * a, a);
}`;

function rgb(cssVar: string, el: Element): [number, number, number] {
  // Resolve any CSS color (oklch, hex) to sRGB through a 1px canvas.
  const c = document.createElement("canvas").getContext("2d")!;
  c.fillStyle = getComputedStyle(el).getPropertyValue(cssVar).trim() || "#888";
  c.fillRect(0, 0, 1, 1);
  const [r, g, b] = c.getImageData(0, 0, 1, 1).data;
  return [r! / 255, g! / 255, b! / 255];
}

export function HeroShader() {
  const ref = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = ref.current;
    if (!canvas || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const gl = canvas.getContext("webgl2", { premultipliedAlpha: true, antialias: false });
    if (!gl) return;

    const shader = (type: number, src: string) => {
      const s = gl.createShader(type)!;
      gl.shaderSource(s, src);
      gl.compileShader(s);
      return s;
    };
    const prog = gl.createProgram();
    gl.attachShader(prog, shader(gl.VERTEX_SHADER, VERT));
    gl.attachShader(prog, shader(gl.FRAGMENT_SHADER, FRAG));
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return; // the gradient stays
    gl.useProgram(prog);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
    const loc = gl.getAttribLocation(prog, "p");
    gl.enableVertexAttribArray(loc);
    gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);
    const u = (n: string) => gl.getUniformLocation(prog, n);
    gl.uniform3fv(u("ink"), rgb("--dim", canvas));
    gl.uniform3fv(u("accent"), rgb("--chart-1", canvas));

    const resize = () => {
      const dpr = Math.min(devicePixelRatio, 1.5); // a soft background, not worth 3x pixels
      canvas.width = Math.round(canvas.clientWidth * dpr);
      canvas.height = Math.round(canvas.clientHeight * dpr);
      gl.viewport(0, 0, canvas.width, canvas.height);
      gl.uniform2f(u("res"), canvas.width, canvas.height);
    };
    const ro = new ResizeObserver(resize);
    ro.observe(canvas);
    resize();

    let raf = 0;
    let visible = true;
    const t0 = performance.now();
    const frame = (now: number) => {
      gl.uniform1f(u("t"), (now - t0) / 1000);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      raf = requestAnimationFrame(frame);
    };
    const sync = () => {
      cancelAnimationFrame(raf);
      if (visible && !document.hidden) raf = requestAnimationFrame(frame);
    };
    const io = new IntersectionObserver(([e]) => {
      visible = !!e?.isIntersecting;
      sync();
    });
    io.observe(canvas);
    document.addEventListener("visibilitychange", sync);
    canvas.style.opacity = "1";

    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      io.disconnect();
      document.removeEventListener("visibilitychange", sync);
      // No loseContext(): StrictMode re-runs this effect on the same canvas,
      // and a lost context paints white. The context goes with the canvas.
    };
  }, []);

  return <canvas ref={ref} aria-hidden className="absolute inset-0 size-full opacity-0 transition-opacity duration-1000" />;
}
