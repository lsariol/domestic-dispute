// The controller phone: a remote for the operator, who plays too, so it never receives hidden answers.
import { connect, postJSON } from "./net.js";
import { h, replace, teamClass } from "./dom.js";

const main = document.getElementById("main");
const sheet = document.getElementById("sheet");
const STORE = "domestic-dispute.ctl";
const BRAND = "Domestic Dispute";
const JUDGE_DELAY = 1800; // matches the TV's suspense before a ruling shows

const app = { conn: null, state: null, pair: null, key: null, screen: null, lastSeq: -1, sheetOpen: null };

// --- helpers ---
let toastTimer = 0;
function toast(text, bad = true) {
  const el = document.getElementById("toast");
  el.textContent = text;
  el.className = bad ? "bad" : "good";
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 3500);
}

async function cmd(name, args) {
  const err = await app.conn.cmd(name, args);
  if (err) toast(err);
  return !err;
}

async function op(name) {
  const err = await app.conn.op(name);
  if (err) toast(err);
  return !err;
}

function btn(label, onclick, cls = "") {
  return h("button" + (cls ? "." + cls.split(" ").join(".") : ""), { type: "button", onclick }, label);
}

function teamName(t) { return app.state.teams[t].name; }

function setTitle(text) { document.getElementById("bar-title").textContent = text; }

function confirmThen(text, fn) { if (window.confirm(text)) fn(); }

// --- start: pair with a code, or reuse the saved pairing ---
async function start() {
  const m = location.pathname.match(/^\/r\/([A-Za-z0-9]{6})$/);
  let creds = null;
  try { creds = JSON.parse(localStorage.getItem(STORE)); } catch { /* none */ }
  if (m) {
    replace(main, h("div.center", h("p.lead", "Pairing with the TV…")));
    const r = await postJSON("/api/pair", { code: m[1] });
    if (r.ok) {
      creds = r.data;
      localStorage.setItem(STORE, JSON.stringify(creds));
    } else if (!creds) {
      replace(main, h("div.center", h("h1", "Couldn't pair"), h("p.lead", r.data.error || "Scan the code on the TV again.")));
      return;
    }
    history.replaceState(null, "", "/remote");
  }
  if (!creds) {
    replace(main, h("div.center", h("img.logo", { src: "/static/logo.svg", alt: "" }), h("h1", "Domestic Dispute"), h("p.lead", "Open Domestic Dispute on the TV and scan its code with this phone's camera.")));
    return;
  }
  app.conn = connect({
    session: creds.session,
    role: "controller",
    token: creds.token,
    onMessage,
    onStatus: (s) => { document.getElementById("bar-status").hidden = s === "online"; },
    onInvalid: unpaired,
  });
  document.getElementById("admin-btn").onclick = openAdmin;
}

function unpaired() {
  localStorage.removeItem(STORE);
  if (app.conn) app.conn.close();
  closeSheet();
  document.getElementById("admin-btn").hidden = true;
  setTitle(BRAND);
  replace(main, h("div.center", h("h1", "Not the controller"), h("p.lead", "This phone isn't paired any more. To control the game, scan the code on the TV.")));
}

function onMessage(msg) {
  if (msg.type === "revoked") { unpaired(); return; }
  if (msg.type !== "state") return;
  const prev = app.state;
  app.state = msg.state;
  app.pair = msg.pair || null;
  const ev = msg.state.event;
  const fresh = app.lastSeq >= 0 && ev.seq > app.lastSeq;
  app.lastSeq = Math.max(app.lastSeq, ev.seq);
  render(prev, fresh ? ev : null);
  if (app.sheetOpen) app.sheetOpen();
}

// --- rendering ---
const titles = {
  welcome: BRAND, lobby: "Teams", intro: "Showdown", round_intro: "Next round", faceoff: "Face-off",
  play_or_pass: "Play or pass", play: "Playing", steal: "Steal", round_over: "Round over", game_over: "Game over",
  fm_setup: "Fast Money", fm_ready: "Fast Money", fm_turn: "Fast Money", fm_review: "Check answers",
  fm_reveal: "Reveal", finale: "Champions", highlights: "Highlights",
};

function keyOf(s) {
  const r = s.round;
  switch (s.phase) {
    case "faceoff":
      return r.faceoff.turn < 0 ? `buzz:${r.number}` : `answer:${r.number}`;
    case "play": case "steal":
      return `answer:${r.number}`;
    case "fm_turn": case "fm_review":
      return `${s.phase}:${s.fm.turn}`;
  }
  return s.phase;
}

