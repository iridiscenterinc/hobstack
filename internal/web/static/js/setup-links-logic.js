// setup-links-logic.js: which existing projects the wizard's step 3 offers to link (setup.js linksPicker). Pure, tested.

// linkChoices: with a category, the projects in it (case and spaces ignored) are offered as toggles, plus any project
// already ticked (it stays visible when the category changes); the rest goes into the "Link another project" select.
// Without a category only the ticked ones are toggles. Both lists are sorted by name.
export function linkChoices(projects, category, checked) {
  const cat = String(category || "").trim().toLowerCase();
  const on = new Set(checked || []);
  const byName = (a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }) || a.id - b.id;
  const inCat = (p) => !!cat && String(p.category || "").trim().toLowerCase() === cat;
  const shown = (projects || []).filter((p) => on.has(p.id) || inCat(p)).sort(byName);
  const ids = new Set(shown.map((p) => p.id));
  const others = (projects || []).filter((p) => !ids.has(p.id)).sort(byName);
  return { shown, others };
}
