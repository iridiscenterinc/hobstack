package team

import (
	"fmt"

	"hobstack/internal/devstate"
)

// FolderBusyError: a git or Docker action is refused because something works in the same checkout.
type FolderBusyError struct {
	Agent string // the agent working there; "" = a project hook command
}

func (e FolderBusyError) Error() string {
	if e.Agent == "" {
		return "a project hook is running there"
	}
	return fmt.Sprintf("%s is working there", e.Agent)
}

// WorkingIn returns the first agent (any project) whose active run works in the same checkout as key (the repo
// root: the folder, a folder inside it or one that holds it).
func (t *Team) WorkingIn(key string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.workingInLocked(key)
}

func (t *Team) workingInLocked(key string) (string, bool) {
	for _, ar := range t.active {
		if devstate.SameCheckout(ar.dir, key) {
			return ar.agentName, true
		}
	}
	return "", false
}

// HoldFolder starts a git or Docker action on the checkout key: refused with FolderBusyError while an agent works
// there or extraBusy says so (a hook command); otherwise no run starts there (in any project) until release.
// The check and the hold happen under t.work, the lock Reconcile and every run start hold from the hold check until
// the run is in t.active: a start in flight finishes first (and is then seen working), so no run can start between them.
func (t *Team) HoldFolder(key string, extraBusy func() bool) (release func(), err error) {
	t.work.Lock()
	defer t.work.Unlock()
	t.mu.Lock()
	if name, ok := t.workingInLocked(key); ok {
		t.mu.Unlock()
		return nil, FolderBusyError{Agent: name}
	}
	if extraBusy != nil && extraBusy() {
		t.mu.Unlock()
		return nil, FolderBusyError{}
	}
	t.folderHolds[key]++
	t.mu.Unlock()
	done := false
	return func() {
		t.mu.Lock()
		if done {
			t.mu.Unlock()
			return
		}
		done = true
		if t.folderHolds[key]--; t.folderHolds[key] <= 0 {
			delete(t.folderHolds, key)
		}
		t.mu.Unlock()
		// the projects whose runs waited (Reconcile marked them pending) are reconciled again
		select {
		case t.wake <- struct{}{}:
		default:
		}
	}, nil
}

// folderHeld says whether a git or Docker action holds the checkout of path.
func (t *Team) folderHeld(path string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key := range t.folderHolds {
		if devstate.SameCheckout(path, key) {
			return true
		}
	}
	return false
}