function render(prev, ev) {
  const s = app.state;
  setTitle(titles[s.phase] || BRAND);
  document.getElementById("admin-btn").hidden = s.phase === "welcome";
  const key = keyOf(s);
  if (key !== app.key || !app.screen || !app.screen.update) {
    app.screen = (screens[s.phase] || screens.unknown)(s);
    app.key = key;
    replace(main, app.screen.el);
  }
  if (app.screen.update) app.screen.update(s, ev, prev);
  if (s.paused) main.prepend(h("div.banner", "Paused — resume from the menu ☰"));
  else main.querySelector(".banner")?.remove();
}

function waitBox(title, text) {
  return { el: h("div.center", h("h1", title), text ? h("p.lead", text) : null) };
}

function nextButton(label) {
  return btn(label, () => cmd("next"), "primary big");
}

function questionCard(r) {
  return h("div.qcard", r.qualifiers && r.qualifiers.length ? h("div.qual", r.qualifiers.join(" · ")) : null, h("div.qtext", r.question || ""));
}

const screens = {
  unknown: () => waitBox(BRAND, "Loading…"),
  welcome: () => waitBox("Paired", "Waiting for the TV…"),
  lobby,
  intro(s) {
    return { el: h("div.stack",
      h("p.lead", "The TV is introducing both teams. Players take turns in the order shown there."),
      nextButton("Start round 1")) };
  },
  round_intro(s) {
    const r = s.round;
    const fo = r.faceoff.players;
    return { el: h("div.stack",
      h("h2", r.label),
      h("div.matchup", h("span." + teamClass(0), fo[0].name), h("b", " vs "), h("span." + teamClass(1), fo[1].name)),
      h("p.muted", "Get the face-off players to their buzzers, then show the question."),
      nextButton("Show the question")) };
  },
  faceoff(s) {
    const r = s.round;
    if (r.faceoff.turn >= 0) return answerScreen(s);
    const fo = r.faceoff.players;
    return { el: h("div.stack",
      questionCard(r),
      h("p.label", "Who buzzed in first?"),
      h("div.buzzers",
        [0, 1].map((t) => btn(h("span", h("b", fo[t].name), h("small", teamName(t))), () => cmd("buzz", { team: t }), "buzzer " + teamClass(t))))) };
  },
  play: answerScreen,
  steal: answerScreen,
  play_or_pass(s) {
    const w = s.round.faceoff.winner;
    return { el: h("div.stack",
      h("h2." + teamClass(w), `${teamName(w)} won the face-off`),
      h("p.lead", "Do they play the board or pass it?"),
      h("div.row", btn("Play", () => cmd("choose", { play: true }), "primary big"), btn("Pass", () => cmd("choose", { play: false }), "big"))) };
  },
  round_over(s) {
    const sum = s.summary;
    return { el: h("div.stack",
      h("h2." + teamClass(sum.winner), `${teamName(sum.winner)} +${sum.awarded}`),
      h("div.scores", s.teams.map((t, i) => h("div.score." + teamClass(i), h("span", t.name), h("b", String(t.score))))),
      h("p.muted", "Give everyone a moment with the summary on the TV."),
      nextButton(sum.game_over ? "Finish the game" : `Next: ${sum.next}`)) };
  },
  game_over(s) {
    const w = s.game.winner;
    return { el: h("div.stack",
      h("h2." + teamClass(w), `${teamName(w)} wins!`),
      nextButton("Play Fast Money"),
      btn("Skip Fast Money", () => cmd("skipFastMoney"), "ghost")) };
  },
  fm_setup: fmPick,
  fm_ready(s) {
    const fm = s.fm;
    const p = fm.contestants[fm.turn];
    return { el: h("div.stack",
      h("p.label", fm.turn === 0 ? "First player" : "Second player"),
      h("h2", p.name),
      h("p.lead", `${fm.seconds[fm.turn]} seconds. Type what they say as fast as you can; fix typos afterwards.`),
      fm.turn === 0 ? h("p.muted", `${fm.contestants[1].name} must be out of the room.`) : h("p.muted", "You'll see the first player's answer to each question, to spot duplicates."),
      btn("Start the clock", () => cmd("fmStart"), "primary big"),
      fm.turn === 0 ? btn("Change players", () => { app.key = null; app.screen = fmPick(s, true); replace(main, app.screen.el); }, "ghost") : null) };
  },
  fm_turn: fmTurn,
  fm_review: fmReview,
  fm_reveal(s) {
    const fm = s.fm;
    return { el: h("div.stack",
      h("p.lead", "Each player's answers are on the TV. Reveal their points one by one."),
      h("div.big-number", `${fm.total} / ${fm.target}`),
      fm.final
        ? nextButton("Celebrate")
        : h("div.stack", btn(fm.step < 5 ? `Points for ${fm.contestants[0].name}'s answer ${fm.step + 1}` : `Points for ${fm.contestants[1].name}'s answer ${fm.step - 4}`, () => cmd("fmReveal"), "primary big"),
          btn("Reveal everything", () => cmd("fmRevealAll"), "ghost"))) };
  },
  finale: () => ({ el: h("div.stack", h("h2", "Champions!"), nextButton("Show the highlights")) }),
  highlights: () => ({ el: h("div.stack", h("p.lead", "Highlights are on the TV."), nextButton("Back to the teams")) }),
};

