// The TV: the show everyone watches. It only displays; the phone drives.
import { connect, postJSON } from "./net.js";
import { h, replace, sleep, teamClass } from "./dom.js";
import { sfx, unlock, ready } from "./sound.js";

const stage = document.getElementById("stage");
const STORE = "feud.tv";

const app = {
  conn: null,
  state: null,
  pair: null,
  lastSeq: -1,
  key: null,
  screen: null,
  queue: [],
  busy: false,
  overlays: { pause: null, pair: null, flash: null },
};

// --- scaling: the stage is a fixed 1920x1080 canvas scaled to the window ---
function fit() {
  const s = Math.min(window.innerWidth / 1920, window.innerHeight / 1080);
  stage.style.transform = `translate(-50%, -50%) scale(${s})`;
}
window.addEventListener("resize", fit);
fit();

// --- sound and keyboard ---
function soundHint() {
  document.getElementById("sound-hint").hidden = ready();
}
for (const ev of ["click", "keydown", "touchstart"]) {
  window.addEventListener(ev, () => { unlock(); setTimeout(soundHint, 100); });
}
setInterval(soundHint, 2000);
window.addEventListener("keydown", (e) => {
  if (e.key === "f" || e.key === "F") {
    if (document.fullscreenElement) document.exitFullscreen();
    else document.documentElement.requestFullscreen().catch(() => {});
  } else if ((e.key === "p" || e.key === "P") && app.conn) {
    app.conn.op("showPairing");
  } else if (e.key === "Escape" && app.conn) {
    app.conn.op("cancelPairing");
  }
});

// --- connection ---
async function start() {
  let creds = null;
  try { creds = JSON.parse(localStorage.getItem(STORE)); } catch { /* none */ }
  if (!creds || !creds.session) {
    const r = await postJSON("/api/sessions");
    if (!r.ok) {
      replace(stage, h("div.screen.center", brand(true), h("p.big", r.data.error || "The server didn't answer. Refresh to try again.")));
      setTimeout(start, 10000);
      return;
    }
    creds = r.data;
    localStorage.setItem(STORE, JSON.stringify(creds));
  }
  app.conn = connect({
    session: creds.session,
    role: "tv",
    token: creds.token,
    onMessage: (msg) => { if (msg.type === "state") enqueue(msg); },
    onStatus: (s) => { document.getElementById("offline").hidden = s === "online"; },
    onInvalid: () => { localStorage.removeItem(STORE); app.lastSeq = -1; start(); },
  });
}

function enqueue(msg) {
  app.queue.push(msg);
  if (!app.busy) drain();
}

// drain shows states in order, playing each new guess before the board changes.
async function drain() {
  app.busy = true;
  while (app.queue.length) {
    let msg = app.queue.shift();
    const ev = msg.state.event;
    const fresh = app.lastSeq >= 0 && ev.seq > app.lastSeq;
    // Skip intermediate states that carry nothing to animate.
    if (!(fresh && ev.kind === "guess")) {
      while (app.queue.length && app.queue[0].state.event.seq === ev.seq) msg = app.queue.shift();
    }
    const prev = app.state;
    app.lastSeq = Math.max(app.lastSeq, ev.seq);
    if (fresh && ev.kind === "guess") await animateGuess(ev, msg.state, prev);
    show(msg, prev);
    if (fresh) {
      effects(ev, msg.state, prev);
      window.dispatchEvent(new CustomEvent("feud:event", { detail: { event: ev, state: msg.state, prev } }));
    }
  }
  app.busy = false;
}

// --- rendering ---
function screenKey(s) {
  switch (s.phase) {
    case "faceoff": case "play_or_pass": case "play": case "steal": case "round_over":
      return "board:" + (s.round ? s.round.number : 0);
    case "fm_reveal": case "finale":
      return s.phase;
    default:
      return s.phase;
  }
}

function show(msg, prev) {
  const s = msg.state;
  app.state = s;
  app.pair = msg.pair || null;
  const key = screenKey(s);
  if (key !== app.key || !app.screen || !app.screen.update) {
    const builder = screens[s.phase] || screens.unknown;
    app.screen = builder(s, prev);
    app.key = key;
    replace(stage, app.screen.el);
  }
  if (app.screen.update) app.screen.update(s, prev);
  overlays(s);
  // Themes decorate the screen that's showing.
  window.dispatchEvent(new CustomEvent("feud:screen", { detail: { state: s, screen: app.screen.el } }));
}

