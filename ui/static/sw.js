// Allmend service worker (ADRs offline and offline-first). Served as
// /sw.js; the server replaces the CONFIG line below (version, offline forms,
// Kopie-zuerst pages, CSP, offline pages).
//
// Pages in CONFIG.copyFirst ("Kopie zuerst") come from the copy on the
// device at once; the page then asks the worker to check it against the
// server ("check"). Every other page is "Server zuerst": the server, its copy
// only when the server is unreachable (network error, 502/503/504, timeout).
// A page from a copy carries <meta name="allmend-kopie"> with the copy's time.
// A successful POST drops the copies of its module, so the page after saving
// comes from the server. The forms in CONFIG.writes go to an outbox in
// IndexedDB while offline and are sent again later, in order, with
// Allmend-Vorgang and Allmend-Konto. The server validates them like any
// other request.
//
// Speed: static files never change within a version, so they come from the
// cache first. Once the server was unreachable (remembered across restarts
// of the worker until it answers again), pages wait only GRACE_MS for it and
// offline forms go to the outbox at once.
"use strict";

const CONFIG = {};

const PAGES = `allmend-${CONFIG.version}`;
const TIMEOUT_MS = 8000; // until a server that was reachable counts as unreachable
const GRACE_MS = 1000; // how long a page waits for a server that was unreachable
const KONTO = "Allmend-Konto";
const BACKGROUND = "Allmend-Hintergrund"; // a request of the worker itself, not of a person
const writes = CONFIG.writes.map((r) => new RegExp(r));
const copyFirst = CONFIG.copyFirst.map((r) => new RegExp(r));
const entryPath = /^\/offline\/eintrag\/(\d+)$/;

class Unreachable extends Error {}

// ── IndexedDB: outbox (entries) and meta (current account) ──────────────