// --- lobby ---
function lobby(s) {
  const lists = [];
  const nameInputs = [];
  const el = h("div.stack.lobby");
  for (let t = 0; t < 2; t++) {
    const nameInput = h("input.team-name-input", { value: s.teams[t].name, maxlength: 24, "aria-label": "Team name", enterkeyhint: "done" });
    nameInput.addEventListener("change", () => cmd("setTeamName", { team: t, text: nameInput.value }));
    nameInputs.push(nameInput);
    const list = h("div.chips", { "data-team": t });
    lists.push(list);
    const add = h("input", { placeholder: "Add a player", maxlength: 24, enterkeyhint: "done", autocomplete: "off" });
    const form = h("form.add", { onsubmit: async (e) => {
      e.preventDefault();
      if (!add.value.trim()) return;
      if (await cmd("addPlayer", { team: t, text: add.value })) add.value = "";
      add.focus();
    } }, add, h("button.primary", { type: "submit" }, "Add"));
    el.append(h("section.team-card." + teamClass(t), nameInput, list, form));
  }
  el.append(h("div.row", btn("Shuffle teams", () => cmd("shuffleTeams")), btn("Start game", () => cmd("startGame"), "primary")));
  el.append(h("p.muted.small", "Tap a player to rename, move or remove them, or drag them by ⠿ to the other team."));
  return {
    el,
    update(s) {
      s.teams.forEach((team, t) => {
        if (document.activeElement !== nameInputs[t]) nameInputs[t].value = team.name;
        replace(lists[t], team.players.length
          ? team.players.map((p) => chip(p, t))
          : h("p.muted", "No players yet"));
      });
    },
  };
}

function chip(p, t) {
  const handle = h("span.handle", "⠿");
  const el = h("div.chip", { "data-id": p.id }, handle, h("span.chip-name", p.name));
  el.addEventListener("click", (e) => { if (e.target !== handle) playerSheet(p, t); });
  handle.addEventListener("pointerdown", (e) => startDrag(e, p, el));
  return el;
}

function startDrag(e, p, chipEl) {
  e.preventDefault();
  const ghost = chipEl.cloneNode(true);
  ghost.classList.add("ghost");
  document.body.append(ghost);
  chipEl.classList.add("dragging");
  const move = (ev) => { ghost.style.left = ev.clientX - 40 + "px"; ghost.style.top = ev.clientY - 24 + "px"; };
  move(e);
  const up = (ev) => {
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", up);
    window.removeEventListener("pointercancel", up);
    ghost.remove();
    chipEl.classList.remove("dragging");
    const target = document.elementFromPoint(ev.clientX, ev.clientY);
    const card = target && target.closest(".team-card");
    if (!card) return;
    const list = card.querySelector(".chips");
    const team = Number(list.dataset.team);
    let index = 0;
    for (const c of list.querySelectorAll(".chip")) {
      if (c.dataset.id === p.id) continue;
      const r = c.getBoundingClientRect();
      if (ev.clientY > r.top + r.height / 2) index++;
    }
    cmd("movePlayer", { player: p.id, team, index });
  };
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", up);
  window.addEventListener("pointercancel", up);
}

