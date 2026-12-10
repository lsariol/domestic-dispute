// Christmas on the TV: falling snow, fairy lights, Santa, a tree, a sleigh and sleigh bells.
import { tone, noise } from "/static/js/sound.js";

const stage = document.getElementById("stage");
const viewport = document.getElementById("viewport");
const SVG = "http://www.w3.org/2000/svg";

// --- snow ---

// How heavily it snows on each screen: a blizzard on the welcome screen, a
// light fall behind the board so it never gets in the way.
const DENSITY = {
  welcome: 1, game_over: 1, finale: 1,
  lobby: 0.55, intro: 0.6, round_intro: 0.6, fm_setup: 0.6, fm_ready: 0.6, fm_review: 0.6, highlights: 0.55,
};
const MAX_FLAKES = 320;
const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

const snow = {
  canvas: document.createElement("canvas"),
  flakes: [],
  target: 0.4,
  shown: 0,
  wind: 0,
  t: 0,
};
snow.canvas.id = "xmas-snow";
viewport.insertBefore(snow.canvas, stage);
const ctx = snow.canvas.getContext("2d");

function sizeSnow() {
  const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
  snow.canvas.width = Math.round(window.innerWidth * dpr);
  snow.canvas.height = Math.round(window.innerHeight * dpr);
}
window.addEventListener("resize", sizeSnow);
sizeSnow();

function newFlake(anywhere) {
  const depth = Math.random();
  return {
    x: Math.random(),
    y: anywhere ? Math.random() : -0.02 - Math.random() * 0.1,
    r: 0.8 + depth * depth * 3.4,
    vy: 0.0006 + depth * 0.0016,
    sway: 0.0004 + Math.random() * 0.0012,
    phase: Math.random() * Math.PI * 2,
    big: depth > 0.6,
  };
}
for (let i = 0; i < MAX_FLAKES; i++) snow.flakes.push(newFlake(true));

function drawSnow() {
  const w = snow.canvas.width;
  const hgt = snow.canvas.height;
  const scale = hgt / 1080;
  snow.t += 1;
  snow.wind = Math.sin(snow.t / 600) * 0.0007 + Math.sin(snow.t / 170) * 0.0003;
  // Ease toward the screen's density so changes never pop.
  const want = MAX_FLAKES * snow.target * (reduced ? 0.3 : 1);
  snow.shown += (want - snow.shown) * 0.02;
  const n = Math.round(snow.shown);
  ctx.clearRect(0, 0, w, hgt);
  for (const big of [false, true]) {
    ctx.beginPath();
    for (let i = 0; i < n; i++) {
      const f = snow.flakes[i];
      if (f.big !== big) continue;
      f.y += f.vy;
      f.x += snow.wind * (0.5 + f.r / 4) + Math.sin(snow.t / 50 + f.phase) * f.sway * 0.3;
      if (f.y > 1.03) Object.assign(f, newFlake(false));
      if (f.x > 1.02) f.x -= 1.04;
      if (f.x < -0.02) f.x += 1.04;
      const r = f.r * scale;
      ctx.moveTo(f.x * w + r, f.y * hgt);
      ctx.arc(f.x * w, f.y * hgt, r, 0, Math.PI * 2);
    }
    ctx.fillStyle = big ? "rgba(255, 255, 255, 0.92)" : "rgba(225, 238, 255, 0.55)";
    ctx.fill();
  }
  requestAnimationFrame(drawSnow);
}
requestAnimationFrame(drawSnow);

// --- decorations ---

function svg(viewBox, cls, markup) {
  const el = document.createElementNS(SVG, "svg");
  el.setAttribute("viewBox", viewBox);
  el.setAttribute("class", cls);
  el.setAttribute("aria-hidden", "true");
  el.innerHTML = markup;
  return el;
}

function div(cls, text) {
  const el = document.createElement("div");
  el.className = cls;
  if (text) el.textContent = text;
  return el;
}

function lights() {
  const colors = 5;
  let wire = "";
  let bulbs = "";
  let k = 0;
  for (let s = 0; s < 8; s++) {
    const x0 = s * 240;
    wire += `<path class="wire" d="M${x0} 4 Q${x0 + 120} 56 ${x0 + 240} 4"/>`;
    for (const t of [0.12, 0.31, 0.5, 0.69, 0.88]) {
      const x = x0 + t * 240;
      const y = 4 + 2 * t * (1 - t) * 52;
      bulbs += `<rect x="${x - 4}" y="${y - 1}" width="8" height="7" rx="2" fill="#2c4a36"/>`;
      bulbs += `<ellipse class="bulb c${k++ % colors}" cx="${x}" cy="${y + 15}" rx="7" ry="11"/>`;
    }
  }
  return svg("0 0 1920 56", "xmas-lights", wire + bulbs);
}