function overlays(s) {
  // Pause
  if (s.paused && !app.overlays.pause) {
    app.overlays.pause = h("div.overlay.pause", h("div.overlay-card", h("h2", "Paused"), h("p", "The game will continue shortly.")));
    stage.append(app.overlays.pause);
  } else if (!s.paused && app.overlays.pause) {
    app.overlays.pause.remove();
    app.overlays.pause = null;
  }
  if (app.overlays.pause && !app.overlays.pause.isConnected) stage.append(app.overlays.pause);
  // Pairing another phone, asked for from the TV
  const wantPair = app.pair && app.pair.for === "tv" && s.phase !== "welcome";
  if (app.overlays.pair && (!wantPair || app.overlays.pair.dataset.code !== app.pair.code)) {
    app.overlays.pair.remove();
    app.overlays.pair = null;
  }
  if (wantPair && !app.overlays.pair) {
    app.overlays.pair = h("div.overlay.pairing", { "data-code": app.pair.code },
      h("div.overlay-card", h("h2", "Pair a new controller"), pairBlock(app.pair), h("p.small", "Press Esc to close")));
    stage.append(app.overlays.pair);
  }
  if (app.overlays.pair && !app.overlays.pair.isConnected) stage.append(app.overlays.pair);
}

function flash(text, cls = "", ms = 1600) {
  if (app.overlays.flash) app.overlays.flash.remove();
  const el = h("div.flash" + (cls ? "." + cls : ""), text);
  app.overlays.flash = el;
  stage.append(el);
  setTimeout(() => { el.remove(); if (app.overlays.flash === el) app.overlays.flash = null; }, ms);
}

function pairBlock(p) {
  const url = `${location.host}${p.url}`;
  return h("div.pair",
    h("img.qr", { src: p.qr, alt: "QR code to pair a phone" }),
    h("div.pair-text",
      h("p", "Scan with your phone camera"),
      h("p.small", "or open"),
      h("p.url", url),
      h("p.small", "code"),
      h("p.code", p.code)));
}

function teamPanel(team, t) {
  return h("div.team-panel." + teamClass(t),
    h("div.team-name", team.name),
    h("div.team-score", String(team.score)));
}

function playerList(team) {
  return h("ul.players", team.players.map((p) => h("li", p.name)));
}

function confetti(el) {
  const colors = ["#ffc83d", "#ff4d6d", "#3fa9ff", "#ffffff", "#7cf29c"];
  const box = h("div.confetti");
  for (let i = 0; i < 90; i++) {
    box.append(h("i", {
      style: {
        left: Math.random() * 100 + "%",
        background: colors[i % colors.length],
        animationDelay: Math.random() * 2.5 + "s",
        animationDuration: 2.5 + Math.random() * 2.5 + "s",
        transform: `rotate(${Math.random() * 360}deg)`,
      },
    }));
  }
  el.append(box);
}

// brand is the logo and the two-line wordmark; small for loading screens.
function brand(small) {
  return h(small ? "div.brand.small" : "div.brand",
    h("img.brand-mark", { src: "/static/logo.svg", alt: "" }),
    h("h1.title.glow.wordmark", h("span.wm-top", "Domestic"), h("span.wm-main", "Dispute")));
}

