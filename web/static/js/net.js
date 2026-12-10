// Connection to the game server: a WebSocket that reconnects by itself.

export async function postJSON(url, body) {
  const res = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body || {}),
  });
  let data = {};
  try { data = await res.json(); } catch { /* empty body */ }
  return { ok: res.ok, status: res.status, data };
}

// connect keeps a socket open to a session. handlers: onMessage(msg),
// onStatus("online" | "offline"), onInvalid() when the credentials stopped working.
export function connect({ session, role, token, onMessage, onStatus, onInvalid }) {
  let ws = null;
  let nextId = 1;
  let delay = 500;
  let closed = false;
  const pending = new Map();

  function open() {
    const proto = location.protocol === "https:" ? "wss" : "ws";
    const q = new URLSearchParams({ session, role, token });
    ws = new WebSocket(`${proto}://${location.host}/ws?${q}`);
    ws.onopen = () => { delay = 500; onStatus && onStatus("online"); };
    ws.onmessage = (e) => {
      let msg;
      try { msg = JSON.parse(e.data); } catch { return; }
      if (msg.type === "ack") {
        const p = pending.get(msg.id);
        if (p) { pending.delete(msg.id); p(msg.error || ""); }
        return;
      }
      onMessage(msg);
    };
    ws.onclose = async () => {
      onStatus && onStatus("offline");
      for (const p of pending.values()) p("Connection lost. Try again.");
      pending.clear();
      if (closed) return;
      try {
        const r = await postJSON("/api/check", { session, role, token });
        if (r.ok && r.data.ok === false) { closed = true; onInvalid && onInvalid(); return; }
      } catch { /* offline: keep retrying */ }
      setTimeout(open, delay);
      delay = Math.min(delay * 2, 5000);
    };
  }

  // Reconnect at once when the screen wakes up.
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible" && ws && ws.readyState > 1 && !closed) { delay = 0; }
    if (document.visibilityState === "visible" && ws && ws.readyState === 1) send({ op: "sync" });
  });

  function send(req) {
    return new Promise((resolve) => {
      if (!ws || ws.readyState !== 1) { resolve("Not connected. Wait a moment and try again."); return; }
      const id = nextId++;
      pending.set(id, resolve);
      ws.send(JSON.stringify({ id, ...req }));
    });
  }

  open();
  return {
    cmd: (name, args) => send({ op: "cmd", cmd: { name, ...(args || {}) } }),
    op: (op) => send({ op }),
    close: () => { closed = true; ws && ws.close(); },
  };
}