function playerSheet(p, t) {
  const input = h("input", { value: p.name, maxlength: 24, enterkeyhint: "done" });
  openSheet(() => [
    h("h2", p.name),
    h("form.add", { onsubmit: async (e) => { e.preventDefault(); if (await cmd("renamePlayer", { player: p.id, text: input.value })) closeSheet(); } },
      input, h("button.primary", { type: "submit" }, "Rename")),
    btn(`Move to ${teamName(1 - t)}`, async () => { if (await cmd("movePlayer", { player: p.id, team: 1 - t, index: -1 })) closeSheet(); }),
    btn("Remove from the game", async () => { if (await cmd("removePlayer", { player: p.id })) closeSheet(); }, "danger"),
  ], false);
}

// --- answering ---
function answerScreen(s) {
  const refs = {};
  refs.q = h("div");
  refs.who = h("div.who");
  refs.strikes = h("div.strikes-row");
  refs.feedback = h("div.feedback");
  refs.input = h("input.answer", { placeholder: "Type their answer", autocomplete: "off", autocapitalize: "off", enterkeyhint: "send", maxlength: 80, "aria-label": "Answer" });
  const form = h("form.answer-form", { onsubmit: async (e) => {
    e.preventDefault();
    const text = refs.input.value.trim();
    if (!text) return;
    refs.input.disabled = true;
    const ok = await cmd("answer", { text });
    refs.input.disabled = false;
    if (ok) refs.input.value = "";
    refs.input.focus();
  } }, refs.input, h("button.primary.big", { type: "submit" }, "Submit"));
  const el = h("div.stack", refs.q, refs.who, refs.strikes, form, refs.feedback);
  let judging = 0;
  return {
    el,
    update(s, ev) {
      const r = s.round;
      replace(refs.q, questionCard(r));
      const t = r.active;
      refs.who.className = "who " + teamClass(t);
      const name = r.active_player ? r.active_player.name : "";
      replace(refs.who,
        s.phase === "steal" ? h("span", h("small", `${teamName(t)} — steal attempt`), h("b", "Team answer")) :
        h("span", h("small", s.phase === "faceoff" ? `Face-off · ${teamName(t)}` : teamName(t)), h("b", name)));
      replace(refs.strikes, s.phase === "play" ? [0, 1, 2].map((i) => h("span" + (i < r.strikes ? ".on" : ""), "✕")) : "");
      if (ev && ev.kind === "guess") {
        clearTimeout(judging);
        replace(refs.feedback, h("span.muted", `Judging “${ev.text}”…`));
        judging = setTimeout(() => replace(refs.feedback, ruling(ev)), JUDGE_DELAY);
      }
    },
  };
}

function ruling(ev) {
  switch (ev.outcome) {
    case "correct": return h("span.good", `✓ “${ev.text}” is on the board: #${ev.slot + 1}, ${ev.points} points`);
    case "incorrect": return h("span.bad", `✕ “${ev.text}” isn't on the board`);
    case "revealed": return h("span.warn", `“${ev.text}” is already on the board. Ask for another answer.`);
    case "clarify": return h("span.warn", `“${ev.text}” needs to be more specific. Ask them to try again.`);
  }
  return "";
}

// --- Fast Money ---
function fmPick(s, again) {
  const fm = s.fm;
  const picked = again && fm.contestants[0].id ? [fm.contestants[0].id, fm.contestants[1].id] : [];
  const list = h("div.pick");
  const go = btn("Confirm players", () => cmd("fmChoose", { players: picked }), "primary big");
  function draw() {
    replace(list, (fm.eligible || []).map((p) => {
      const i = picked.indexOf(p.id);
      return btn(h("span", p.name, i >= 0 ? h("b.badge", i === 0 ? "1st" : "2nd") : null), () => {
        const k = picked.indexOf(p.id);
        if (k >= 0) picked.splice(k, 1); else if (picked.length < 2) picked.push(p.id);
        draw();
      }, "pick-item" + (i >= 0 ? " on" : ""));
    }));
    go.disabled = picked.length !== 2;
  }
  draw();
  return { el: h("div.stack",
    h("p.lead", `${teamName(fm.team)} picks two players. Tap the first player, then the second.`),
    list, go) };
}