const SANTA = `
<defs>
  <radialGradient id="xs-coat" cx="40%" cy="35%" r="70%"><stop offset="0" stop-color="#ef3b47"/><stop offset="1" stop-color="#a3141f"/></radialGradient>
  <clipPath id="xs-body"><ellipse cx="200" cy="370" rx="132" ry="122"/></clipPath>
</defs>
<rect x="142" y="440" width="48" height="70" fill="#b8202b"/>
<rect x="210" y="440" width="48" height="70" fill="#b8202b"/>
<rect x="124" y="500" width="76" height="42" rx="20" fill="#1b1b1f"/>
<rect x="200" y="500" width="76" height="42" rx="20" fill="#1b1b1f"/>
<rect x="136" y="490" width="60" height="18" rx="9" fill="#fff"/>
<rect x="204" y="490" width="60" height="18" rx="9" fill="#fff"/>
<path d="M100 300 Q52 360 72 428" stroke="#c4222e" stroke-width="46" stroke-linecap="round" fill="none"/>
<rect x="48" y="420" width="48" height="20" rx="10" fill="#fff"/>
<circle cx="72" cy="456" r="26" fill="#1d6b3d"/>
<ellipse cx="200" cy="370" rx="132" ry="122" fill="url(#xs-coat)"/>
<g clip-path="url(#xs-body)">
  <rect x="60" y="458" width="280" height="40" fill="#fff"/>
  <rect x="188" y="240" width="24" height="230" fill="#fff"/>
  <rect x="60" y="380" width="280" height="38" fill="#1b1b1f"/>
</g>
<rect x="176" y="374" width="48" height="50" rx="6" fill="none" stroke="#ffd45c" stroke-width="8"/>
<g class="arm">
  <path d="M300 292 Q352 250 354 192" stroke="#c4222e" stroke-width="46" stroke-linecap="round" fill="none"/>
  <rect x="328" y="176" width="52" height="20" rx="10" fill="#fff"/>
  <ellipse cx="354" cy="152" rx="27" ry="31" fill="#1d6b3d"/>
  <ellipse cx="328" cy="164" rx="10" ry="17" fill="#1d6b3d" transform="rotate(-30 328 164)"/>
</g>
<circle cx="200" cy="182" r="60" fill="#f6c9a8"/>
<circle cx="160" cy="200" r="13" fill="#f29a9a" opacity="0.75"/>
<circle cx="240" cy="200" r="13" fill="#f29a9a" opacity="0.75"/>
<g fill="#fff">
  <circle cx="142" cy="226" r="34"/><circle cx="258" cy="226" r="34"/>
  <circle cx="164" cy="264" r="40"/><circle cx="236" cy="264" r="40"/>
  <circle cx="200" cy="292" r="46"/><circle cx="200" cy="246" r="38"/>
  <circle cx="128" cy="196" r="22"/><circle cx="272" cy="196" r="22"/>
</g>
<ellipse cx="200" cy="230" rx="16" ry="10" fill="#7a1018"/>
<ellipse cx="178" cy="214" rx="26" ry="13" fill="#fff"/>
<ellipse cx="222" cy="214" rx="26" ry="13" fill="#fff"/>
<circle cx="200" cy="200" r="13" fill="#ee9b84"/>
<g class="eyes" fill="#2a1a14">
  <ellipse cx="178" cy="176" rx="6.5" ry="8.5"/><ellipse cx="222" cy="176" rx="6.5" ry="8.5"/>
</g>
<circle cx="180" cy="173" r="2.2" fill="#fff"/><circle cx="224" cy="173" r="2.2" fill="#fff"/>
<ellipse cx="176" cy="158" rx="17" ry="7" fill="#fff"/><ellipse cx="224" cy="158" rx="17" ry="7" fill="#fff"/>
<path d="M140 140 C140 80 180 48 226 52 C278 58 308 96 320 146 L300 154 C292 124 278 108 264 102 C268 116 266 128 262 140 Z" fill="#d42a35"/>
<path d="M226 52 C278 58 308 96 320 146 L300 154 C292 124 278 108 264 102 C258 82 246 64 226 52 Z" fill="#a3141f"/>
<rect x="126" y="124" width="150" height="34" rx="17" fill="#fff"/>
<circle cx="314" cy="156" r="21" fill="#fff"/>`;