// --- screens ---
const screens = {
  unknown(s) {
    return { el: h("div.screen.center", brand(true), h("p.big", "Loading…")) };
  },

  welcome() {
    const el = h("div.screen.center.welcome", brand(false), h("p.tagline", "Two teams. One survey. No peace at home."), h("div.pair-slot"));
    return {
      el,
      update() {
        const slot = el.querySelector(".pair-slot");
        const code = app.pair ? app.pair.code : "";
        if (slot.dataset.code === code) return;
        slot.dataset.code = code;
        replace(slot, app.pair ? pairBlock(app.pair) : h("p.big", "Getting a pairing code…"));
      },
    };
  },

  lobby() {
    const el = h("div.screen.lobby");
    return {
      el,
      update(s) {
        replace(el,
          h("h1.heading", "Pick your teams"),
          h("div.lobby-teams", s.teams.map((team, t) =>
            h("div.lobby-team." + teamClass(t),
              h("h2", team.name),
              team.players.length ? playerList(team) : h("p.empty", "No players yet")))),
          h("p.hint", "Set up the teams on the controller phone, then start the game."));
      },
    };
  },

  intro(s) {
    const el = h("div.screen.center.intro",
      h("h1.heading", "Tonight's showdown"),
      h("div.versus",
        h("div.vs-team." + teamClass(0), h("h2", s.teams[0].name), playerList(s.teams[0])),
        h("div.vs", "VS"),
        h("div.vs-team." + teamClass(1), h("h2", s.teams[1].name), playerList(s.teams[1]))),
      h("p.hint", "Players take turns in this order."));
    return { el };
  },

  round_intro(s) {
    const r = s.round;
    const fo = r.faceoff.players;
    const el = h("div.screen.center.round-intro",
      h("h1.round-title" + (r.sudden ? ".sudden" : ""), r.sudden ? "Sudden Death" : `Round ${r.number}`),
      h("p.multiplier", r.multiplier > 1 ? `${["", "", "Double", "Triple"][r.multiplier]} points!` : "Single points"),
      r.sudden ? h("p.hint", "Only the face-off counts. The higher answer wins the game.") : null,
      h("div.matchup",
        h("div.contestant." + teamClass(0), h("span.small", s.teams[0].name), h("b", fo[0].name)),
        h("div.vs", "VS"),
        h("div.contestant." + teamClass(1), h("span.small", s.teams[1].name), h("b", fo[1].name))),
      h("p.hint", "Face-off contestants: hands on your buzzers!"));
    return { el };
  },

  faceoff: board, play_or_pass: board, play: board, steal: board, round_over: board,

  game_over(s) {
    const w = s.game.winner;
    const el = h("div.screen.center.celebrate." + teamClass(w),
      h("p.small-caps", "Winner"),
      h("h1.winner", s.teams[w].name),
      h("div.final-scores", s.teams.map((t, i) => h("div.final." + teamClass(i), h("span", t.name), h("b", String(t.score))))),
      h("p.hint", "Next up: Fast Money!"));
    confetti(el);
    return { el };
  },

  fm_setup(s) {
    const t = s.fm.team;
    return { el: h("div.screen.center.fm-setup",
      h("h1.fm-title", "Fast Money"),
      h("p.big", `${s.teams[t].name}, choose two players.`),
      h("p.hint", "Five questions. Two players. 200 points to win.")) };
  },

  fm_ready(s) {
    const fm = s.fm;
    const p = fm.contestants[fm.turn];
    const el = h("div.screen.center.fm-ready",
      h("h1.fm-title", "Fast Money"),
      h("p.small-caps", fm.turn === 0 ? "First player" : "Second player"),
      h("h2.fm-name", p.name),
      h("p.big", `${fm.seconds[fm.turn]} seconds on the clock`),
      fm.turn === 0
        ? h("p.warn", `${fm.contestants[1].name}, please leave the room until it's your turn.`)
        : h("p.warn", `Welcome back, ${p.name}! Don't repeat your teammate's answers.`));
    return { el };
  },

  fm_turn: fmTurn,

  fm_review(s) {
    return { el: h("div.screen.center.fm-ready",
      h("h1.fm-title", "Time!"),
      h("p.big", "Checking the answers…"),
      s.fm.turn === 0 ? h("p.hint", "Keep the second player out of the room.") : null) };
  },

  fm_reveal: fmReveal,
  finale,
  highlights,
};