let dbPromise;
function db() {
  dbPromise ??= new Promise((resolve, reject) => {
    const req = indexedDB.open("allmend-offline", 1);
    req.onupgradeneeded = () => {
      req.result.createObjectStore("outbox", { keyPath: "id", autoIncrement: true });
      req.result.createObjectStore("meta");
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
  return dbPromise;
}

async function tx(store, mode, fn) {
  const d = await db();
  return new Promise((resolve, reject) => {
    const t = d.transaction(store, mode);
    const req = fn(t.objectStore(store));
    t.oncomplete = () => resolve(req?.result);
    t.onerror = () => reject(t.error);
    t.onabort = () => reject(t.error);
  });
}

const outbox = {
  all: () => tx("outbox", "readonly", (s) => s.getAll()), // ordered by id
  get: (id) => tx("outbox", "readonly", (s) => s.get(id)),
  add: (e) => tx("outbox", "readwrite", (s) => s.add(e)),
  put: (e) => tx("outbox", "readwrite", (s) => s.put(e)),
  del: (id) => tx("outbox", "readwrite", (s) => s.delete(id)),
};
const meta = {
  get: (k) => tx("meta", "readonly", (s) => s.get(k)),
  set: (k, v) => tx("meta", "readwrite", (s) => s.put(v, k)),
  del: (k) => tx("meta", "readwrite", (s) => s.delete(k)),
};

// ── reachability: remembered in meta, so a restarted worker knows it ────

let down; // undefined until read from meta
let lastAnswer = 0; // start time of the newest request the server answered

async function serverDown() {
  down ??= (await meta.get("unreachable")) === true;
  return down;
}

// reached records the outcome of a request that started at `started`. A
// failure of a request older than the last answer says nothing new.
async function reached(ok, started) {
  if (ok) lastAnswer = Math.max(lastAnswer, started);
  else if (started < lastAnswer) return;
  if ((await serverDown()) === !ok) return;
  down = !ok;
  await (ok ? meta.del("unreachable") : meta.set("unreachable", true));
}

// note records reachability in the background; a failed write only makes
// the next guess less exact, so it is logged, not passed on.
function note(ok, started) {
  reached(ok, started).catch((e) => console.error("allmend: reachability", e));
}

// ── lifecycle ───────────────────────────────────────────────────────────

self.addEventListener("install", (event) => {
  event.waitUntil(precache().then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      const old = (await caches.keys()).filter((name) => name !== PAGES);
      await Promise.all(old.map((name) => caches.delete(name)));
      await self.clients.claim();
    })(),
  );
});

// precache stores the offline pages (they carry the account's navigation)
// and the app's own scripts, styles and icons.
async function precache() {
  const cache = await caches.open(PAGES);
  try {
    await cache.addAll(CONFIG.assets);
  } catch {
    // offline during install: the assets come with the next visit
  }
  await Promise.all(CONFIG.pages.map((path) => precachePage(cache, path)));
}

async function precachePage(cache, path) {
  try {
    const res = await fetch(path, { credentials: "same-origin", cache: "no-store", headers: { [BACKGROUND]: "1" } });
    const konto = res.headers.get(KONTO);
    if (res.status === 200 && konto) {
      await cache.put(path, res);
      await meta.set("konto", konto);
    }
  } catch {
    // offline during install: the pages come with the next visit
  }
}

// inOrder runs step for each item, one after another, never in parallel:
// the outbox must be replayed in order, and refreshing copies spares a weak
// connection. It stops when step returns false.
async function inOrder(items, step) {
  for (const item of items) {
    // biome-ignore lint/performance/noAwaitInLoops: sequential on purpose, see above
    if ((await step(item)) === false) return; // NOSONAR: sequential on purpose, see above
  }
}

// ── fetch ───────────────────────────────────────────────────────────────

self.addEventListener("fetch", (event) => {
  const req = event.request;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  const path = url.pathname;
  if (req.method === "GET") {
    if (path.startsWith("/static/")) {
      event.respondWith(asset(event, req));
    } else if (req.mode === "navigate" && entryPath.test(path)) {
      event.respondWith(entryAnswer(Number(entryPath.exec(path)[1])));
    } else if (req.mode === "navigate" && path.startsWith("/schiffe")) {
      event.respondWith(online(req, TIMEOUT_MS).catch(offlineOnly(() => statusPage("schiffe", 503))));
    } else if (req.mode === "navigate" && !never(path)) {
      event.respondWith(page(event, req));
    }
    return;
  }
  if (req.method === "POST" && req.mode === "navigate") {
    event.respondWith(post(event, req));
  }
});

function never(path) {
  return CONFIG.never.some((p) => path === p || path.startsWith(`${p}/`));
}

// server fetches req (a Request or fetch's arguments); an unreachable server
// becomes Unreachable. It records reachability and never times out.
function server(...args) {
  const started = Date.now();
  const res = fetch(...args).then(
    (r) => {
      if (r.status === 502 || r.status === 503 || r.status === 504) throw new Unreachable(`status ${r.status}`);
      return r;
    },
    (e) => {
      throw e instanceof TypeError ? new Unreachable(e.message) : e; // network error
    },
  );
  res.then(
    () => note(true, started),
    (e) => e instanceof Unreachable && note(false, started),
  );
  return res;
}

// within waits up to ms for res; then the server counts as unreachable. The
// request itself goes on, so a late answer still counts.
async function within(res, ms) {
  let timer;
  const started = Date.now();
  const timeout = new Promise((_, reject) => {
    timer = setTimeout(() => {
      note(false, started);
      reject(new Unreachable("timeout"));
    }, ms);
  });
  try {
    return await Promise.race([res, timeout]);
  } finally {
    clearTimeout(timer);
  }
}

async function wait() {
  return (await serverDown()) ? GRACE_MS : TIMEOUT_MS;
}

// online fetches req and waits up to ms for the answer.
async function online(req, ms) {
  return within(server(req), ms);
}

// offlineOnly turns Unreachable into fallback(); every other error stays.
function offlineOnly(fallback) {
  return (e) => {
    if (e instanceof Unreachable) return fallback();
    throw e;
  };
}

// asset answers from the cache first: the cache belongs to this version,
// and static files do not change within a version (CONFIG.version).
async function asset(event, req) {
  const cached = await caches.match(req, { cacheName: PAGES });
  if (cached) return cached;
  const res = await online(req, await wait());
  if (res.status === 200 && res.type === "basic") {
    const copy = res.clone();
    event.waitUntil(caches.open(PAGES).then((c) => c.put(req, copy)));
  }
  return res;
}

async function page(event, req) {
  if (copyFirst.some((r) => r.test(new URL(req.url).pathname))) {
    await dropping; // never a copy that is about to be dropped
    const cached = await caches.match(req.url, { cacheName: PAGES });
    if (cached) return fromCopy(cached, "kopie"); // the page asks for "check"
  }
  const since = drops;
  const res = server(req);
  try {
    const fresh = await within(res, await wait());
    event.waitUntil(remember(req.url, fresh.clone(), since));
    return fresh;
  } catch (e) {
    if (!(e instanceof Unreachable)) throw e;
    // A late answer still refreshes the copy for the next visit.
    event.waitUntil(
      res.then(
        (late) => remember(req.url, late, since),
        () => {},
      ),
    );
    const cached = await caches.match(req.url, { cacheName: PAGES });
    return cached ? fromCopy(cached, "offline") : statusPage("nicht-verfuegbar", 503);
  }
}

// keepable: a page of the logged-in account that may be kept as a copy.
function keepable(res) {
  return (
    res.status === 200 &&
    res.type === "basic" &&
    !res.redirected &&
    Boolean(res.headers.get(KONTO)) &&
    !/no-store/.test(res.headers.get("Cache-Control") ?? "")
  );
}

// pagesCache opens the cache only while it exists: logout deletes it
// (Clear-Site-Data), and an answer that arrives later must not create it
// again with the logged-out account's pages. Install creates it (precache).
async function pagesCache() {
  return (await caches.has(PAGES)) ? caches.open(PAGES) : null;
}

// drops counts dropModule calls: a page fetched before a drop may show the
// data from before the save and must not be kept (see remember's since).
let drops = 0;
let dropping = Promise.resolve(); // the latest dropModule; pages wait for it

// remember caches pages of the logged-in account; a new account drops all.
// since is the value of drops when the request started.
async function remember(key, res, since) {
  if (!keepable(res) || since !== drops || !(await caches.has(PAGES))) return;
  const konto = res.headers.get(KONTO);
  if ((await meta.get("konto")) !== konto) {
    await caches.delete(PAGES);
    await meta.set("konto", konto);
    await precache();
  }
  const cache = await caches.open(PAGES);
  await cache.put(key, res);
  // A drop that ran while this was written may have missed it: take it back.
  if (since !== drops) await cache.delete(key);
}

// isPage: a cached request that is a page (not a static file or an offline page).
function isPage(req) {
  const path = new URL(req.url).pathname;
  return !path.startsWith("/static/") && path !== "/offline" && !path.startsWith("/offline/");
}

// check compares the copy of url with the server: "aktuell" (same page, its
// time renewed), "neu" (the server's page differs or cannot be kept; the copy
// is replaced or dropped) or "offline". It never throws for an unreachable
// server.
async function check(url) {
  const since = drops;
  let res;
  try {
    res = await within(server(url, { credentials: "same-origin", cache: "no-store", redirect: "manual" }), await wait());
  } catch (e) {
    if (!(e instanceof Unreachable)) throw e;
    return { type: "kopie", state: "offline" };
  }
  const cache = await pagesCache();
  if (!cache) return { type: "kopie", state: "neu" }; // logged out meanwhile
  const cached = await cache.match(url);
  if (!keepable(res)) {
    await cache.delete(url); // the next visit asks the server (login, deleted, …)
    return { type: "kopie", state: "neu" };
  }
  const copy = res.clone();
  const same = cached !== undefined && (await cached.text()) === (await res.text());
  await remember(url, copy, since);
  if (since !== drops) {
    await dropping; // saved meanwhile: the reload must not find the old copy
    return { type: "kopie", state: "neu" };
  }
  return { type: "kopie", state: same ? "aktuell" : "neu" };
}

// refreshAll renews every copy on this device, one after another (to spare
// a weak connection); it stops at an unreachable server.
let refreshing = null;
function refreshAll() {
  refreshing ??= (async () => {
    const cache = await pagesCache();
    if (!cache) return;
    await inOrder((await cache.keys()).filter(isPage), (req) => refreshCopy(cache, req));
  })().finally(() => {
    refreshing = null;
  });
  return refreshing;
}

// refreshCopy renews one copy; false when the server is unreachable.
async function refreshCopy(cache, req) {
  const since = drops;
  let res;
  try {
    // Allmend-Hintergrund: nobody looks at it, so it is no visit (Ausgaben marks).
    res = await within(
      server(req.url, { credentials: "same-origin", cache: "no-store", redirect: "manual", headers: { [BACKGROUND]: "1" } }),
      await wait(),
    );
  } catch (e) {
    if (e instanceof Unreachable) return false;
    throw e;
  }
  if (keepable(res)) await remember(req.url, res, since);
  else if (since === drops) await cache.delete(req);
  return true;
}

// dropModule removes the copies of the module that path belongs to
// (its first segment), so its pages come from the server next time.
async function dropModule(path) {
  const prefix = `/${path.split("/")[1]}`;
  drops++;
  const run = (async () => {
    const cache = await pagesCache();
    if (!cache) return;
    const inModule = (req) => {
      const p = new URL(req.url).pathname;
      return isPage(req) && (p === prefix || p.startsWith(`${prefix}/`));
    };
    await Promise.all((await cache.keys()).filter(inModule).map((req) => cache.delete(req)));
  })();
  dropping = dropping.then(() => run).catch(() => {});
  await run;
  return prefix;
}

// fromCopy serves a copy and tells the page its time and state ("kopie":
// to be checked, "offline": the server was unreachable).
async function fromCopy(cached, state) {
  const date = new Date(cached.headers.get("Date") ?? Date.now());
  const tag = `<meta name="allmend-kopie" content="${date.toISOString()}" data-zustand="${state}">`;
  const html = (await cached.text()).replace("<head>", `<head>\n${tag}`);
  return new Response(html, { status: 200, headers: cached.headers });
}

async function statusPage(art, status) {
  const cached = await caches.match(`/offline/${art}`, { cacheName: PAGES });
  const headers = { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": CONFIG.csp };
  if (cached) return new Response(await cached.text(), { status, headers });
  const text = art === "schiffe" ? "Schiffe versenken braucht eine Verbindung." : "Allmend ist gerade nicht erreichbar.";
  return new Response(`<!doctype html><html lang="de"><meta charset="utf-8"><title>Offline · Allmend</title><p>${text}</p></html>`, {
    status,
    headers,
  });
}

// ── outbox ──────────────────────────────────────────────────────────────

async function post(event, req) {
  const path = new URL(req.url).pathname;
  const writable = writes.some((r) => r.test(path));
  const body = writable ? await req.clone().text() : "";
  const replaces = entryFromReferrer(req.referrer);
  const keep = async () => {
    if (path.startsWith("/schiffe")) return statusPage("schiffe", 503);
    const konto = await meta.get("konto");
    const type = req.headers.get("Content-Type") ?? "";
    if (!writable || !konto || type !== "application/x-www-form-urlencoded") return statusPage("nicht-moeglich", 503);
    await outbox.add({
      key: crypto.randomUUID(),
      konto,
      url: req.url,
      type,
      body,
      label: label(path, body),
      created: Date.now(),
      state: "wartet",
    });
    if (replaces) await outbox.del(replaces); // a corrected rejected entry replaces it
    await notify();
    return statusPage("gespeichert", 200);
  };
  // The server was unreachable: an offline form goes to the outbox without
  // waiting; the transfer tries the server right away (and sends it once,
  // with its key, if the server is back).
  if (writable && (await serverDown())) {
    const answer = await keep();
    event.waitUntil(replay());
    return answer;
  }
  let res;
  try {
    res = await online(req, TIMEOUT_MS);
  } catch (e) {
    if (!(e instanceof Unreachable)) throw e;
    return keep();
  }
  // Saved (POST/redirect/GET): the module's pages come from the server next.
  if (res.type === "opaqueredirect") await dropModule(path);
  // A corrected rejected entry was sent and accepted (POST/redirect/GET).
  if (replaces && res.type === "opaqueredirect") {
    await outbox.del(replaces);
    await notify();
  }
  return res;
}

function entryFromReferrer(referrer) {
  if (!referrer) return 0;
  const u = new URL(referrer);
  const m = u.origin === self.location.origin && entryPath.exec(u.pathname);
  return m ? Number(m[1]) : 0;
}

function label(path, body) {
  const f = new URLSearchParams(body);
  const parts = path.split("/");
  if (path.startsWith("/ausgaben/")) return ["Ausgabe", f.get("description"), f.get("date")].filter(Boolean).join(" · ");
  if (path.startsWith("/arbeitswege/")) return `Arbeitswege ${parts[2]}`;
  if (path.startsWith("/velo/")) return ["Velo-Tour", f.get("title"), f.get("date")].filter(Boolean).join(" · ");
  return path;
}

let running = null;
function replay() {
  running ??= send().finally(() => {
    running = null;
  });
  return running;
}

// send transfers waiting entries one by one. Result: "ok", "offline" or "anmelden".
async function send() {
  const konto = await meta.get("konto");
  let result = "ok";
  const changed = new Set(); // modules whose data the transfer changed
  const waiting = (await outbox.all()).filter((e) => e.state === "wartet" && e.konto === konto);
  await inOrder(waiting, async (e) => {
    result = await sendEntry(e, changed);
    return result === "ok";
  });
  await notify(result);
  if (changed.size > 0) {
    for (const c of await self.clients.matchAll({ type: "window" })) c.postMessage({ type: "geaendert", modules: [...changed] });
  }
  return result;
}

// sendEntry transfers one entry: "ok" when it went through or was rejected
// (go on), "offline" or "anmelden" (stop; it stays waiting).
async function sendEntry(e, changed) {
  let res;
  try {
    // No time limit: a second send of the same key must never overlap a slow first one.
    res = await server(e.url, {
      method: "POST",
      body: e.body,
      headers: { "Content-Type": e.type, "Allmend-Vorgang": e.key, [KONTO]: e.konto },
      redirect: "manual",
      credentials: "same-origin",
      cache: "no-store",
    });
  } catch (err) {
    if (!(err instanceof Unreachable)) throw err;
    return "offline";
  }
  if (res.type === "opaqueredirect") {
    await outbox.del(e.id);
    changed.add(await dropModule(new URL(e.url).pathname));
    return "ok";
  }
  if (res.status === 401) return "anmelden";
  e.state = "abgelehnt";
  e.status = res.status;
  e.html = await res.text();
  await outbox.put(e);
  return "ok";
}

async function summary(result) {
  const konto = await meta.get("konto");
  const all = await outbox.all();
  return {
    type: "outbox",
    result,
    waiting: all.filter((e) => e.state === "wartet").length,
    rejected: all.filter((e) => e.state === "abgelehnt").length,
    entries: all.map((e) => ({
      id: e.id,
      label: e.label,
      created: e.created,
      state: e.state,
      status: e.status ?? 0,
      foreign: e.konto !== konto,
    })),
  };
}

async function notify(result) {
  const s = await summary(result);
  for (const c of await self.clients.matchAll({ type: "window" })) c.postMessage(s);
}

// pending lists the outbox entries of the current account with their form
// fields, for the list pages that show them (ADR offline-first).
async function pending() {
  const konto = await meta.get("konto");
  const entries = (await outbox.all())
    .filter((e) => e.konto === konto)
    .map((e) => ({ id: e.id, path: new URL(e.url).pathname, state: e.state, fields: Object.fromEntries(new URLSearchParams(e.body)) }));
  return { type: "pending", entries };
}

async function entryAnswer(id) {
  const e = await outbox.get(id);
  const headers = { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": CONFIG.csp };
  if (!e?.html) return statusPage("nicht-verfuegbar", 404);
  return new Response(e.html, { status: 200, headers });
}

// ownURL is url if it points to Allmend itself; anything else is an error,
// so a message can never make the service worker fetch a foreign address.
function ownURL(url) {
  const u = new URL(String(url), self.location.origin);
  if (u.origin !== self.location.origin) throw new Error(`foreign url ${u.origin}`);
  return u.href;
}

// Messages from offline.js: {type: "replay" | "status" | "discard", id}.
self.addEventListener("message", (event) => {
  const port = event.ports[0];
  if (event.origin !== self.location.origin) {
    port?.postMessage({ type: "error", message: "foreign origin" });
    return;
  }
  const msg = event.data ?? {};
  const work = (async () => {
    if (msg.type === "replay") return summary(await replay());
    if (msg.type === "check") return check(ownURL(msg.url));
    if (msg.type === "refresh") {
      await refreshAll();
      return { type: "refreshed" };
    }
    if (msg.type === "pending") return pending();
    if (msg.type === "discard") {
      await outbox.del(Number(msg.id));
      await notify();
    }
    return summary();
  })();
  event.waitUntil(
    work.then(
      (s) => port?.postMessage(s),
      (e) => port?.postMessage({ type: "error", message: String(e) }),
    ),
  );
});
