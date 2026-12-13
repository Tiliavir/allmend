# 12 Glossary

The domain language of Allmend. Use these terms in the UI, in code, in docs,
issues and conversations, and nothing else for the same thing.

- **Bold** is the canonical term: the German word the family sees in the UI.
  In parentheses the English term used in code and English docs.
- _Avoid_ lists words that mean the same thing and must not be used for it.
- General programming terms (migration, backup, session …) are not listed.

```mermaid
flowchart LR
  Konto[Benutzerkonto] -->|has Zugriff on| Modul
  Modul -->|has one| Datenbereich
  Konto -->|is Eigentümer of| Daten[owned data]
  Admin -.->|is a| Konto
  Startseite --> Link
```

## Workbench

**Allmend**:
The family workbench as a whole: the **Startseite** plus all **Module**.
Alemannic for the commons of a village.
_Avoid_: almanac, Almanach, Hearth, app (for the product)

**Modul** (module):
A self-contained area of Allmend with its own data and pages, e.g. **Velo**
or **Ausgaben**. An **Admin** grants **Zugriff** per module.
_Avoid_: app, plugin, feature, tool

**Benutzerkonto** (account), short **Konto**:
A person using Allmend, with a status *eingeladen*, *aktiv* or *gesperrt*.
Say *Konto* only where it is clear that a person is meant, not a **Bankkonto**.
_Avoid_: user, Benutzer, Nutzer, Profil

**Admin**:
A **Konto** that manages Konten, **Zugriff**, **Links** and the **Startseite**.
Being admin grants no access to other people's private data.
_Avoid_: superuser, Verwalter

**Zugriff** (module access):
Whether a **Konto** may use a **Modul** at all: yes or no.
_Avoid_: permission, role, Berechtigung (for module access)

**Datenbereich** (data scope):
Who sees and edits which data within a **Modul**; fixed per module, never
configured. One of *privat*, *privat, lesbar*, *gemeinsam*, *Mitglieder*,
*gegeneinander*, *öffentlich*.
_Avoid_: visibility, sharing setting

**Eigentümer** (owner):
The **Konto** that created a piece of data; for *privat* data the only one who
sees it.
_Avoid_: creator, author, Besitzer

**Startseite** (start page):
The intranet entry page: public **Links** without login; after login also the
account's **Module** and short teasers.
_Avoid_: home, dashboard, welcome page, Willkommensseite

**Link**:
An entry on the **Startseite** pointing to another service in the home
network, marked public or not by an **Admin**.
_Avoid_: bookmark, tile, Dienst (for a single link; *Dienste* is the heading)

**Darstellung** (theme):
The colour scheme a **Konto** chose: automatic, light or dark.
_Avoid_: skin, mode

## Offline

**Kopie** (copy):
A page kept on one device, shown at once (**Kopie zuerst**) or while the
server is unreachable. The chip in the header shows its time.
_Avoid_: cache (in the UI), snapshot, Stand (for the page itself)

**Kopie zuerst** / **Server zuerst** / **Nur online** (copy first / server
first / online only):
How a page is shown: from the **Kopie** at once and checked in the
background; from the server and the **Kopie** only offline; never offline.
_Avoid_: offline first, network first, cache first (in docs about one view)

**Outbox**:
The list on one device of form submissions made while the server was
unreachable, waiting to be sent.
_Avoid_: queue, sync queue, Warteschlange

**Vorgang** (outbox entry):
One form submission in the **Outbox**, bound to the **Konto** it was made with
and sent exactly once.
_Avoid_: request, job, change set

**Nicht übertragen** (rejected entry):
A **Vorgang** the server refused; it stays until the user corrects and
resends it or discards it.
_Avoid_: failed, lost, error entry

## Seiten

**Seite** (page):
A Markdown page of the mini wiki, written in the UI. Network documentation
and the shopping list are Seiten.
_Avoid_: wiki article, note, document, post

**Unterseite** (subpage):
A **Seite** below another one in the tree; never readable by more Konten than
its parent.
_Avoid_: child page, nested page

**Rechte** (rights):
Who may read (*Leser*) and who may edit a **Seite**: everyone with **Zugriff**
or selected Konten. Edit rights are always within the readers.
_Avoid_: permissions, ACL, Freigabe

**Version** (revision):
A saved state of a **Seite**; every save creates one, any can be restored.
_Avoid_: history entry, snapshot, Fassung (except "aktuelle Fassung")

## Velo

**Velo** (bike):
The cycling module; also one bicycle of the owner.
_Avoid_: Rad, Fahrrad, Randdistanz, bicycle

**Tour**:
One ride on a **Velo** with date and distance.
_Avoid_: ride, trip, Fahrt, activity

**Reparatur** (repair):
A cost spent on one **Velo**.
_Avoid_: service, maintenance, expense