// --- the board ---
function board(s) {
  const refs = {};
  refs.label = h("div.pill.round-label");
  refs.bank = h("div.bank", h("span.small-caps", "Bank"), h("b", "0"));
  refs.strikes = h("div.strikes");
  refs.qualifiers = h("div.qualifiers");
  refs.question = h("div.question");
  refs.slots = h("div.slots");
  refs.teams = [teamPanel(s.teams[0], 0), teamPanel(s.teams[1], 1)];
  refs.status = h("div.status");
  refs.summary = null;
  const el = h("div.screen.board-screen",
    h("div.topbar", refs.label, refs.bank, refs.strikes),
    h("div.question-box", refs.qualifiers, refs.question),
    refs.slots,
    h("div.bottombar", refs.teams[0], refs.status, refs.teams[1]));
  let slotEls = [];
  let shownBefore = null;
  let summaryTimer = null;

  function buildSlots(n) {
    slotEls = [];
    const rows = Math.ceil(n / 2);
    refs.slots.style.gridTemplateRows = `repeat(${rows}, 1fr)`;
    replace(refs.slots);
    for (let i = 0; i < n; i++) {
      const slot = h("div.slot", { style: { gridColumn: i < rows ? "1" : "2", gridRow: String((i % rows) + 1) } },
        h("div.slot-inner", h("div.slot-front", h("span.slot-n", String(i + 1))), h("div.slot-back", h("span.slot-text"), h("span.slot-pts"))));
      slotEls.push(slot);
      refs.slots.append(slot);
    }
  }

  return {
    el,
    update(s, prev) {
      const r = s.round;
      refs.label.textContent = r.label;
      refs.bank.querySelector("b").textContent = String(r.bank);
      replace(refs.strikes, [0, 1, 2].map((i) => h("span.strike" + (i < r.strikes ? ".on" : ""), "✕")));
      refs.strikes.hidden = r.sudden;
      replace(refs.qualifiers, (r.qualifiers || []).join(" · "));
      refs.question.textContent = r.question || "";
      refs.question.classList.toggle("long", (r.question || "").length > 70);
      if (slotEls.length !== r.slots.length) { buildSlots(r.slots.length); shownBefore = null; }
      const animate = shownBefore !== null;
      let missedDelay = 0;
      r.slots.forEach((slot, i) => {
        const elSlot = slotEls[i];
        const was = shownBefore ? shownBefore[i] : false;
        elSlot.querySelector(".slot-text").textContent = slot.shown ? slot.text : "";
        elSlot.querySelector(".slot-pts").textContent = slot.shown ? String(slot.points) : "";
        elSlot.classList.toggle("missed", !!slot.missed);
        if (slot.shown && !was && animate && slot.missed) {
          missedDelay += 350;
          setTimeout(() => elSlot.classList.add("shown", "flip"), missedDelay);
        } else if (slot.shown && !was && animate) {
          elSlot.classList.add("shown", "flip");
        } else {
          elSlot.classList.toggle("shown", slot.shown);
        }
      });
      shownBefore = r.slots.map((x) => x.shown);
      s.teams.forEach((team, t) => {
        refs.teams[t].querySelector(".team-name").textContent = team.name;
        refs.teams[t].querySelector(".team-score").textContent = String(team.score);
        refs.teams[t].classList.toggle("active", r.active === t && s.phase !== "round_over");
      });
      refs.status.className = "status " + teamClass(r.active);
      replace(refs.status, statusLine(s));
      if (s.phase === "round_over" && !refs.summary && !summaryTimer) {
        summaryTimer = setTimeout(() => {
          refs.summary = summaryCard(app.state);
          if (app.state.phase === "round_over") el.append(refs.summary);
        }, missedDelay + (animate ? 1800 : 300));
      }
      if (s.phase !== "round_over" && refs.summary) { refs.summary.remove(); refs.summary = null; }
    },
  };
}

function statusLine(s) {
  const r = s.round;
  const fo = r.faceoff;
  const team = (t) => s.teams[t].name;
  switch (s.phase) {
    case "faceoff":
      if (fo.turn < 0) {
        return [h("div.status-main", `${fo.players[0].name} vs ${fo.players[1].name}`), h("div.status-sub", r.sudden ? "Sudden death face-off: buzz in!" : "Face-off: buzz in!")];
      }
      return [h("div.status-main", fo.players[fo.turn].name), h("div.status-sub", `answering for ${team(fo.turn)}`)];
    case "play_or_pass":
      return [h("div.status-main", `${team(fo.winner)} won the face-off`), h("div.status-sub", "Play or pass?")];
    case "play":
      return [h("div.status-main", r.active_player ? r.active_player.name : ""), h("div.status-sub", `${team(r.control)} is playing`)];
    case "steal":
      return [h("div.status-main", `${team(1 - r.control)}: steal!`), h("div.status-sub", "Talk it over. One answer wins the bank.")];
    case "round_over":
      return [h("div.status-main", `${team(r.winner)} +${r.awarded}`), h("div.status-sub", r.sudden ? "wins sudden death" : "wins the round")];
  }
  return "";
}

function summaryCard(s) {
  const sum = s.summary;
  if (!sum) return h("div");
  const w = sum.winner;
  return h("div.summary-card." + teamClass(w),
    h("h2", `${s.teams[w].name} wins the round!`),
    h("p.summary-points", `+${sum.awarded}`, sum.multiplier > 1 ? h("span.small", ` (${sum.bank} × ${sum.multiplier})`) : null),
    h("div.final-scores", s.teams.map((t, i) => h("div.final." + teamClass(i), h("span", t.name), h("b", String(t.score))))),
    sum.notes && sum.notes.length ? h("ul.notes", sum.notes.map((n) => h("li", n))) : null,
    sum.game_over
      ? h("p.next", "That's the game!")
      : h("p.next", h("span.small-caps", sum.next), h("br"), `${sum.matchup[0].name} vs ${sum.matchup[1].name}`));
}

