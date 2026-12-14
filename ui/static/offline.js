// Registers the service worker (ADRs offline and offline-first), shows the
// outbox in the header and starts the transfer on every page load and when
// the device comes back online. A page from a copy is checked against the
// server; the chip in the header shows its time and state. Entries still in
// the outbox show on their list pages. Without service worker support
// nothing happens.
import { showPending } from "./pending.js";

const sw = navigator.serviceWorker;
const link = document.querySelector("[data-outbox]");
const chip = document.querySelector("[data-kopie]");
const copy = document.querySelector('meta[name="allmend-kopie"]');

/** ask sends msg to the active worker and resolves with its answer. */
export async function ask(msg) {
  if (!sw) return null;
  const reg = await sw.ready;
  return new Promise((resolve, reject) => {
    const ch = new MessageChannel();
    ch.port1.onmessage = (e) => (e.data?.type === "error" ? reject(new Error(e.data.message)) : resolve(e.data));
    reg.active.postMessage(msg, [ch.port2]);
  });
}

let last = { waiting: 0, rejected: 0, result: "ok" };

function show(s) {
  if (s?.type !== "outbox") return;
  last = { ...s, result: s.result ?? last.result };
  if (!link) return;
  const n = s.waiting + s.rejected;
  link.hidden = n === 0;
  link.classList.toggle("rejected", s.rejected > 0);
  let text = `${n} nicht übertragen`;
  if (s.rejected > 0) text += ` (${s.rejected} abgelehnt)`;
  if (last.result === "anmelden" && s.waiting > 0) text += " – bitte neu anmelden";
  link.textContent = text;
}

function transfer() {
  ask({ type: "replay" }).then(show, () => {});
}

// ── copy of the page: chip, check, reload ──────────────────────────────

let typed = false; // nothing typed: a newer page may replace this one
addEventListener("input", () => (typed = true), { capture: true });

const timeFmt = new Intl.DateTimeFormat("de-CH", { timeZone: "Europe/Zurich", hour: "2-digit", minute: "2-digit" });
const dayFmt = new Intl.DateTimeFormat("de-CH", { timeZone: "Europe/Zurich", day: "2-digit", month: "2-digit" });

function when(date) {
  const sameDay = dayFmt.format(date) === dayFmt.format(new Date());
  return sameDay ? timeFmt.format(date) : `${dayFmt.format(date)} ${timeFmt.format(date)}`;
}

function setChip(state) {
  if (!chip) return;
  const date = copy ? new Date(copy.content) : null;
  chip.hidden = state === "aktuell";
  chip.dataset.zustand = state;
  if (state === "kopie") chip.textContent = when(date);
  if (state === "offline") chip.textContent = `Offline · ${when(date)}`;
  if (state === "neu") chip.textContent = "Neu – aktualisieren";
  chip.title = state === "kopie" ? "Stand des Geräts, wird geprüft – tippen zum Aktualisieren" : "Tippen zum Aktualisieren";
}

// newer reloads the page unless something was typed on it or it was just
// reloaded for the same reason (never a loop); otherwise the chip asks.
function newer() {
  const key = `allmend-neu:${location.pathname}${location.search}`;
  const last = Number(sessionStorage.getItem(key) ?? 0);
  if (!typed && Date.now() - last > 15000) {
    sessionStorage.setItem(key, String(Date.now()));
    location.reload();
    return;
  }
  setChip("neu");
}

function checkCopy() {
  if (!copy) return;
  setChip(copy.dataset.zustand);
  if (copy.dataset.zustand !== "kopie") return;
  ask({ type: "check", url: location.href }).then(
    (r) => (r.state === "neu" ? newer() : setChip(r.state)),
    () => setChip("offline"),
  );
}

// changed: the transfer saved entries of these modules on the server.
function changed(modules) {
  const here = `/${location.pathname.split("/")[1]}`;
  if (modules.includes(here)) newer();
}

function pendingRows() {
  ask({ type: "pending" }).then(
    (r) => showPending(r.entries),
    () => {},
  );
}

// register and refreshOnce start work in the service worker and return at
// once: offline.js is imported by other modules, which a top-level await
// would hold up (refreshing every copy takes a while).
function register() {
  sw.register("/sw.js").catch(() => {}); // without it, pages still work online
}

// Once per start of the app: renew every copy on this device.
function refreshOnce() {
  if (sessionStorage.getItem("allmend-aufgefrischt")) return;
  sessionStorage.setItem("allmend-aufgefrischt", "1");
  ask({ type: "refresh" }).catch(() => {}); // next start tries again
}

if (sw) {
  register();
  sw.addEventListener("message", (e) => {
    if (e.data?.type === "geaendert") changed(e.data.modules);
    else if (e.data?.type === "outbox") {
      show(e.data);
      pendingRows();
    }
  });
  addEventListener("online", transfer);
  chip?.addEventListener("click", () => location.reload());
  checkCopy();
  pendingRows();
  transfer();
  refreshOnce();

  // Logout clears the outbox (Clear-Site-Data): warn first if it is not empty.
  const logout = document.querySelector('form[action="/abmelden"]');
  logout?.addEventListener("submit", (e) => {
    const n = last.waiting + last.rejected;
    if (n === 0 || logout.dataset.confirmed === "1") return;
    e.preventDefault();
    if (logout.querySelector(".logout-warning")) return;
    const p = document.createElement("p");
    p.className = "logout-warning flash error";
    p.setAttribute("role", "alert");
    p.textContent = `${n} offline erfasste Einträge sind noch nicht übertragen und gehen beim Abmelden verloren. `;
    const btn = document.createElement("button");
    btn.type = "submit";
    btn.textContent = "Trotzdem abmelden";
    btn.addEventListener("click", () => {
      logout.dataset.confirmed = "1";
    });
    p.append(btn);
    logout.append(p);
  });
}