const TREE = `
<defs>
  <linearGradient id="xt-g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#2fae63"/><stop offset="1" stop-color="#0d5a30"/></linearGradient>
</defs>
<rect x="158" y="430" width="44" height="50" fill="#6b3f1f"/>
<polygon points="180,230 16,440 344,440" fill="url(#xt-g)"/>
<polygon points="180,130 40,320 320,320" fill="url(#xt-g)"/>
<polygon points="180,50 66,210 294,210" fill="url(#xt-g)"/>
<path d="M28 432 Q180 470 334 432 L344 440 L16 440 Z" fill="#f4f8ff"/>
<path d="M50 314 Q180 346 312 314 L320 320 L40 320 Z" fill="#f4f8ff"/>
<path d="M74 204 Q180 230 288 204 L294 210 L66 210 Z" fill="#f4f8ff"/>
<path d="M96 168 Q180 200 252 150 M70 282 Q190 310 290 250 M48 400 Q190 430 318 370" stroke="#ffd45c" stroke-width="5" fill="none" stroke-linecap="round"/>
<circle class="ornament" cx="140" cy="180" r="11" fill="#ff3b4a"/>
<circle class="ornament" cx="214" cy="150" r="10" fill="#4fc3ff"/>
<circle class="ornament" cx="236" cy="196" r="11" fill="#ffd45c"/>
<circle class="ornament" cx="110" cy="290" r="12" fill="#ffd45c"/>
<circle class="ornament" cx="180" cy="262" r="12" fill="#ff3b4a"/>
<circle class="ornament" cx="262" cy="292" r="12" fill="#c58cff"/>
<circle class="ornament" cx="90" cy="410" r="13" fill="#4fc3ff"/>
<circle class="ornament" cx="160" cy="370" r="13" fill="#ffd45c"/>
<circle class="ornament" cx="240" cy="360" r="13" fill="#ff3b4a"/>
<circle class="ornament" cx="290" cy="412" r="13" fill="#fff"/>
<circle class="ornament" cx="200" cy="420" r="11" fill="#c58cff"/>
<polygon class="star" points="180,12 190,38 218,38 196,54 204,80 180,64 156,80 164,54 142,38 170,38" fill="#ffd45c"/>
<rect x="30" y="440" width="96" height="70" rx="6" fill="#d42a35"/>
<rect x="70" y="440" width="16" height="70" fill="#ffd45c"/><rect x="30" y="466" width="96" height="14" fill="#ffd45c"/>
<path d="M78 440 C60 418 50 432 76 442 C102 432 96 418 78 440 Z" fill="#ffd45c"/>
<rect x="224" y="452" width="104" height="58" rx="6" fill="#2a6fd6"/>
<rect x="268" y="452" width="16" height="58" fill="#fff"/><rect x="224" y="474" width="104" height="12" fill="#fff"/>
<rect x="134" y="470" width="80" height="40" rx="6" fill="#1f9a55"/>
<rect x="166" y="470" width="14" height="40" fill="#ff3b4a"/>`;

function reindeer(x, lead) {
  return `
<g transform="translate(${x} 0)" fill="#8b5a2b" stroke="#8b5a2b" stroke-linecap="round">
  <path d="M30 96 L16 122 M40 98 L36 128 M74 96 L86 120 M82 94 L100 112" stroke-width="5" fill="none"/>
  <ellipse cx="58" cy="88" rx="34" ry="15" stroke="none"/>
  <path d="M30 82 L16 62" stroke-width="12"/>
  <ellipse cx="10" cy="58" rx="14" ry="9" stroke="none"/>
  <path d="M14 50 L10 30 M10 38 L0 30 M18 50 L24 32 M22 40 L32 34" stroke="#d9b38c" stroke-width="3.5" fill="none"/>
  <path d="M90 82 L100 74" stroke-width="5"/>
  ${lead ? '<circle class="nose" cx="-4" cy="60" r="6" fill="#ff2a2a" stroke="none"/>' : '<circle cx="-3" cy="60" r="3" fill="#2a1a14" stroke="none"/>'}
</g>`;
}

