import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer, type Socket } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { type Page, request } from "@playwright/test";

export const adminEmail = "admin@example.org";
export const adminPassword = "e2e-password-0123";
// Absolute, so starting it never searches PATH.
const bin = resolve(".cache/e2e/allmend");

// Never leave a server behind.
const running = new Set<ChildProcess>();
process.once("exit", () => {
  for (const p of running) p.kill("SIGKILL");
});

/** Allmend runs the real binary on its own port and data directory. */
export class Allmend {
  readonly url: string;
  private readonly dir = mkdtempSync(join(tmpdir(), "allmend-e2e-"));
  private readonly hash = execFileSync(bin, ["hashpw"], { input: `${adminPassword}\n`, env: {} })
    .toString()
    .trim();
  private proc: ChildProcess | undefined;

  constructor(private readonly port: number) {
    this.url = `http://127.0.0.1:${port}`;
  }

  async start(): Promise<void> {
    await this.blackHole?.();
    this.blackHole = undefined;
    if (this.proc?.exitCode === null) return;
    this.proc = spawn(bin, [], {
      stdio: ["ignore", "ignore", "inherit"],
      // Only what the server needs; nothing inherited.
      env: {
        ALLMEND_ADDR: `127.0.0.1:${this.port}`,
        ALLMEND_DATA_DIR: this.dir,
        ALLMEND_SECURE_COOKIE: "false",
        ALLMEND_ADMIN_EMAIL: adminEmail,
        ALLMEND_ADMIN_PASSWORD_HASH: this.hash,
      },
    });
    const p = this.proc;
    running.add(p);
    p.once("exit", () => running.delete(p));
    await this.waitUp(p, 100);
  }

  /** waitUp polls /health every 100 ms, at most tries times. */
  private async waitUp(p: ChildProcess, tries: number): Promise<void> {
    if (p.exitCode !== null || tries === 0) throw new Error("allmend did not start");
    try {
      if ((await fetch(`${this.url}/health`)).ok) return;
    } catch {
      // not up yet
    }
    await new Promise((r) => setTimeout(r, 100));
    return this.waitUp(p, tries - 1);
  }

  /** stop makes the server unreachable (connection refused), like a NAS that is off. */
  async stop(): Promise<void> {
    const p = this.proc;
    if (p?.exitCode !== null) return;
    const done = new Promise((r) => p.once("exit", r));
    p.kill("SIGTERM");
    await done;
  }

  /**
   * hang makes the server unreachable the slow way: connections are accepted
   * but never answered, like the NAS seen from outside the home network.
   * start() ends it.
   */
  async hang(): Promise<void> {
    await this.stop();
    const sockets = new Set<Socket>();
    const server = createServer((s) => {
      sockets.add(s);
      s.on("error", () => {});
      s.on("close", () => sockets.delete(s));
    });
    await new Promise<void>((resolve) => server.listen(this.port, "127.0.0.1", resolve));
    this.blackHole = async () => {
      for (const s of sockets) s.destroy();
      await new Promise((r) => server.close(r));
    };
  }

  private blackHole: (() => Promise<void>) | undefined;

  async dispose(): Promise<void> {
    await this.blackHole?.();
    await this.stop();
    rmSync(this.dir, { recursive: true, force: true });
  }
}

/** login signs in as admin and waits until the service worker controls the page. */
export async function login(page: Page, app: Allmend): Promise<void> {
  await page.goto(`${app.url}/anmelden`);
  await page.getByLabel("E-Mail").fill(adminEmail);
  await page.getByLabel("Passwort").fill(adminPassword);
  await page.getByRole("button", { name: "Anmelden", exact: true }).click();
  await page.waitForURL(`${app.url}/`);
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  await page.reload();
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
}

/**
 * person makes a second, active account the way the family does it: the
 * admin (logged in on page) invites it and sets a one-time password, and the
 * person logs in once. Returns the account id.
 */
export async function person(page: Page, app: Allmend, email: string, name: string, modules: string[]): Promise<string> {
  const form = new URLSearchParams({ email, name });
  for (const m of modules) form.append("module", m);
  const invited = await page.request.post(`${app.url}/verwaltung/konten`, {
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    data: form.toString(),
  });
  if (!invited.ok()) throw new Error(`invite ${email}: ${invited.status()}`);
  const html = await invited.text();
  const row = html.split("<tr>").find((r) => r.includes(`<td>${email}</td>`));
  const id = /\/verwaltung\/konten\/([^"/]+)"/.exec(row ?? "")?.[1];
  if (!id) throw new Error(`invite ${email}: no account in the list`);

  const reset = await page.request.post(`${app.url}/verwaltung/konten/${id}/passwort`);
  const once = /<p class="secret">([^<]+)<\/p>/.exec(await reset.text())?.[1];
  if (!once) throw new Error(`invite ${email}: no one-time password`);

  // Logging in once makes the invited account active.
  const other = await request.newContext();
  try {
    const r = await other.post(`${app.url}/anmelden`, { form: { email, password: once }, maxRedirects: 0 });
    if (r.status() !== 303) throw new Error(`login ${email}: ${r.status()}`);
  } finally {
    await other.dispose();
  }
  return id;
}
