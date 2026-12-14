# 5 Building blocks

```mermaid
flowchart LR
  cmd[cmd/allmend] --> webui
  cmd --> store
  cmd --> db
  webui --> account & links & session & google
  store --> account & links & session
  db --> migrations
  migrations --> db
```

| Block | Responsibility |
| --- | --- |
| `cmd/allmend` | Composition root; subcommands `serve`, `migrate [--dry-run]`, `hashpw`, `health`. |
| `internal/env` | Configuration from `ALLMEND_*` variables; unknown ones fail. |
| `internal/db` | Open SQLite, migrate (backup, one transaction), counts. |
| `internal/migrations` | Ordered schema steps (global version numbers). |
| `internal/account` | Accounts, module access, data scope per module (`Readable`), admin role, login rules. |
| `internal/session` | Server-side sessions and pending Google logins. |
| `internal/google` | OpenID Connect with Google (stdlib, PKCE, RS256). |
| `internal/links` | Links on the start page. |
| `internal/offline` | Remembers outbox entries the server applied, so a replay never applies twice. |
| `internal/pages`, `commute`, `velo`, `schiffe`, `places`, `ausgaben` | One package per module: types, rules, services, repository interface. |
| `internal/finanzen` | Finances: assets, securities, transactions, dividends, yearly snapshots; calculations; the daily market data refresh. |
| `internal/quotes` | HTTP adapters for market data: Alpha Vantage (prices, fund profiles), EODHD (prices of SIX titles, `.SW`), Frankfurter (exchange rates). Strict parsing. |
| `internal/store` | SQLite repositories; only `cmd` and tests import it. |
| `internal/webui` | Routes, middleware (CSP, cross-origin protection, auth), handlers. Uses the services only, never their repositories (ADR services-only). |
| `ui` | Embedded templates and static files, incl. the service worker `sw.js` (see chapter 8, Offline). |
| `tests/e2e` | Browser tests (Playwright) against the real binary. |

Layer rules: `internal/archtest` — imports per package, webui uses services
only, services of modules with people's data take the acting account.
