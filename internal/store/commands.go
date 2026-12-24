package store

import (
	"database/sql"
	"strings"
)

const (
	CmdAllow = "allow"
	CmdAsk   = "ask"
	CmdBlock = "block"
)

// CommandRule: a command prefix (e.g. "git push") and what happens to it.
type CommandRule struct {
	Prefix string `json:"prefix"`
	Mode   string `json:"mode"`
}

// DefaultCommandRules: what used to be blocked outright; three can be approved from Needs you.
var DefaultCommandRules = []CommandRule{
	{Prefix: "git push", Mode: CmdAsk},
	{Prefix: "rm -rf", Mode: CmdAsk},
	{Prefix: "brew install", Mode: CmdAsk},
	{Prefix: "sudo", Mode: CmdBlock},
}

// CommandRules returns the rules of a level (0 = global), by prefix; the list is always non-nil.
func (s *Store) CommandRules(projectID int64) ([]CommandRule, error) {
	rows, err := s.db.Query(`SELECT prefix, mode FROM command_rules WHERE project_id = ? ORDER BY prefix`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CommandRule{}
	for rows.Next() {
		var r CommandRule
		if err := rows.Scan(&r.Prefix, &r.Mode); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetCommandRules replaces all the rules of the level in one transaction.
func (s *Store) SetCommandRules(projectID int64, rules []CommandRule) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM command_rules WHERE project_id = ?`, projectID); err != nil {
		return err
	}
	ts := now()
	for _, r := range rules {
		if _, err := tx.Exec(`INSERT INTO command_rules (project_id, prefix, mode, updated_at) VALUES (?, ?, ?, ?)`,
			projectID, r.Prefix, r.Mode, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// upsertCommandRules adds the rules to the level inside the caller's transaction, keeping the level's other
// rules: a rule with a prefix the level already has replaces its mode.
func upsertCommandRules(tx *sql.Tx, projectID int64, rules []CommandRule) error {
	ts := now()
	for _, r := range rules {
		if _, err := tx.Exec(`INSERT INTO command_rules (project_id, prefix, mode, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (project_id, prefix) DO UPDATE SET mode = excluded.mode, updated_at = excluded.updated_at`,
			projectID, r.Prefix, r.Mode, ts); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ResetGlobalCommandRules() error { return s.SetCommandRules(0, DefaultCommandRules) }

// AddCommandGrant allows the agent's prefix on a task (taskID nil = in chat, until New chat).
// The same grant twice does not make a new row.
func (s *Store) AddCommandGrant(projectID, agentID int64, taskID *int64, prefix string) error {
	_, err := s.db.Exec(`INSERT INTO command_grants (project_id, agent_id, task_id, prefix, created_at)
		SELECT ?, ?, ?, ?, ? WHERE NOT EXISTS
		(SELECT 1 FROM command_grants WHERE agent_id = ? AND task_id IS ? AND prefix = ?)`,
		projectID, agentID, nullPtr(taskID), prefix, now(), agentID, nullPtr(taskID), prefix)
	return err
}

// AddUnblockGrant allows the agent's prefix on one task although a Block rule covers it (from a need_command card).
func (s *Store) AddUnblockGrant(projectID, agentID, taskID int64, prefix string) error {
	if _, err := s.db.Exec(`UPDATE command_grants SET unblock = 1 WHERE agent_id = ? AND task_id = ? AND prefix = ?`,
		agentID, taskID, prefix); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO command_grants (project_id, agent_id, task_id, prefix, unblock, created_at)
		SELECT ?, ?, ?, ?, 1, ? WHERE NOT EXISTS
		(SELECT 1 FROM command_grants WHERE agent_id = ? AND task_id = ? AND prefix = ?)`,
		projectID, agentID, taskID, prefix, now(), agentID, taskID, prefix)
	return err
}

// UnblockGrants: the grants of a run on the task that also lift a Block rule (a subset of CommandGrants).
func (s *Store) UnblockGrants(agentID, taskID int64) ([]string, error) {
	out := []string{}
	if taskID == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`SELECT DISTINCT prefix FROM command_grants WHERE agent_id = ? AND task_id = ? AND unblock = 1 ORDER BY prefix`,
		agentID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CommandGrants returns the prefixes allowed to the agent for a run on the given task
// (taskID 0 = a run without a task, i.e. the chat grants). Not consumed: they last as long as the task.
func (s *Store) CommandGrants(agentID, taskID int64) ([]string, error) {
	var tid any // NULL for chat
	if taskID != 0 {
		tid = taskID
	}
	rows, err := s.db.Query(`SELECT DISTINCT prefix FROM command_grants WHERE agent_id = ? AND task_id IS ? AND prefix NOT LIKE 'tool:%' ORDER BY prefix`,
		agentID, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ToolGrantPrefix marks a command_grants row that grants a tool (ToolGrantPrefix + "web"), not a command prefix.
const ToolGrantPrefix = "tool:"

// AddToolGrant gives the agent a tool ("web") for its runs on a task (taskID nil = in chat, until New chat),
// without ticking it on the agent. Kept in command_grants, so New chat and task deletion treat it as a command grant.
func (s *Store) AddToolGrant(projectID, agentID int64, taskID *int64, tool string) error {
	return s.AddCommandGrant(projectID, agentID, taskID, ToolGrantPrefix+tool)
}

// ToolGrants returns the tools granted to the agent for a run on the task (taskID 0 = a run without a task).
func (s *Store) ToolGrants(agentID, taskID int64) ([]string, error) {
	var tid any
	if taskID != 0 {
		tid = taskID
	}
	rows, err := s.db.Query(`SELECT DISTINCT prefix FROM command_grants WHERE agent_id = ? AND task_id IS ? AND prefix LIKE 'tool:%' ORDER BY prefix`,
		agentID, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, strings.TrimPrefix(p, ToolGrantPrefix))
	}
	return out, rows.Err()
}