function fmTurn(s) {
  const refs = {};
  refs.timer = h("div.fm-timer");
  refs.name = h("div.muted");
  refs.q = h("div.qcard.fm-q");
  refs.prior = h("div.prior");
  refs.feedback = h("div.feedback");
  refs.pills = h("div.pills");
  refs.input = h("input.answer", { placeholder: "What did they say?", autocomplete: "off", autocapitalize: "off", enterkeyhint: "send", maxlength: 80, "aria-label": "Answer" });
  const submit = async (e) => {
    e && e.preventDefault();
    const text = refs.input.value.trim();
    if (!text) return;
    const ok = await cmd("fmAnswer", { text });
    if (ok) refs.input.value = "";
    refs.input.focus();
  };
  const form = h("form.answer-form", { onsubmit: submit }, refs.input,
    h("div.row", h("button.primary.big", { type: "submit" }, "Submit"), btn("Pass", async () => { await cmd("fmPass"); refs.input.value = ""; refs.input.focus(); }, "big")));
  const el = h("div.stack.fm", h("div.fm-head", refs.timer, refs.name), refs.q, refs.prior, form, refs.feedback, refs.pills,
    btn("End turn now", () => confirmThen("End this turn now?", () => cmd("fmEnd")), "ghost"));
  let deadline = 0;
  let running = false;
  const tick = () => {
    if (!el.isConnected) { clearInterval(timer); return; }
    const ms = running ? Math.max(0, deadline - performance.now()) : app.state.fm.remaining_ms;
    refs.timer.textContent = String(Math.ceil(ms / 1000));
    refs.timer.classList.toggle("low", ms <= 10000);
  };
  const timer = setInterval(tick, 200);
  return {
    el,
    update(s, ev) {
      const fm = s.fm;
      running = fm.running && !s.paused;
      deadline = performance.now() + fm.remaining_ms;
      tick();
      refs.name.textContent = `${fm.contestants[fm.turn].name} · question ${fm.current + 1} of 5`;
      refs.q.textContent = fm.question || "";
      const c = s.control;
      replace(refs.prior, fm.turn === 1 && c && c.prior ? [h("small", `${fm.contestants[0].name} said`), h("b", c.prior)] : "");
      replace(refs.pills, (fm.progress || []).map((p, i) => btn(String(i + 1), () => cmd("fmGoto", { index: i }), `pill ${p}${i === fm.current ? " current" : ""}`)));
      if (ev) {
        if (ev.kind === "fm_duplicate") replace(refs.feedback, h("span.bad", "Duplicate! Ask for another answer."));
        else if (ev.kind === "fm_clarify") replace(refs.feedback, h("span.warn", "Too vague. Ask them to be more specific."));
        else if (ev.kind === "fm_answer") replace(refs.feedback, h("span.good", "✓ Saved"));
        else if (ev.kind === "fm_pass") replace(refs.feedback, h("span.muted", "Passed. It comes back at the end."));
      }
    },
  };
}

function fmReview(s) {
  const fm = s.fm;
  const rows = h("div.review");
  const inputs = [];
  (s.control.entries || []).forEach((e, i) => {
    const input = h("input", { value: e.text, disabled: !e.done, placeholder: e.done ? "" : "No answer in time", maxlength: 80, autocomplete: "off" });
    input.addEventListener("change", () => cmd("fmEdit", { index: i, text: input.value }));
    inputs.push(input);
    rows.append(h("label.review-row", h("span.rq", `${i + 1}. ${e.question}`), input));
  });
  const el = h("div.stack",
    h("p.lead", `Time! Fix any typos in ${fm.contestants[fm.turn].name}'s answers. Answers can't be added after the clock.`),
    rows,
    btn(fm.turn === 0 ? `Lock in and bring in ${fm.contestants[1].name}` : "Lock in and reveal", () => cmd("fmFinalize"), "primary big"));
  return {
    el,
    update(s) {
      (s.control.entries || []).forEach((e, i) => {
        if (inputs[i] && document.activeElement !== inputs[i]) inputs[i].value = e.text;
      });
    },
  };
}

// --- the menu ---
function openSheet(build, refresh = true) {
  const draw = () => {
    replace(sheet, h("div.sheet-card", h("button.close", { type: "button", onclick: closeSheet, "aria-label": "Close" }, "✕"), build()));
  };
  draw();
  sheet.hidden = false;
  app.sheetOpen = refresh ? draw : null;
}

function closeSheet() {
  sheet.hidden = true;
  replace(sheet);
  app.sheetOpen = null;
}
sheet.addEventListener("click", (e) => { if (e.target === sheet) closeSheet(); });

