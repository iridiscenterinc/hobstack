//go:build !(darwin && cgo)

package main

// setMenuState: only the macOS menu bar shows the running agents and what waits on you (for now).
func setMenuState(menuState, func(url string)) {}
