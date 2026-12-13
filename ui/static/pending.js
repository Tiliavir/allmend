// Entries still in the outbox on their list pages (ADR offline-first).
// A list page carries <template data-pending-for="/path/of/the/form"> where
// such rows belong; the server defines their HTML, this only fills in the
// form's values as text:
//   data-pending-where="field^=prefix" or "field=value"  which entries
//   [data-field="name"]                                  text from a field
//   [data-format="num1|num2|date"]                       formats that text
//   [data-pending-state]                                 "noch nicht übertragen" / "abgelehnt – korrigieren"
//   [data-pending-link]                                  link to the entry in the outbox
// While at least one row is there, elements marked data-pending-empty hide
// and [data-pending-list] (a list the server left empty and hidden) shows.

const num1 = new Intl.NumberFormat("de-DE", { minimumFractionDigits: 1, maximumFractionDigits: 1 });
const num2 = new Intl.NumberFormat("de-DE", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

function format(value, how) {
  if (how === "num1" || how === "num2") {
    const n = Number(value);
    if (value === "" || Number.isNaN(n)) return value;
    return (how === "num1" ? num1 : num2).format(n);
  }
  if (how === "date") {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
    return m ? `${m[3]}.${m[2]}.${m[1]}` : value;
  }
  return value;
}

function matches(where, fields) {
  if (!where) return true;
  const m = /^([a-z_]+)(\^?=)(.*)$/.exec(where);
  if (!m) throw new Error(`data-pending-where: ${where}`);
  const v = fields[m[1]] ?? "";
  return m[2] === "^=" ? v.startsWith(m[3]) : v === m[3];
}

function row(tpl, e) {
  const frag = tpl.content.cloneNode(true);
  for (const el of frag.querySelectorAll("[data-field]")) {
    const v = e.fields[el.dataset.field] ?? "";
    if (v !== "") el.textContent = format(v, el.dataset.format);
  }
  for (const el of frag.querySelectorAll("[data-pending-state]")) {
    el.textContent = e.state === "abgelehnt" ? "abgelehnt – korrigieren" : "noch nicht übertragen";
  }
  for (const el of frag.querySelectorAll("[data-pending-link]")) {
    el.href = e.state === "abgelehnt" ? `/offline/eintrag/${e.id}` : "/offline";
  }
  for (const el of frag.children) el.dataset.pendingRow = "";
  return frag;
}

/** showPending puts the given outbox entries on this page (again). */
export function showPending(entries) {
  for (const el of document.querySelectorAll("[data-pending-row]")) el.remove();
  let shown = 0;
  for (const tpl of document.querySelectorAll("template[data-pending-for]")) {
    for (const e of entries) {
      if (e.path !== tpl.dataset.pendingFor || !matches(tpl.dataset.pendingWhere, e.fields)) continue;
      tpl.after(row(tpl, e));
      shown++;
    }
  }
  for (const el of document.querySelectorAll("[data-pending-empty]")) el.hidden = shown > 0;
  for (const el of document.querySelectorAll("[data-pending-list]")) el.hidden = shown === 0;
}
