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

// parseHeader reads one HTTP header: "Name: value", also as pasted from a curl command (-H "Name: value") or JSON
// ("Name": "value",). Without a ":" the whole text is the name.
export function parseHeader(text) {
  let s = String(text || "").trim().replace(/^(-H|--header)[\s=]+/, "").replace(/[\s,\\]+$/, "");
  const json = s.match(/^"([^"]+)"\s*:\s*"(.*)"$/);
  if (json) return { name: json[1].trim(), value: json[2].trim() };
  const q = s.match(/^(["'])(.*)\1$/);
  if (q) s = q[2];
  const i = s.indexOf(":");
  return i < 0 ? { name: s.trim(), value: "" } : { name: s.slice(0, i).trim(), value: s.slice(i + 1).trim() };
}

// headerOf joins what the two fields of a header row hold. A name typed as "Authorization: Bearer" keeps only the name,
// and what follows the ":" goes in front of the value; a scheme alone ("Bearer") is not a value.
export function headerOf(nameText, valueText) {
  const { name, value } = parseHeader(nameText);
  const v = String(valueText || "").trim();
  if (!v) return { name, value: /^(bearer|basic|token)$/i.test(value) ? "" : value };
  return { name, value: value && !v.toLowerCase().startsWith(value.toLowerCase() + " ") ? value + " " + v : v };
}

// splitNames splits a pasted list of secret names: commas, spaces or newlines; "NAME=value" keeps only NAME
// (never the value: a secret's value is set per project, not here).
export function splitNames(text) {
  return String(text || "").split(/[\s,;]+/).map((x) => x.split("=")[0].trim()).filter(Boolean);
}
