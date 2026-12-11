// Pure logic of the Memory tab (memory.js): the Rules | Code split and the code notes' labels.
// Tested in scripts/jstest/memory.test.mjs.

// byKind: the rows of one kind ("rule" or "code"); a row with no kind is a rule
export function byKind(rows, kind) {
  return (rows || []).filter((m) => (m.kind || "rule") === kind);
}

export function kindCounts(rows) {
  return { rule: byKind(rows, "rule").length, code: byKind(rows, "code").length };
}

// pathSummary: "a/b.go +2" (the first path and how many more); "" for none
export function pathSummary(labels) {
  const l = labels || [];
  if (!l.length) return "";
  return l.length === 1 ? l[0] : `${l[0]} +${l.length - 1}`;
}

// staleText: the amber badge of a code note ("3 changes since", "path missing"); "" when it is up to date
export function staleText(stale) {
  if (!stale) return "";
  if ((stale.missingLabels || stale.missing || []).length) return "path missing";
  const n = (stale.tasks || []).length;
  return n ? `${n} ${n === 1 ? "change" : "changes"} since` : "";
}

// mapSummary: the tail of "Last mapped <ago> · ..." from the last init run
export function mapSummary(last) {
  return `$${Number(last.costUsd || 0).toFixed(2)} · ${last.added} added, ${last.updated} updated, ${last.forgotten} removed`;
}