function openAdmin() {
  const scoreInputs = {};
  let fix = null; // kept across redraws so typing survives state updates
  openSheet(() => {
    const s = app.state;
    if (!s) return [];
    const inGame = !!s.game;
    const parts = [h("h2", "Game menu")];
    const c = s.control || {};

    if (app.pair && app.pair.for === "controller") {
      parts.push(h("section.menu-sec",
        h("h3", "Hand over the controller"),
        h("p.muted", "Scan this with the other phone. This phone stops being the controller once it does."),
        h("img.qr", { src: app.pair.qr, alt: "QR code for the other phone" }),
        h("p.code", app.pair.code),
        btn("Cancel", () => op("cancelPairing"), "ghost")));
      return parts;
    }

    if (inGame) {
      parts.push(h("div.row",
        s.paused ? btn("Resume", () => cmd("resume"), "primary") : btn("Pause", () => cmd("pause")),
        btn("Undo last action", () => cmd("undo"), c.can_undo ? "" : "disabled")));
    }

    if (c.last_guess && ["faceoff", "play", "steal", "play_or_pass", "round_over"].includes(s.phase)) {
      const g = c.last_guess;
      fix = fix || h("input", { placeholder: "Corrected wording", maxlength: 80, autocomplete: "off" });
      parts.push(h("section.menu-sec",
        h("h3", "Correct the last ruling"),
        h("p", `“${g.text}” was ruled `, h("b", { correct: "correct", incorrect: "wrong", revealed: "already on the board", clarify: "unclear" }[g.outcome] || g.outcome)),
        h("form.add", { onsubmit: async (e) => { e.preventDefault(); if (fix.value.trim() && await cmd("rejudge", { text: fix.value })) closeSheet(); } },
          fix, h("button", { type: "submit" }, "Re-judge")),
        g.outcome !== "incorrect" ? btn("Rule it wrong", async () => { if (await cmd("ruleWrong")) closeSheet(); }, "danger") : null));
    }
    if ((s.phase === "play" || s.phase === "steal") && s.round.strikes > 0) {
      parts.push(btn("Take back the last strike", async () => { if (await cmd("forgiveStrike")) closeSheet(); }));
    }

    if (s.round && ["round_intro", "faceoff", "play", "steal"].includes(s.phase)) {
      const r = s.round;
      const teams = s.phase === "play" ? [r.control] : s.phase === "steal" ? [1 - r.control] : [0, 1].filter((t) => !r.faceoff.results[t]);
      if (teams.length) {
        parts.push(h("section.menu-sec", h("h3", "Change who is answering"),
          teams.map((t) => h("div.pick", c.roster[t].map((p) => btn(p.name, async () => { if (await cmd("setContestant", { player: p.id })) closeSheet(); }, "pick-item " + teamClass(t)))))));
      }
    }

    if (inGame) {
      parts.push(h("section.menu-sec", h("h3", "Adjust scores"),
        [0, 1].map((t) => {
          const input = scoreInputs[t] || h("input", { type: "number", inputmode: "numeric", placeholder: "±", value: "" });
          scoreInputs[t] = input;
          return h("div.score-row." + teamClass(t), h("span", `${s.teams[t].name}: ${s.teams[t].score}`),
            btn("−5", () => cmd("adjustScore", { team: t, delta: -5 })), btn("+5", () => cmd("adjustScore", { team: t, delta: 5 })),
            input, btn("Apply", async () => { const d = parseInt(input.value, 10); if (d && await cmd("adjustScore", { team: t, delta: d })) input.value = ""; }));
        })));
      const skippable = ["round_intro", "faceoff", "play_or_pass", "play", "steal"].includes(s.phase) || (s.phase === "fm_ready" && s.fm.turn === 0);
      if (skippable) parts.push(btn(s.phase === "fm_ready" ? "New Fast Money questions" : "Skip this question", () => confirmThen("Swap this question for a new one?", async () => { if (await cmd("skipQuestion")) closeSheet(); })));
      if (["game_over", "fm_setup"].includes(s.phase) || (s.phase === "fm_ready" && s.fm.turn === 0)) {
        parts.push(btn("Skip Fast Money", async () => { if (await cmd("skipFastMoney")) closeSheet(); }));
      }
    }

    parts.push(h("section.menu-sec", h("h3", "Controller"),
      btn("Hand the controller to another phone", () => op("transfer"))));

    parts.push(h("section.menu-sec.danger-zone",
      inGame ? btn("End this game", () => confirmThen("End this game and go back to the teams?", async () => { if (await cmd("endGame")) closeSheet(); }), "danger") : null,
      btn("End the game night", () => confirmThen("End the game night? Teams, players and scores are cleared and the TV shows a new pairing code.", async () => { if (await op("endSession")) closeSheet(); }), "danger")));
    return parts;
  });
}

start();
