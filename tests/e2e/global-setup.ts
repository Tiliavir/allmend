import { type ExecFileSyncOptions, execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";

// Builds the binary once; every spec starts its own server with it.
export default function globalSetup() {
  mkdirSync(".cache/e2e", { recursive: true });
  const opts: ExecFileSyncOptions = { stdio: "inherit", env: { ...process.env, CGO_ENABLED: "0" } };
  // The Go toolchain is found on PATH by design (developer or CI runner).
  execFileSync("go", ["build", "-o", ".cache/e2e/allmend", "./cmd/allmend"], opts); // NOSONAR
}
