// usage-logic.js: the texts and choices of a Claude usage limit on a project (GET /api/projects/{id} "usage",
// web/account_limit.go). No DOM; tested in scripts/jstest/usage-logic.test.mjs.

const pad = (n) => String(n).padStart(2, "0");
const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// resetText: when an account works again, in local time: "at 21:50", "tomorrow at 01:40", "on Sat 26 Dec at 09:00";
// "" without a time.
export function resetText(until, now = new Date()) {
  if (!until) return "";
  const at = new Date(until);
  if (Number.isNaN(at.getTime())) return "";
  const hm = `${pad(at.getHours())}:${pad(at.getMinutes())}`;
  const day = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((day(at) - day(now)) / 86400000);
  if (days <= 0) return `at ${hm}`;
  if (days === 1) return `tomorrow at ${hm}`;
  return `on ${DAYS[at.getDay()]} ${at.getDate()} ${MONTHS[at.getMonth()]} at ${hm}`;
}

// switchChoices: the accounts the project can move to, the ones that work first; used = used up too (shown, disabled).
export function switchChoices(u, now = new Date()) {
  return (u?.switchTo || [])
    .map((c) => ({ id: c.id, name: c.name, used: !!c.until && new Date(c.until) > now, until: c.until || null }))
    .sort((a, b) => Number(a.used) - Number(b.used));
}

// usageLine: the board's line about the account. waiting = paused by the limit: {kind "limit", text}; moved to
// another account: {kind "moved", text, back} (back = the home account's id when Switch back can work now, else null).
export function usageLine(u, now = new Date()) {
  if (!u) return null;
  if (u.waiting) {
    const when = resetText(u.until, now);
    return { kind: "limit", text: `Claude usage limit on ${u.accountName}${when ? ` · resets ${when}` : ""}. The team starts again by itself then` };
  }
  if (u.home) {
    const when = resetText(u.home.until, now);
    const homeUsed = !!u.home.until && new Date(u.home.until) > now;
    return {
      kind: "moved",
      text: `On ${u.accountName} while ${u.home.name} is used up · back on ${u.home.name} by itself ${when || "when it resets"}`,
      back: homeUsed ? null : u.home.id,
    };
  }
  return null;
}
