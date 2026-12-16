// Pure logic for row-list.js (tested in scripts/jstest/row-list.test.mjs).

// splitArgs splits a pasted command line into arguments, the way a shell would for simple cases:
// whitespace separates, "double" and 'single' quotes keep spaces, a backslash escapes the next character
// outside single quotes. Newlines count as whitespace.
export function splitArgs(text) {
  const out = [];
  let cur = "", has = false, quote = "";
  const s = String(text || "");
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (quote) {
      if (c === quote) quote = "";
      else if (c === "\\" && quote === '"' && i + 1 < s.length) cur += s[++i];
      else cur += c;
    } else if (c === '"' || c === "'") { quote = c; has = true; }
    else if (c === "\\" && i + 1 < s.length) { cur += s[++i]; has = true; }
    else if (/\s/.test(c)) { if (has) out.push(cur); cur = ""; has = false; }
    else { cur += c; has = true; }
  }
  if (has) out.push(cur);
  return out;
}

// splitNames splits a pasted list of secret names: commas, spaces or newlines; "NAME=value" keeps only NAME
// (never the value: a secret's value is set per project, not here).
export function splitNames(text) {
  return String(text || "").split(/[\s,;]+/).map((x) => x.split("=")[0].trim()).filter(Boolean);
}