**Monatsziel** (monthly goal):
The distance the owner wants to ride in a month.
_Avoid_: challenge, target, milestone

**Rekord** (personal record):
A personal best over all **Touren**, e.g. longest tour.
_Avoid_: achievement, badge

## Arbeitswege

**Arbeitswege** (commute):
The module that records, per **Konto** and calendar year, the days of each
month by kind (office by car/train or bike, home office, holiday, sick …) and
derives kilometres and the German *Entfernungspauschale*.
_Avoid_: Pendeln, Fahrtenbuch, commute log

**Arbeitsweg-Jahr** (commute year):
One **Konto**'s Arbeitswege record for one calendar year.
_Avoid_: year (alone), Jahresbogen

**Entfernungspauschale**:
The German tax allowance per km of one-way distance and commuting day, by year.
_Avoid_: Pendlerpauschale, Kilometerpauschale

## Orte

**Orte** (places):
The module for **Reisen**, **Verlauf** and **Karte**.
_Avoid_: Locations, Geo, Maps

**Reise** (trip):
A named journey with a **Zeitraum**, **Orte** and an optional **Track**,
imported from one KML/KMZ file. Readable by the family.
_Avoid_: List, Liste, Urlaub, journey, holiday

**Ort** (place):
A named point of a **Reise**.
_Avoid_: location, POI, marker, Wegpunkt

**Track**:
The line travelled on a **Reise**.
_Avoid_: route, path, Strecke

**Zeitraum** (date range):
First and last day of a **Reise**; required for every Reise.
_Avoid_: period, duration, Dauer

**Verlauf** (location history):
The owner's Google location history: points and **Aufenthalte** per day.
Only the owner sees it.
_Avoid_: Timeline, history, Standortverlauf, tracking

**Aufenthalt** (stay):
A span of time the **Verlauf** shows at one position; it has a kind, no name.
_Avoid_: visit, stop, Besuch

**Import**:
One file read into **Verlauf** that adds only what is newer than what is
stored; can be undone as a whole.
_Avoid_: upload, sync

**Karte** (map):
The heatmap of everywhere the owner has been, from **Verlauf** and **Reisen**.
Only the owner sees it.
_Avoid_: "Wo ich schon war" (page title only), world map, explored map

## Finanzen

**Finanzen** (finance):
The owner's private wealth overview.
_Avoid_: Portfolio (for the module), Vermögen (for the module), money

**Anlage** (asset):
A manually maintained position with a kind: **Bankkonto**, *Bauspar*,
*Vorsorge* (pension) or *Sachwert* (tangible asset).
_Avoid_: account, position

**Bankkonto** (bank account), short **Konto**:
An **Anlage** held at a bank. Say *Konto* only where it is clear that no
**Benutzerkonto** is meant, e.g. within **Finanzen**.
_Avoid_: account (alone), Girokonto, Sparkonto (for the kind)

**Wertpapier** (security):
A traded instrument with a symbol whose prices are fetched.
_Avoid_: stock, Aktie (for all of them), Titel, instrument

**Transaktion** (transaction):
A buy or sell of a **Wertpapier**, in its currency.
_Avoid_: order, trade, Buchung

**Dividende** (dividend):
A payout of a **Wertpapier**, in the currency it was paid in.
_Avoid_: distribution, Ausschüttung

**Bestand** (holding):
What is held of one **Wertpapier** after all its **Transaktionen**.
_Avoid_: position, Stückzahl (for the whole state)

**Depot** (portfolio):
All **Bestände** of the owner together.
_Avoid_: portfolio, securities account

**Kurs** (price):
The daily closing price of a **Wertpapier**; once stored it never changes.
_Avoid_: quote, rate, Preis

**Wechselkurs** (exchange rate):
The daily rate from one currency into the **Basiswährung**.
_Avoid_: rate (alone), FX

**Basiswährung** (base currency):
The currency amounts are converted into for totals (EUR).
_Avoid_: home currency, default currency

**Jahresstand** (yearly snapshot):
The manually recorded wealth at the end of one year, in one currency.
_Avoid_: year (alone), snapshot, Jahresabschluss

**Zusammensetzung** (composition):
How a fund splits into regions, sectors or asset classes.
_Avoid_: breakdown, allocation

**Risikoklasse** (risk class):
The risk level 1–7 of a **Wertpapier**, derived from its **Kurse** or set by hand.
_Avoid_: risk score, SRI

## Ausgaben

**Ausgaben** (expenses):
The module for sharing costs within **Gruppen**; a Splitwise replacement.
_Avoid_: Splitwise, Kosten, Finanzen

**Gruppe** (group):
A named set of at least two **Mitglieder** who share costs. Never deleted.
_Avoid_: Haushalt (for the concept), team, circle

