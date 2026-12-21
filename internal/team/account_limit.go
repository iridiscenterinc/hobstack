package team

import (
	"fmt"
	"log"
	"slices"
	"time"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// Usage limits: when a run fails because its Claude account hit the 5-hour, session or weekly limit, the account is
// marked used up until its reset (account_usage.limited_until) and the project pauses (projects.limit_wait), with the
// task back in Queued. The user can move the project to another account at once (SwitchAccount, from Needs you); the
// project then remembers its own account (projects.home_account) and goes back to it by itself once that account
// resets (CheckLimits, every minute). A project left waiting on its account starts again by itself at the reset.
//
// The account changes only between runs: a pending switch (t.switches) stops new runs, and Reconcile applies it once
// the project's last run ended. Changing the account starts new Claude sessions (store.SetProjectAccount), as a manual
// change does: a conversation never passes from one account to another.

// accountSwitch: a pending move of a project to another account.
type accountSwitch struct {
	to   int64  // the new account; 0 = Default
	home *int64 // the account to go back to once it resets; nil = none (stays on `to`)
	note string // the chat note for every agent
}

// limitFallback: when claude's message has no reset time and no rate_limit_event told it, look again after this.
const limitFallback = 30 * time.Minute

// limitHit: a run failed because its account is used up. t.work is held (finish).
func (t *Team) limitHit(ar activeRun, a store.Agent, msg string) error {
	now := t.now()
	until := t.limitUntil(ar.accountID, msg, now)
	if err := t.st.SetAccountLimit(ar.accountID, until); err != nil {
		return err
	}
	name := t.accountName(ar.accountID)
	when := resetLabel(until, now)
	log.Printf("project %d: Claude account %s hit its usage limit (agent %s), resets %s", ar.projectID, name, a.Name, when)
	if ar.taskID != 0 {
		task, err := t.st.GetTask(ar.taskID)
		if err != nil {
			return err
		}
		if task.Status == store.StatusInProgress && task.AssigneeID == a.ID {
			task.Status = store.StatusQueued
			if err := t.saveTask(&task); err != nil {
				return err
			}
			t.taskEvent(task, "requeued", actorHobStack, fmt.Sprintf("Claude account %s hit its usage limit; back in the queue (resets %s)", name, when))
			t.emit(ar.projectID, "task", task)
		}
	}
	p, err := t.st.GetProject(ar.projectID)
	if err != nil {
		return err
	}
	defer t.emit(ar.projectID, "project", map[string]int64{"id": ar.projectID})
	// the project already moved to another account (or is moving): the task just waits for the next run there
	t.mu.Lock()
	_, switching := t.switches[ar.projectID]
	t.mu.Unlock()
	if accountOf(p) != ar.accountID || switching {
		return nil
	}
	// paused by the user: only the chat runs work; the user starts the team again
	if p.Paused && !t.limitWaiting(p.ID) {
		return t.note(ar.projectID, a.ID, fmt.Sprintf("Claude account %s hit its usage limit; it resets %s.", name, when), true)
	}
	if !p.Paused {
		if err := t.st.PauseForLimit(p.ID, fmt.Sprintf("Claude usage limit on %s · resets %s", name, when)); err != nil {
			return err
		}
		t.mu.Lock()
		t.cardHold[p.ID] = now
		t.mu.Unlock()
		return t.note(ar.projectID, a.ID, fmt.Sprintf("Claude account %s hit its usage limit. The team is paused and starts again by itself when it resets (%s); to go on now, switch to another account from Needs you.", name, when), true)
	}
	return nil
}

// limitUntil: when the account works again. claude's message first ("resets 9:50pm (Europe/Bucharest)"), then the
// last rate_limit_event of the account, else a fresh look in limitFallback.
func (t *Team) limitUntil(account int64, msg string, now time.Time) time.Time {
	if at, ok := runner.LimitReset(msg, now); ok {
		return at
	}
	if u, err := t.st.GetAccountUsage(account); err == nil && u != nil {
		if u.SevenDayUsed >= 1 && u.SevenDayResets.After(now) {
			return u.SevenDayResets
		}
		if u.FiveHourResets.After(now) {
			return u.FiveHourResets
		}
	}
	return now.Add(limitFallback)
}

// SwitchAccount moves the project to another Claude account while its own is used up (Needs you, "Switch to X").
// The project goes back to its own account by itself once that resets; switching to the own account ends that.
// The change waits for the project's runs to end; later = true then. A paused-by-limit project starts again.
func (t *Team) SwitchAccount(projectID, to int64) (later bool, err error) {
	t.work.Lock()
	p, err := t.st.GetProject(projectID)
	if err != nil {
		t.work.Unlock()
		return false, err
	}
	cur := accountOf(p)
	home, moved, err := t.st.HomeAccount(projectID)
	if err != nil {
		t.work.Unlock()
		return false, err
	}
	sw := accountSwitch{to: to}
	if moved && to != home {
		sw.home = &home
	} else if !moved && to != cur {
		sw.home = &cur
	}
	if sw.home != nil {
		limits, _ := t.st.AccountLimits(t.now())
		back := "when it resets"
		if until, ok := limits[*sw.home]; ok {
			back = "when it resets (" + resetLabel(until, t.now()) + ")"
		}
		sw.note = fmt.Sprintf("Claude account changed to %s while %s is used up; back on %s %s. Starting a new session.",
			t.accountName(to), t.accountName(*sw.home), t.accountName(*sw.home), back)
	} else {
		sw.note = "Claude account changed to " + t.accountName(to) + "; starting a new session."
	}
	t.mu.Lock()
	t.switches[projectID] = sw
	t.mu.Unlock()
	err = t.applySwitch(projectID)
	t.work.Unlock()
	t.Kick(projectID)
	return t.ProjectActive(projectID), err
}

// DropSwitch forgets the project's way back (the user chose the account in Settings) and any pending switch.
func (t *Team) DropSwitch(projectID int64) error {
	t.mu.Lock()
	delete(t.switches, projectID)
	t.mu.Unlock()
	return t.st.SetHomeAccount(projectID, nil)
}

// applySwitch changes the project's account once none of its runs is active. t.work is held.
func (t *Team) applySwitch(projectID int64) error {
	t.mu.Lock()
	sw, ok := t.switches[projectID]
	t.mu.Unlock()
	if !ok || t.ProjectActive(projectID) {
		return nil // a run still works on the old account: finish kicks again
	}
	t.mu.Lock()
	delete(t.switches, projectID)
	t.mu.Unlock()
	p, err := t.st.GetProject(projectID)
	if err != nil {
		return err
	}
	if accountOf(p) != sw.to {
		var to *int64
		if sw.to != 0 {
			to = &sw.to
		}
		if _, err := t.st.SetProjectAccount(projectID, to, sw.note); err != nil {
			return err
		}
	}
	if err := t.st.SetHomeAccount(projectID, sw.home); err != nil {
		return err
	}
	log.Printf("project %d: Claude account changed to %s", projectID, t.accountName(sw.to))
	// a team paused by the old account's limit goes on, unless the new account is used up too
	if p.Paused && t.limitWaiting(projectID) {
		limits, err := t.st.AccountLimits(t.now())
		if err != nil {
			return err
		}
		if _, used := limits[sw.to]; !used {
			if err := t.startTeamLocked(projectID); err != nil {
				return err
			}
		}
	}
	t.emit(projectID, "project", map[string]int64{"id": projectID})
	t.Kick(projectID)
	return nil
}

// CheckLimits (every minute): a project moved away from its account goes back once that account resets, and a
// project paused by a usage limit starts again once its account resets.
func (t *Team) CheckLimits(now time.Time) {
	t.work.Lock()
	defer t.work.Unlock()
	limits, err := t.st.AccountLimits(now)
	if err != nil {
		log.Printf("usage limits: %v", err)
		return
	}
	homes, err := t.st.HomeAccounts()
	if err != nil {
		log.Printf("usage limits: %v", err)
		return
	}
	for pid, home := range homes {
		if _, used := limits[home]; used {
			continue
		}
		t.mu.Lock()
		_, pending := t.switches[pid]
		if !pending {
			t.switches[pid] = accountSwitch{to: home,
				note: fmt.Sprintf("Claude account %s reset its usage limit: back on it. Starting a new session.", t.accountName(home))}
		}
		t.mu.Unlock()
		if err := t.applySwitch(pid); err != nil {
			log.Printf("project %d: switching back to %s: %v", pid, t.accountName(home), err)
		}
	}
	waits, err := t.st.LimitWaits()
	if err != nil {
		log.Printf("usage limits: %v", err)
		return
	}
	for _, pid := range waits {
		t.mu.Lock()
		_, pending := t.switches[pid]
		t.mu.Unlock()
		p, err := t.st.GetProject(pid)
		if pending || err != nil {
			continue
		}
		account := accountOf(p)
		if _, used := limits[account]; used {
			continue
		}
		if err := t.startTeamLocked(pid); err != nil {
			log.Printf("project %d: starting after the usage limit: %v", pid, err)
			continue
		}
		log.Printf("project %d: Claude account %s reset its usage limit; the team started again", pid, t.accountName(account))
		if root := t.rootAgent(pid); root != 0 {
			t.note(pid, root, fmt.Sprintf("Claude account %s reset its usage limit; the team started again.", t.accountName(account)), true)
		}
		t.emit(pid, "project", map[string]int64{"id": pid})
		t.Kick(pid)
	}
}

// limitWaiting: the project is paused because of a usage limit (and starts by itself at the reset).
func (t *Team) limitWaiting(projectID int64) bool {
	ids, err := t.st.LimitWaits()
	return err == nil && slices.Contains(ids, projectID)
}

func (t *Team) rootAgent(projectID int64) int64 {
	agents, err := t.st.ListAgents(projectID)
	if err != nil {
		return 0
	}
	for _, a := range agents {
		if a.ParentID == nil && !a.Detached {
			return a.ID
		}
	}
	return 0
}

func (t *Team) accountName(id int64) string {
	if id == 0 {
		return store.DefaultAccountName
	}
	if a, err := t.st.Account(id); err == nil {
		return a.Name
	}
	return fmt.Sprintf("account %d", id)
}

// accountOf: the project's account id, 0 = Default.
func accountOf(p store.Project) int64 {
	if p.AccountID == nil {
		return 0
	}
	return *p.AccountID
}

// resetLabel: "at 21:50" today, "tomorrow at 01:40", "on Sat 26 Dec at 09:00" (local time).
func resetLabel(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
	switch day(at).Sub(day(now)).Hours() / 24 {
	case 0:
		return "at " + at.Format("15:04")
	case 1:
		return "tomorrow at " + at.Format("15:04")
	}
	return "on " + at.Format("Mon 2 Jan") + " at " + at.Format("15:04")
}
