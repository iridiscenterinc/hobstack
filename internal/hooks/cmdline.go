package hooks

// windowsCmdLine is the command line cmd.exe gets for a hook command: /S /C with the command
// wrapped in one more pair of quotes. With /S cmd removes exactly that outer pair, so a command
// that itself starts and ends with a quote ("C:\Program Files\x.exe" "arg") is kept as written.
// Used by exec_windows.go; a plain function so it is tested on every OS.
func windowsCmdLine(command string) string {
	return `cmd /S /C "` + command + `"`
}
