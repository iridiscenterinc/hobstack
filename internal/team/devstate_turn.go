package team

import (
	"hobstack/internal/devstate"
	"hobstack/internal/store"
)

// servicesTurn: the line telling the agent how to start the folder's local services, when the folder's active
// compose profile is saved with "Agents start this same profile" on; "" otherwise. It goes in the turn (like the
// Library lines), so turning it on or off keeps the sessions.
func (t *Team) servicesTurn(home store.Folder) string {
	if home.ComposeProfileID == nil {
		return ""
	}
	c, err := t.st.GetComposeProfile(*home.ComposeProfileID)
	if err != nil || !c.ForAgents || len(c.Files) == 0 {
		return ""
	}
	sel := devstate.Selection{Files: c.Files, Profiles: c.Profiles, Services: c.Services}
	stop := devstate.StopArgs(devstate.Selection{Files: c.Files, Profiles: c.Profiles}, c.Services)
	return "Local services: start them with `" + devstate.CommandLine(devstate.UpArgs(sel)) + "`; stop with `" +
		devstate.CommandLine(stop) + "`. Do not use other compose files unless the task asks."
}
