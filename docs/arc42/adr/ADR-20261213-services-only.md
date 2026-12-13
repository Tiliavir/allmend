# ADR-20261213: The web layer uses services only

Status: Accepted

Extends [ADR access-and-data-scope](ADR-20261109-access-and-data-scope.md)
and [ADR typed-sqlite-repositories](ADR-20261109-typed-sqlite-repositories.md);
neither decision changes.

## Context
The architecture review of 2026-12-13 found that each module offers two
interfaces to `internal/webui`: its service and, through the exported field
`Service.Repo`, its repository. Handlers called the repository at 75 places.
Rules of a module therefore ended up in handlers:

- **Data scope**: who may read someone else's Arbeitswege and Reisen
  ("privat, lesbar") was decided twice, in `awPeople` and `orteOwner`, from
  `?person=`; the repositories filter by the owner they are given, not by
  the reader. The access ADR says "handlers never filter". No leak was
  found, but the next such handler could have one.
- **Domain rules**: e.g. Ausgaben's "an unchanged next date keeps the day
  (31)" and the assembly of the group page (marks, deleted entries,
  settled entries) lived in handlers.

## Decision
- **A module's interface is its service.** `internal/webui` calls service
  methods only; it never reaches a service's dependencies (`Repo`,
  `Accounts`, `Market` …). The repository stays as the module's internal
  seam to SQLite (one adapter, tested against a real database). The fields
  stay exported, so `cmd/allmend` and tests keep wiring services as struct
  literals; the architecture test below guards them instead of the
  compiler.
- **In the modules with people's data** (Velo, Finanzen, Arbeitswege, Orte,
  Ausgaben, Schiffe versenken, Seiten) every service method with a context
  takes the acting account (`account.Account`) right after it, also for
  reads, so the module, not the caller, decides what that account may see.
  Rules a form must not override move into the services too (an edit keeps
  its security, bike or day 31; a security keeps its archive state; only an
  admin sees the price-refresh status or the account list).
- **The data scope is code in one place.** `account.Modules` carries each
  module's **Datenbereich** (`account.Scope`), as in the table of the access
  ADR. `account.Readable(m, viewer, owner)` is the one rule for reading
  someone else's data: own data with access; someone else's only in a
  *privat, lesbar* module, if the owner has access and is not disabled.
  Services that read another owner's data (Arbeitswege: years; Orte:
  trips) check it themselves and answer `ErrNotFound` otherwise.
  `account.Service.Readable` lists the accounts for the person picker.
- **Enforced by tests, not by review:**
  - `internal/archtest` `TestServicesOnly`: webui selects no field of any
    `Service` of an Allmend package (type-checked, so a new or renamed
    field is caught too).
  - `internal/archtest` `TestServicesTakeTheActingAccount`: the rule on
    the acting account above, for the listed modules. It found
    `pages.Service.Parent`, which returned a parent's title regardless of
    the reader and left hiding it to the handler; it now takes the account
    and leaves out what that account may not read.
  - `account.TestReadable`: every module has a data scope; the rule per
    scope.
  - `store.TestDataScopeReadable`, `TestEditsStayOnTheirParent`,
    `TestAdminOnlyAndPeople`: through the services, against SQLite.

## Why
*Locality*: a rule of a module is changed and tested in that module. The
data scope is a non-negotiable (no data leak), so it belongs behind the
module's interface, not in each handler. A test that fails beats a rule in
`CLAUDE.md` an agent may overlook (Markus: rules he cares about get an
enforcing check).

## Consequences
- More service methods, many of them one line; each states the acting
  account. Handler tests stay as they are; the rules are tested at the
  service interface.
- Adding a module: the service is the only thing webui sees (see
  `CLAUDE.md`, "Adding a module").
- `internal/demo` and `cmd/allmend` (composition root) may still use
  repositories, e.g. to seed market data.