// animateGuess plays the suspense and the ruling before the board changes.
async function animateGuess(ev, next, prev) {
  if (!prev || !app.screen || !stage.contains(app.screen.el)) return;
  const bubble = h("div.guess." + teamClass(ev.team), h("div.guess-text", `“${ev.text}”`));
  stage.append(bubble);
  sfx.suspense(1300);
  await sleep(1400);
  if (ev.outcome === "correct") {
    bubble.classList.add("good");
    sfx.ding();
    await sleep(350);
    bubble.remove();
    return;
  }
  if (ev.outcome === "incorrect") {
    const prevPhase = prev.phase;
    const count = prevPhase === "play" ? Math.max(1, ev.strikes) : 1;
    const xs = h("div.big-x", Array.from({ length: count }, () => h("span", "✕")));
    bubble.remove();
    stage.append(xs);
    sfx.buzzer();
    await sleep(1300);
    xs.remove();
    return;
  }
  if (ev.outcome === "revealed") {
    replace(bubble, h("div.guess-text", `“${ev.text}”`), h("div.guess-note", "Already on the board!"));
    sfx.blip();
    await sleep(1500);
  } else if (ev.outcome === "clarify") {
    replace(bubble, h("div.guess-text", `“${ev.text}”`), h("div.guess-note", "Be more specific!"));
    sfx.clarify();
    await sleep(1800);
  }
  bubble.remove();
}

// effects plays the sound for an event once its state is on screen.
function effects(ev, s, prev) {
  const phaseChanged = !prev || prev.phase !== s.phase;
  switch (ev.kind) {
    case "guess":
      if (s.phase === "round_over" && phaseChanged) setTimeout(() => sfx.fanfare(), 700);
      if (s.phase === "steal" && phaseChanged) setTimeout(() => sfx.whoosh(), 300);
      if (s.phase === "play_or_pass" && phaseChanged) setTimeout(() => sfx.fanfare(), 300);
      break;
    case "buzz": sfx.buzzIn(); break;
    case "round_intro": case "question": case "intro": case "fm_setup": case "fm_ready": case "fm_reveal_start": case "undo": case "skip":
      sfx.whoosh(); break;
    case "play": case "pass": case "forgive": case "contestant": case "score": sfx.blip(); break;
    case "game_won": case "finale": sfx.bigFanfare(); break;
    case "highlights": case "paired": sfx.fanfare(); break;
    case "fm_start": sfx.whoosh(); break;
    case "fm_answer": sfx.blip(); break;
    case "fm_pass": sfx.tick(); break;
    case "fm_duplicate": sfx.duplicate(); flash("Duplicate! Try again.", "warn"); break;
    case "fm_clarify": sfx.clarify(); flash("Be more specific!", "warn"); break;
    case "fm_time": sfx.timeUp(); break;
    case "fm_done": sfx.whoosh(); break;
    case "fm_reveal": if (ev.points > 0) sfx.ding(); else sfx.zero(); break;
  }
}

// --- Fast Money ---
function fmTurn(s) {
  const refs = {};
  refs.name = h("div.fm-turn-name");
  refs.timer = h("div.timer");
  refs.question = h("div.fm-question");
  refs.dots = h("div.dots");
  const el = h("div.screen.center.fm-turn", h("h1.fm-title.small-title", "Fast Money"), refs.name, refs.timer, refs.question, refs.dots);
  let deadline = 0;
  let running = false;
  let lastSec = -1;
  let raf = 0;
  function tick() {
    if (!el.isConnected) return;
    const ms = running ? Math.max(0, deadline - performance.now()) : app.state.fm.remaining_ms;
    const sec = Math.ceil(ms / 1000);
    refs.timer.textContent = String(sec);
    refs.timer.classList.toggle("low", sec <= 10);
    if (running && sec !== lastSec && sec <= 5 && sec > 0) sfx.tick();
    lastSec = sec;
    raf = requestAnimationFrame(tick);
  }
  return {
    el,
    update(s) {
      const fm = s.fm;
      refs.name.textContent = fm.contestants[fm.turn].name;
      refs.question.textContent = fm.question || "";
      replace(refs.dots, (fm.progress || []).map((p, i) => h("span.dot." + p + (i === fm.current ? ".current" : ""), String(i + 1))));
      running = fm.running && !s.paused;
      deadline = performance.now() + fm.remaining_ms;
      cancelAnimationFrame(raf);
      tick();
    },
  };
}

