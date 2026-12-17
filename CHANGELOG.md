# Changelog

All notable changes. Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/);
versions: [Semantic Versioning](https://semver.org/). Releasing is described in
[CONTRIBUTING.md](CONTRIBUTING.md#releasing).

## [0.18.0] - 2026-12-17

### Changed

- Phones: wide tables keep their row headers on the left while scrolling
  right – Arbeitswege, Velo year comparison, Finanzen overview, Verlauf and
  Wertpapiere. Arbeitswege shows short row labels there (Arb., Url., HO …)
  with a legend below the table.
- Arbeitswege form on phones: one month at a time, picked from a row of
  month buttons marked ✓ or *prüfen*; all twelve months are still saved
  together. Wide screens keep the table.
- Number fields look like the other input fields.

## [0.17.1] - 2026-12-14

### Changed

- Internal only, the app behaves as before: functions split to stay below
  cognitive complexity 15, now also checked by `make lint` and CI (gocognit
  for Go, Biome for JS); the last open Sonar finding fixed.

## [0.17.0] - 2026-12-14

### Added

- Ausgaben: what the others changed since your last visit is marked in the
  lists – *neu*, *geändert* (old → new) or *gelöscht* (struck through) –
  for entries and recurring expenses, with who and when. A hint on top of
  the group counts the changes, shows their effect on your balance and
  links to changes in other currencies and in the archive. The group list
  shows the number per group. Openings within 30 minutes are one visit;
  your own changes are never marked (ADR ausgaben-changes).
- Ausgaben: every version of an entry is kept; its page lists them. Deleted
  entries stay readable in the archive (view "Gelöschte").
- Migration step 16 records the current state of every entry and recurring
  expense as the starting point; earlier edits have no old values.

### Changed

- SonarCloud findings fixed (222): SQL text in `internal/store` is a
  compile-time constant (`constSQL`, checked by a test); static files are
  served only from the embedded list; the service worker accepts messages
  and URLs of its own origin only; accessibility of status messages, charts,
  maps and forms; third-party GitHub Actions pinned to commit SHAs, CI runs
  npm scripts instead of `npx`; many functions split to stay readable
  (cognitive complexity). Intended exceptions are marked `NOSONAR` with the
  reason (configurable Secure cookie, Google's RS256 signature, table names
  in `db.Counts`, Go on PATH for the browser tests, the service worker's
  sequential loop).

## [0.16.0] - 2026-12-13

### Added

- Offline first, per view (ADR offline-first): overviews, lists and forms
  for something new open at once from the copy on the device, online too,
  and are checked against the server in the background. A newer page
  replaces the copy by itself unless something was typed. A chip in the
  header shows the time of the copy ("Offline · …" when the server is
  unreachable, "Neu – aktualisieren" when a newer page waits); tapping it
  reloads. Edit forms, Konto and Verwaltung still come from the server
  first; Schiffe versenken needs a connection.
- Every start of the app renews all copies on the device in the background.
- Tours, expenses and Arbeitswege changes saved offline show in their lists,
  marked "noch nicht übertragen", until they are transferred.

### Changed

- After saving, the module's copies are dropped, so the next page shows the
  change from the server.
- The offline banner is replaced by the chip in the header.

### Fixed

- Logout: an answer that arrives after logout no longer creates the offline
  copies again.

## [0.15.1] - 2026-12-13

### Fixed

- Offline: Allmend no longer waits 8 seconds for every page and every
  stylesheet when the server does not answer (e.g. away from the home
  network). Static files now come from the device first; once the server
  was unreachable, a page waits at most one second before the copy on the
  device is shown, and Ausgaben, Arbeitswege and Velo tours go to the
  outbox at once. Opening a page and saving a tour offline took 24 s in the
  browser test, now about 1 s.

## [0.15.0] - 2026-11-21

### Added

- Finanzen: prices for SIX titles (symbols ending in `.SW`, e.g. `RO.SW`)
  from EODHD ([ADR](docs/arc42/adr/ADR-20261121-six-prices-eodhd.md)).
  Alpha Vantage does not serve them. Set `ALLMEND_EODHD_KEY` (free plan,
  20 calls a day, counted apart from Alpha Vantage's 25); without it the
  run reports the missing key. A title without prices loads one year of
  history once.

### Fixed

- Finanzen: the daily refresh no longer asks for the composition of stocks.
  Alpha Vantage serves their overview only on a paid plan, so every stock
  ended in an error and used up a request of the daily budget. A stock's
  sector, country and currency come from the security form; ETFs and funds
  still get theirs from the provider.

## [0.14.0] - 2026-11-21

### Added

- Seiten: who may read and edit a new page is chosen right in the form
  (section *Rechte*, #41). On the top level, everyone with access to Seiten
  may read and edit unless changed, as before; a private page is never
  visible to others, not even for its first version.

### Changed

- Seiten: **a subpage is never readable by more people than its parent**
  ([ADR](docs/arc42/adr/ADR-20261121-page-rights-inheritance.md)). A new
  subpage starts as wide as its parent allows and offers only the parent's
  readers. Narrowing a page narrows its subpages along; moving a page below
  one with fewer readers narrows it too (only its owner or an admin may do
  that). Both are refused if an owner would lose access to their own page.
  Edit rights stay free within the readers.
- `POST /seiten` requires the fields `read` and `write` (`all` or `some`),
  like the rights form; a request without them is refused.

### Migration

- Step 15 narrows existing subpages that are readable by more than their
  parent and logs their ids; it aborts with the page ids if an owner may not
  read the parent of their page. **Run `allmend migrate --dry-run` against a
  copy of the real data before releasing.**

## [0.13.0] - 2026-11-16

### Changed

- Seiten: ```` ```markmap ```` blocks are drawn by Markmap 1.x. All Markmap
  options work as documented, e.g. `theme` (`classic`, `cards`, `minimal`),
  `layout` (`tree`, `two-sided`, `org-chart`), `foldLevel`, `colorScheme`,
  and magic comments (`<!-- markmap: fold -->`, `foldAll`). Invalid or
  unknown options no longer block saving; Markmap ignores them and they are
  listed under the map. **Old option names from 0.12 (`initialExpandLevel`,
  `colorFreezeLevel`, `maxWidth`) are not Markmap 1.x options**: use
  `foldLevel` (root = 0), `colorDepth`, `wrapWidth`. Default: all levels
  open, Markmap's colours.
- Front-end libraries (Chart.js, Leaflet, leaflet.heat, Mermaid, Markmap)
  are no longer in git: `tools/vendor` pins them, `make vendor` (and the
  Docker build) puts them into `ui/static/vendor`. Dependabot proposes
  updates. File names no longer carry versions; all static files are
  revalidated by ETag. The server refuses to start if they are missing.

### Removed

- `d3` and `markmap-view` 0.18.

## [0.12.1] - 2026-11-16

### Fixed

- After an update the browser kept using the old copy of Allmend's own
  scripts and styles for up to an hour (e.g. Markmap options were accepted
  but ignored). They are now revalidated on every load (`no-cache` with an
  ETag; unchanged files answer 304). Vendored files keep their year-long
  cache, their names carry the version.

## [0.12.0] - 2026-11-16

### Added

- Seiten: a ```` ```markmap ```` block can set Markmap options in front
  matter, e.g. all levels open:

  ```
  ---
  markmap:
    initialExpandLevel: -1
  ---
  ```

  Allowed: `initialExpandLevel` (-1 = all, or from 1), `colorFreezeLevel`,
  `maxWidth` (integers from 0). Anything else is refused on save with the
  reason.

## [0.11.0] - 2026-11-15

### Added

- Seiten: a ```` ```markmap ```` block is drawn as a mind map (Markmap):
  headings and lists become a left-to-right tree, branches open and close
  with a click, ~~strikethrough~~ and links work. Groups keep their colour,
  three levels are open at first. `d3` and `markmap-view` are vendored and
  loaded only on such pages. A block with front matter (`---`) is rejected
  on save, because options are not supported.

## [0.10.0] - 2026-11-15

### Added

- `ALLMEND_APP_NAME` sets the displayed name (page title, header) and the
  name of the installed app (web app manifest `name` and `short_name`).
  Default `Allmend`; at most 30 characters, no surrounding or double blanks.

## [0.9.1] - 2026-11-15

### Fixed

- Orte, Timeline.json import: also reads the second shape Google exports
  (a bare list of segments with `geo:` coordinates, numbers as text and
  path times as minute offsets, e.g. newer Android exports and iOS). A file
  without `semanticSegments` now names the fields it has instead.
- The import help describes the export in the phone's settings
  (Standort › Standortdienste › Zeitachse › Zeitachsendaten exportieren).
- Timeline.json import needs far less memory: entries are written while the
  file is read, still in one transaction (a bad entry stores nothing). A
  60 MB file peaks at about 60 MB instead of 230 MB.

## [0.9.0] - 2026-11-15

### Changed

- Orte reworked (#6, ADR-20261115-orte), in three tabs:
  - **Reisen** are imported from KML/KMZ files: name, description and
    range come from the file, the form wins. Places (Point) need a name;
    LineString and gx:Track become the track; areas are refused. The same
    file twice is refused. Trips can be edited and deleted. Old trips
    without (complete) range are marked red „Zeitraum fehlt“; saving them
    needs both dates.
  - **Verlauf** imports the `Timeline.json` that Google Maps exports on the
    phone: path points and stays (Zuhause, Arbeit or unnamed). Only what is
    newer than the last stored time is added, older entries are skipped and
    counted; a gap to the last import is reported. Days follow the local
    time of the points. Each import can be undone.
  - **Karte**: a heatmap of the location history and all trips; the server
    sends cells per zoom, never raw points (vendored Leaflet.heat 0.2.0).
- Verlauf and Karte are only visible to their owner; trips stay readable
  for everyone with access to Orte. Old addresses `/orte/listen/…` and
  `/orte/zeitachse` redirect.

### Removed

- The import of Google's old `Records.json`; points imported before stay.

### Migration

- Schema step 14 (`orte`): tables `place_imports`, `place_points`,
  `place_stays`, `place_track`; `place_lists.sha256`. A trip's old track
  points move to `place_track`, all other points become one import per
  file (days in Europe/Zurich); `place_visits` is dropped. It aborts on
  ranges that end before they start, untimed points of no trip and points
  linked to a place. Run `allmend migrate --dry-run` against a copy first.

## [0.8.0] - 2026-11-15

### Added

- `allmend backup [-keep N]`: writes a consistent, integrity-checked copy of
  the database to `backup/allmend-<time>-manual.db` while the server runs,
  e.g. `docker compose exec -T allmend /app/allmend backup -keep 14` from a
  scheduled task. `-keep` deletes only older manual backups, never the
  pre-migration ones.

## [0.7.1] - 2026-11-13

### Added

- Web app manifest and app icons: Allmend installs as a standalone app on
  Android without the address bar.

## [0.7.0] - 2026-11-13

### Added

- Offline mode (#7): pages opened before stay readable while Allmend is
  unreachable, with a banner „Offline – Stand vom …“. Adding an Ausgabe,
  changing Arbeitswege and adding a Velo tour also work offline: the entries
  wait in an outbox on the device and are transferred in order when the
  server is back; the header shows how many are waiting. What the server
  rejects (e.g. Arbeitswege changed elsewhere meanwhile) stays on the page
  „Nicht übertragen“ to correct or discard. Schiffe versenken and every other
  change need a connection and say so. Logout removes the offline copies and
  the outbox (with a warning while entries wait). Schema step 13 adds the
  table `offline_requests`.
- Browser tests with Playwright (`npm ci && npx playwright test`).

## [0.6.0] - 2026-11-13

### Added

- Ausgaben: statistics per group – a donut by main category with year,
  group total or own share and currency, plus the breakdown of one main
  category into its subcategories.
- Ausgaben: groups can be renamed and get new members; nobody is removed.
- Ausgaben: archive of settled entries with currency and year filter.

### Changed

- Ausgaben: categories are a fixed list (43 subcategories in seven main
  categories, as in Splitwise), picked from tinted cards with icons and an
  optional search. Schema step 12 maps existing categories (Splitwise names,
  German names, keys; empty becomes "Allgemein") and aborts naming every
  value it cannot map – run `allmend migrate --dry-run` on a copy first.
  The Splitwise import maps the export's categories the same way and refuses
  unknown ones.
- Ausgaben: the group page shows the entries since each currency was last
  settled, a "ausgeglichen am …" row links to the older ones; filter by
  currency instead of year.

## [0.5.0] - 2026-11-11

### Added

- Konto: "Darstellung" – Automatisch (wie das Gerät), Hell oder Dunkel (#17).
  Schema step 11 adds the setting; existing accounts stay on Automatisch.
- Verwaltung: admins can delete an account that has no data yet, e.g. an
  invitation to a wrong address. Accounts with data are disabled instead (#17).

### Changed

- Header on phones and tablets: the account menu stays top right, the
  modules wrap below it; on phones only the avatar is shown (#16).
- Start page on phones: module tiles in two compact columns (#18).

## [0.4.0] - 2026-11-11

### Added

- Schiffe versenken: new variant "Seeminen". Each side also hides three sea
  mines; you choose the ship you fire with, and a shot on a mine sinks that
  ship (#5).

### Changed

- Schiffe versenken: placing the fleet works on the board. Tap a ship to
  turn it around its middle, drag ships (and mines) to move them; the
  landing cells turn grey, overlapping or touching cells red. The list form
  stays available under "Als Liste bearbeiten".

### Removed

- The one-time import of an almanac database (`almanach.db`) and the
  variable `ALLMEND_LEGACY_DB`. Databases migrated with 0.3.0 or earlier
  keep their data and need nothing. Remove `ALLMEND_LEGACY_DB` from the
  container configuration if it is set: unknown variables stop the start.
  To switch from almanac, start 0.3.0 first.

### Fixed

- Schiffe versenken: board cells stay square on phones when it is your turn
  (the shot buttons and salvo checkboxes made the rows taller), and the
  12 × 12 board fits narrow screens.

## [0.3.0] - 2026-11-09

### Added

- Seiten: pages form a tree. Create a subpage from a page, see the path and
  the subpages on it, and arrange the tree in the list by drag and drop
  (mouse, or press and hold on touch). Without JavaScript, "Verschieben" on
  a page does the same. Existing pages stay on the top level, sorted by title.

### Changed

- Deleting a page moves its subpages up to its parent.

## [0.2.2] - 2026-11-09

### Security

- Finanzen: the "Kurse" card on the overview (time and result of the last
  price refresh) is shown to admins only. Its message names the price symbols
  of every account's securities, so other accounts could see which
  securities the admin holds.

## [0.2.1] - 2026-11-09

### Fixed

- Orte: the map shows OpenStreetMap tiles again. The tiles are requested with
  the site's origin as referrer; without any referrer OpenStreetMap blocks
  them (403, tile usage policy).

## [0.2.0] - 2026-11-09

Import of a real almanac database works now (the dry run of 0.1.0 failed).

### Added

- Finanzen: notes on securities (Markdown); the hand-written source of an
  old composition is imported into them.
- Finanzen: a dividend has its own payout currency.
- Finanzen: each year of the history has its own currency.
- Orte: GPS tracks without times (old KMZ lines) are imported and shown on
  their trip.

### Changed

- The released migration steps 0006 and 0007 were corrected in place
  (see ADR finance-currencies); 0.1.0 never completed an import.

## [0.1.0] - 2026-11-09

First release of Allmend, the rewrite of almanac as a family workbench.

### Added

- Accounts with Google login, per-module access and an admin role.
- Start page with links to the home network's services.
- Modules Velo, Finanzen, Arbeitswege, Orte, Ausgaben, Seiten and Schiffe versenken.
- One-time import of an existing almanac database; automatic backup before every migration.
