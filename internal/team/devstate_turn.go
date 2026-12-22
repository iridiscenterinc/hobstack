package team

import (
	"strings"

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
	// one command per compose project: the main files, then each separate stack (as the app starts them)
	var up, stop []string
	for _, part := range devstate.Parts(home.Path, devstate.Selection{Files: c.Files, Profiles: c.Profiles, Services: c.Services}) {
		up = append(up, "`"+devstate.CommandLine(devstate.UpArgs(part))+"`")
		stop = append(stop, "`"+devstate.CommandLine(devstate.StopArgs(devstate.Selection{Files: part.Files, Profiles: part.Profiles}, part.Services))+"`")
	}
	if len(up) == 0 {
		return ""
	}
	return "Local services: start them with " + strings.Join(up, " and ") + "; stop with " + strings.Join(stop, " and ") +
		". Do not use other compose files unless the task asks."
}