const SLEIGH = `
${reindeer(20, true)}${reindeer(130, false)}${reindeer(240, false)}
<path d="M100 84 L150 88 M210 84 L260 88 M320 84 L362 96" stroke="#ffd45c" stroke-width="2.5" fill="none"/>
<ellipse cx="420" cy="74" rx="34" ry="30" fill="#7a4a24"/>
<circle cx="402" cy="52" r="10" fill="#ff3b4a"/><circle cx="426" cy="46" r="9" fill="#4fc3ff"/>
<circle cx="390" cy="84" r="16" fill="#d42a35"/>
<circle cx="386" cy="62" r="12" fill="#f6c9a8"/>
<path d="M374 66 Q386 86 398 66 Z" fill="#fff"/>
<path d="M374 58 Q384 34 400 54 Z" fill="#d42a35"/><circle cx="402" cy="54" r="4" fill="#fff"/>
<path d="M352 84 L470 84 Q484 84 480 100 L470 124 L366 124 Q350 124 352 104 Z" fill="#d42a35"/>
<path d="M352 90 L476 90" stroke="#ffd45c" stroke-width="5"/>
<path d="M340 140 L476 140 Q500 140 504 122" stroke="#ffd45c" stroke-width="5" fill="none" stroke-linecap="round"/>
<path d="M376 124 L372 140 M454 124 L458 140" stroke="#ffd45c" stroke-width="4"/>
<g fill="#fff6c4"><circle cx="494" cy="70" r="3"/><circle cx="508" cy="92" r="2"/><circle cx="500" cy="112" r="2.5"/><circle cx="514" cy="80" r="1.6"/></g>`;

const BUBBLES = { welcome: "Ho ho ho!", game_over: "Ho ho ho!", finale: "Merry Christmas!" };
const TAGLINE = "Naughty or nice, the survey gets the final word.";

function decorate(state, screen) {
  if (!stage.querySelector(":scope > .xmas-lights")) stage.append(lights());
  snow.target = DENSITY[state.phase] ?? 0.3;
  if (!screen || screen.dataset.xmas) return;
  screen.dataset.xmas = "1";
  if (screen.classList.contains("welcome")) {
    const tag = screen.querySelector(".tagline");
    if (tag) tag.textContent = TAGLINE;
    screen.append(
      svg("0 0 520 160", "xmas-sleigh", SLEIGH),
      div("xmas-ground"),
      svg("0 0 400 560", "xmas-santa", SANTA),
      div("xmas-bubble", BUBBLES.welcome),
      svg("0 0 360 520", "xmas-tree", TREE));
  } else if (screen.classList.contains("celebrate")) {
    screen.append(svg("0 0 400 560", "xmas-cheer", SANTA), div("xmas-bubble", BUBBLES[state.phase] || BUBBLES.game_over));
  }
}

window.addEventListener("feud:screen", (e) => decorate(e.detail.state, e.detail.screen));

// --- sounds ---

// sleighBells shakes a handful of little bells.
function sleighBells(start = 0, dur = 0.6) {
  for (let t = 0; t < dur; t += 0.055 + Math.random() * 0.03) {
    const loud = 1 - t / dur;
    for (const f of [2900, 4100, 5350]) {
      tone(f * (0.97 + Math.random() * 0.06), start + t, 0.14, { type: "sine", gain: 0.035 * loud + 0.005, attack: 0.002 });
    }
    noise(start + t, 0.04, 0.025 * loud + 0.005, 6000);
  }
}

// The chorus of a public-domain carol, with bells on the beat.
const C5 = 523, D5 = 587, E5 = 659, F5 = 698, G5 = 784;
const CHORUS = [
  [E5, 1], [E5, 1], [E5, 2], [E5, 1], [E5, 1], [E5, 2], [E5, 1], [G5, 1], [C5, 1.5], [D5, 0.5], [E5, 4],
  [F5, 1], [F5, 1], [F5, 1.5], [F5, 0.5], [F5, 1], [E5, 1], [E5, 1], [E5, 0.5], [E5, 0.5],
  [E5, 1], [D5, 1], [D5, 1], [E5, 1], [D5, 2], [G5, 2],
];

function carol(start = 0, notes = CHORUS) {
  const beat = 0.24;
  let t = start;
  for (const [f, len] of notes) {
    tone(f, t, len * beat * 0.95, { type: "triangle", gain: 0.2 });
    tone(f * 2, t, len * beat * 0.5, { type: "sine", gain: 0.04 });
    t += len * beat;
  }
  for (let b = start; b < t; b += beat * 2) sleighBells(b, 0.18);
  return t - start;
}

window.addEventListener("feud:event", (e) => {
  const { event: ev, state: s, prev } = e.detail;
  const phaseChanged = !prev || prev.phase !== s.phase;
  switch (ev.kind) {
    case "paired":
      if (s.phase === "lobby") carol(0.2, CHORUS.slice(0, 11));
      break;
    case "guess":
      if (ev.outcome === "correct") sleighBells(0.1, 0.5);
      if (s.phase === "round_over" && phaseChanged) sleighBells(1.2, 0.9);
      break;
    case "game_won": case "finale":
      carol(1.8);
      break;
    case "fm_reveal":
      if (s.fm && s.fm.final && s.fm.won) carol(1.2, CHORUS.slice(0, 11));
      break;
  }
});
