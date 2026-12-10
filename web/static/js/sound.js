// Game-show sounds, synthesized with Web Audio: no audio files to ship.

let ctx = null;

export function audio() {
  if (!ctx) {
    const C = window.AudioContext || window.webkitAudioContext;
    if (!C) return null;
    ctx = new C();
  }
  return ctx;
}

export function unlock() {
  const a = audio();
  if (a && a.state !== "running") a.resume();
}

export function ready() { return !!ctx && ctx.state === "running"; }

export function tone(freq, start, dur, { type = "sine", gain = 0.25, slide = 0, attack = 0.01 } = {}) {
  const a = audio();
  if (!a || a.state !== "running") return;
  const t = a.currentTime + start;
  const o = a.createOscillator();
  const g = a.createGain();
  o.type = type;
  o.frequency.setValueAtTime(freq, t);
  if (slide) o.frequency.exponentialRampToValueAtTime(Math.max(30, freq + slide), t + dur);
  g.gain.setValueAtTime(0.0001, t);
  g.gain.exponentialRampToValueAtTime(gain, t + attack);
  g.gain.exponentialRampToValueAtTime(0.0001, t + dur);
  o.connect(g).connect(a.destination);
  o.start(t);
  o.stop(t + dur + 0.05);
}

export function noise(start, dur, gain = 0.15, hp = 800) {
  const a = audio();
  if (!a || a.state !== "running") return;
  const t = a.currentTime + start;
  const len = Math.floor(a.sampleRate * dur);
  const buf = a.createBuffer(1, len, a.sampleRate);
  const d = buf.getChannelData(0);
  for (let i = 0; i < len; i++) d[i] = (Math.random() * 2 - 1) * (1 - i / len);
  const src = a.createBufferSource();
  src.buffer = buf;
  const f = a.createBiquadFilter();
  f.type = "highpass";
  f.frequency.value = hp;
  const g = a.createGain();
  g.gain.value = gain;
  src.connect(f).connect(g).connect(a.destination);
  src.start(t);
}

export const sfx = {
  // A correct answer: a bright bell.
  ding() {
    tone(1318, 0, 0.9, { type: "triangle", gain: 0.35 });
    tone(1976, 0, 0.7, { type: "sine", gain: 0.15 });
    tone(2637, 0.02, 0.5, { type: "sine", gain: 0.06 });
  },
  // A strike: a low, harsh buzz.
  buzzer() {
    tone(110, 0, 0.75, { type: "sawtooth", gain: 0.3 });
    tone(116, 0, 0.75, { type: "square", gain: 0.12 });
  },
  // Suspense while the answer is checked: a quick drum roll.
  suspense(ms = 1400) {
    const n = Math.floor(ms / 70);
    for (let i = 0; i < n; i++) noise(i * 0.07, 0.06, 0.05 + 0.1 * (i / n), 300);
    tone(220, 0, ms / 1000, { type: "triangle", gain: 0.05, slide: 220 });
  },
  // Already on the board: a soft double blip.
  blip() {
    tone(660, 0, 0.12, { type: "sine", gain: 0.15 });
    tone(880, 0.12, 0.15, { type: "sine", gain: 0.15 });
  },
  // Be more specific: a questioning rise.
  clarify() {
    tone(440, 0, 0.18, { type: "triangle", gain: 0.2 });
    tone(587, 0.2, 0.3, { type: "triangle", gain: 0.2 });
  },
  // Fast Money duplicate: two low honks.
  duplicate() {
    tone(196, 0, 0.22, { type: "square", gain: 0.15 });
    tone(196, 0.3, 0.35, { type: "square", gain: 0.15 });
  },
  // Someone buzzed in.
  buzzIn() { tone(880, 0, 0.25, { type: "square", gain: 0.12 }); },
  // Screen change.
  whoosh() { noise(0, 0.45, 0.08, 1500); tone(300, 0, 0.4, { type: "sine", gain: 0.05, slide: 500 }); },
  // Round won.
  fanfare() {
    [523, 659, 784, 1047].forEach((f, i) => tone(f, i * 0.12, 0.4, { type: "triangle", gain: 0.22 }));
  },
  // Game won.
  bigFanfare() {
    const notes = [523, 659, 784, 1047, 784, 1047, 1319];
    notes.forEach((f, i) => tone(f, i * 0.14, i === notes.length - 1 ? 1.2 : 0.35, { type: "triangle", gain: 0.25 }));
    notes.forEach((f, i) => tone(f / 2, i * 0.14, 0.3, { type: "sine", gain: 0.1 }));
  },
  tick() { tone(1200, 0, 0.05, { type: "square", gain: 0.08 }); },
  timeUp() {
    tone(150, 0, 1.2, { type: "sawtooth", gain: 0.25 });
    tone(155, 0, 1.2, { type: "sawtooth", gain: 0.12 });
  },
  // A revealed Fast Money answer that scored nothing.
  zero() { tone(180, 0, 0.35, { type: "triangle", gain: 0.2, slide: -60 }); },
};
