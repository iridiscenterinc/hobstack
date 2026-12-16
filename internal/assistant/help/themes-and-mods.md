# Themes and mods
Themes change how HobStack looks and where things sit; mods are add-ons (trusted JavaScript) that add features to HobStack's pages.

Themes: Settings → Appearance (`#/settings/appearance`). Mods: **Mods** in the main menu (`#/mods`); managing installed
mods and the global switch: Settings → Mods (`#/settings/mods`).

## Themes (Settings → Appearance, tab Theme)
- Built-in themes: Default, Neon night, Sakura. Click a card to use it (marked Current).
- **Import theme…**: a .zip, a theme.json, or drop a theme folder on the section. **From GitHub**: paste the GitHub
  address of a theme folder.
- Export (a .zip), Remove (not for built-ins). A card may say "Uses custom CSS".
- If a theme breaks the page, open HobStack with `?theme=default` at the end of the address for that load and use
  "Reset appearance to Default".

## Layout (Settings → Appearance, tab Layout)
Navigation (Top bar / Sidebar / Rail), Board (Columns / List / Grid), Chat (Drawer / Docked / Floating),
Task cards (Normal / Compact / Large), Density (Normal / Compact / Airy), Projects page (Table / Cards / List),
Logo (Logo / Logo and name), Main menu (Top bar / Bottom of the sidebar). "From theme" = the theme decides;
**Reset to theme** clears your choices. Under 1100 px wide the navigation goes back to the top bar and the chat to a drawer.

## Mods (the Mods page)
- Install from GitHub (paste the address), Choose files… (a .zip or files), Link a folder (dev)… (for writing a mod), or
  drop a mod folder or .zip on the page. Before installing you see what the mod does, where it appears and the
  permissions it asks for.
- "From the community": mods others published (Sort: Popular / New / Updated), with Install.
- An agent can propose a mod; it comes to Needs you, and you always decide.
- Settings → Mods: **Load mods** (off = no mod runs), and per mod Settings, Check for update, Export, Remove
  (asks whether to keep its data).

## Common problems
- A mod breaks a page: turn off Load mods in Settings → Mods, or open the page with `?mods=off` at the end of the address
  for one load, then remove the mod.
- "Community mods are unavailable right now": the community list could not be reached; installing from GitHub or a file
  still works.