function fmReveal(s) {
  const refs = { cells: [[], []] };
  refs.total = h("b", "0");
  refs.bar = h("div.progress-fill");
  const cols = [0, 1].map((t) => {
    const col = h("div.fm-col", h("h3", s.fm.contestants[t].name));
    for (let i = 0; i < 5; i++) {
      const cell = h("div.fm-cell", h("span.fm-ans"), h("span.fm-pts"));
      refs.cells[t].push(cell);
      col.append(cell);
    }
    return col;
  });
  refs.result = h("div.fm-result");
  const el = h("div.screen.fm-reveal",
    h("h1.fm-title.small-title", "Fast Money"),
    h("div.fm-board", cols),
    h("div.fm-total", h("span.small-caps", "Total"), refs.total, h("span.small", ` / ${s.fm.target}`)),
    h("div.progress", refs.bar),
    refs.result);
  let celebrated = false;
  let first = true; // a reloaded screen shows revealed answers without flipping them
  return {
    el,
    update(s) {
      const fm = s.fm;
      // A reloaded screen shows what's revealed without flipping; answers that
      // arrive live flip in one after another, after the last points land.
      const animate = !first || fm.step === 0;
      for (let t = 0; t < 2; t++) {
        let n = 0;
        (fm.rows[t] || []).forEach((row, i) => {
          const cell = refs.cells[t][i];
          const ans = cell.querySelector(".fm-ans");
          const pts = cell.querySelector(".fm-pts");
          if (row.shown && !cell.classList.contains("shown")) {
            ans.textContent = row.text || "—";
            cell.classList.add("shown");
            if (animate) {
              ans.style.animationDelay = `${(t === 1 ? 1200 : 300) + n++ * 250}ms`;
              ans.classList.add("flip");
            }
          }
          if (row.scored && !cell.classList.contains("scored")) {
            pts.textContent = row.duplicate ? "dup" : String(row.points);
            cell.classList.add("scored");
            cell.classList.toggle("zero", row.points === 0);
            if (!first) pts.classList.add("flip");
          }
        });
      }
      refs.total.textContent = String(fm.total);
      refs.bar.style.width = Math.min(100, (fm.total / fm.target) * 100) + "%";
      refs.bar.classList.toggle("won", fm.total >= fm.target);
      if (fm.final) {
        replace(refs.result, fm.won ? "200 reached! Fast Money is won!" : `${fm.target - fm.total} points short.`);
        refs.result.className = "fm-result " + (fm.won ? "won" : "lost");
        if (fm.won && !celebrated) { celebrated = true; confetti(el); if (!first) setTimeout(() => sfx.bigFanfare(), 400); }
      }
      first = false;
    },
  };
}

function finale(s) {
  const w = s.game.winner;
  const fm = s.fm;
  let fmLine = null;
  if (fm && !fm.skipped) {
    fmLine = h("div.fm-line" + (fm.won ? ".won" : ""),
      h("span.small-caps", "Fast Money"),
      h("b", `${fm.total} points`),
      h("span", fm.won ? `${fm.contestants[0].name} & ${fm.contestants[1].name} beat 200!` : `${fm.contestants[0].name} & ${fm.contestants[1].name} gave it their all`));
  }
  const el = h("div.screen.center.celebrate." + teamClass(w),
    h("p.small-caps", "Champions"),
    h("h1.winner", s.teams[w].name),
    h("ul.players.inline", s.teams[w].players.map((p) => h("li", p.name))),
    h("div.final-scores", s.teams.map((t, i) => h("div.final." + teamClass(i), h("span", t.name), h("b", String(t.score))))),
    fmLine);
  confetti(el);
  return { el };
}

function highlights(s) {
  const hl = s.highlights || { awards: [], tonight: [] };
  const el = h("div.screen.highlights",
    h("h1.heading", "Highlights"),
    h("div.awards", hl.awards.length ? hl.awards.map((a) =>
      h("div.award", h("div.award-title", a.title), h("div.award-names", a.names.join(" & ")), h("div.award-value", a.value)))
      : h("p.big", "What a game!")),
    hl.tonight.length ? h("div.tonight",
      h("h2", hl.games > 1 ? `Tonight's leaders · ${hl.games} games` : "Tonight's leaders"),
      h("ol.leaders", hl.tonight.map((l) => h("li", h("span.l-name", l.name), h("span.l-pts", `${l.points} pts`), h("span.l-acc", `${l.correct} right · ${l.accuracy}%`))))) : null);
  return { el };
}

start();