**Mitglied** (member):
A **Konto** in a **Gruppe**; sees all of the group. Never removed.
_Avoid_: participant, Teilnehmer, user

**Eintrag** (entry):
An **Ausgabe** or a **Zahlung** in a **Gruppe**.
_Avoid_: transaction, Buchung, record

**Ausgabe** (expense):
An **Eintrag** where one **Mitglied** paid for the **Anteile** of others.
_Avoid_: cost, bill, Rechnung

**Zahlung** (payment):
An **Eintrag** where one **Mitglied** pays another back.
_Avoid_: transfer, settlement, Überweisung, Rückzahlung

**Anteil** (share):
What one **Mitglied** owes of an **Ausgabe**; the Anteile add up to its amount.
_Avoid_: split, portion, part

**Saldo** (balance):
Per **Mitglied** and currency: paid minus owed. Never converted between
currencies.
_Avoid_: debt, Schulden, Kontostand

**Ausgeglichen** (settled):
A currency of a **Gruppe** in which every **Saldo** is zero; the **Einträge**
up to that point move to the archive. Always computed, never stored.
_Avoid_: closed, paid off, erledigt

**Änderung** (change):
One recorded write of an **Eintrag** (erfasst, geändert, gelöscht,
automatisch gebucht) or a **wiederkehrende** Ausgabe (erfasst, geändert,
beendet), with who and when. Kept for good; what changed is computed by
comparing two versions. In the lists marked *neu*, *geändert* or
*gelöscht* until the next **Letzter Besuch**.
_Avoid_: Aktivität, Verlauf (that is Orte), Log, edit

**Letzter Besuch** (last visit):
Per **Mitglied** and **Gruppe**: the moment up to which **Änderungen** count
as seen. Opening the group starts a visit; openings within 30 minutes
belong to it. Not an **Aufenthalt** in Orte.
_Avoid_: zuletzt gelesen, last read

**Wiederkehrend** (recurring):
An **Ausgabe** booked automatically every month.
_Avoid_: Dauerauftrag, subscription, repeating

**Bereich** (main category):
One of the seven top-level groups of **Kategorien** (Freizeit, Essen &
Trinken, Wohnen, Leben, Verkehr, Nebenkosten, Allgemein).
_Avoid_: main category, Hauptkategorie

**Kategorie** (category):
The fixed kind of an **Ausgabe**, e.g. Lebensmittel; its **Bereich** follows
from it. **Zahlungen** have none.
_Avoid_: subcategory, Unterkategorie, tag, label

**Nicht geteilt** (unsplit):
An imported **Ausgabe** without payer and **Anteile**.
_Avoid_: unassigned, orphan

## Schiffe versenken

**Schiffe versenken** (battleship):
The game two **Konten** play against each other.
_Avoid_: battleship (in UI and docs), Schiffeversenken, Seeschlacht

**Spiel** (game):
One match between two **Konten**, with a **Variante**; in *Aufstellung*,
*läuft* or *beendet*.
_Avoid_: match, round, Partie, Runde

**Variante** (variant):
The rule set of a **Spiel**: *klassisch*, *Treffer-Serie*, *Salve*,
*Großes Meer* or *Seeminen*.
_Avoid_: mode, rules, Modus

**Flotte** (fleet):
All **Schiffe** of one side.
_Avoid_: ships (for the set), Armada

**Meer** (board):
The grid of one side.
_Avoid_: board, grid, field, Spielfeld

**Aufstellung** (setup):
Placing the **Flotte** (and **Seeminen**) on one's **Meer** before the first shot.
_Avoid_: placement, Platzierung

**Schuss** (shot):
One fired cell; its result is *Wasser*, *Treffer*, *versenkt* or *Mine*.
_Avoid_: move, Zug, attack

**Seemine** (sea mine):
A one-cell trap of the *Seeminen* **Variante**: a **Schuss** on it sinks the
firing **Schiff**.
_Avoid_: bomb, trap

## Open terminology questions

Places where code or UI does not follow this glossary yet. Decide, then fix
the code or this chapter.

1. **Reise** is `places.List` in code. Proposal: rename the type to `Trip`.
2. **Heatmap** names two things: Velo's calendar of riding days and Orte's
   **Karte**. Proposal: Velo's is "Fahrtage" (its UI heading), Orte's is
   **Karte**.
3. **Year** is three types: `commute.Year` (**Arbeitsweg-Jahr**),
   `finanzen.Year` (**Jahresstand**) and Velo's year overview. Fine as Go
   names inside their package; in docs and talk always say the full term.
4. **Share** is `ausgaben.Share` (**Anteil**) and `finanzen.Share` (part of a
   **Zusammensetzung**). Same remark as 3.
5. **Position** in Finanzen code is a row of the wealth overview (a **Bestand**
   or an **Anlage**). Proposal: keep it as a view term, not a domain term.
