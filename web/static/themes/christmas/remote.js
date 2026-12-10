// Christmas on the controller: a light snowfall behind everything.
const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const canvas = document.createElement("canvas");
canvas.id = "xmas-snow";
document.body.prepend(canvas);
const ctx = canvas.getContext("2d");
document.querySelector('meta[name="theme-color"]')?.setAttribute("content", "#0b2440");

function size() {
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  canvas.width = Math.round(window.innerWidth * dpr);
  canvas.height = Math.round(window.innerHeight * dpr);
}
window.addEventListener("resize", size);
size();

const flakes = Array.from({ length: reduced ? 15 : 45 }, () => ({
  x: Math.random(), y: Math.random(), r: 1 + Math.random() * 2.5, vy: 0.0008 + Math.random() * 0.0014, phase: Math.random() * 6.3,
}));

let t = 0;
function draw() {
  const w = canvas.width;
  const hgt = canvas.height;
  const dpr = w / window.innerWidth;
  t++;
  ctx.clearRect(0, 0, w, hgt);
  ctx.beginPath();
  for (const f of flakes) {
    f.y += f.vy;
    f.x += Math.sin(t / 60 + f.phase) * 0.0006;
    if (f.y > 1.02) { f.y = -0.02; f.x = Math.random(); }
    const r = f.r * dpr;
    ctx.moveTo(f.x * w + r, f.y * hgt);
    ctx.arc(f.x * w, f.y * hgt, r, 0, Math.PI * 2);
  }
  ctx.fillStyle = "rgba(255, 255, 255, 0.5)";
  ctx.fill();
  requestAnimationFrame(draw);
}
requestAnimationFrame(draw);
