package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ComposeProfile is a saved Docker Compose selection of a project folder: the compose files (relative paths, in
// order), compose's own profiles to enable and the services to start (empty = all of them).
type ComposeProfile struct {
	ID        int64     `json:"id"`
	ProjectID int64     `json:"projectId"`
	FolderID  int64     `json:"folderId"`
	Name      string    `json:"name"`
	Files     []string  `json:"files"`
	Profiles  []string  `json:"composeProfiles"`
	Services  []string  `json:"services"`
	ForAgents bool      `json:"forAgents"` // agents get the start / stop commands in their turn while it is active
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// MaxComposeProfileName is the longest profile name.
const MaxComposeProfileName = 40

// ErrComposeProfileName: the name is empty, too long or already used in the folder.
var ErrComposeProfileName = errors.New("a profile needs a name of 1-40 characters, not used by another profile of the folder")

const composeCols = `id, project_id, folder_id, name, files, compose_profiles, services, for_agents, position, created_at, updated_at`

func scanComposeProfile(sc interface{ Scan(...any) error }) (ComposeProfile, error) {
	var c ComposeProfile
	var files, profiles, services, created, updated string
	if err := sc.Scan(&c.ID, &c.ProjectID, &c.FolderID, &c.Name, &files, &profiles, &services, &c.ForAgents, &c.Position,
		&created, &updated); err != nil {
		return c, err
	}
	c.Files, c.Profiles, c.Services = parseList(files), parseList(profiles), parseList(services)
	c.CreatedAt, c.UpdatedAt = parseTime(created), parseTime(updated)
	return c, nil
}

// ListComposeProfiles returns the project's profiles, by folder and position.
func (s *Store) ListComposeProfiles(projectID int64) ([]ComposeProfile, error) {
	rows, err := s.db.Query(`SELECT `+composeCols+` FROM compose_profiles WHERE project_id = ? ORDER BY folder_id, position, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ComposeProfile{}
	for rows.Next() {
		c, err := scanComposeProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetComposeProfile(id int64) (ComposeProfile, error) {
	c, err := scanComposeProfile(s.db.QueryRow(`SELECT `+composeCols+` FROM compose_profiles WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ComposeProfile{}, ErrNotFound
	}
	return c, err
}

// checkComposeName trims the name and refuses an empty, too long or duplicate one (another profile of the folder).
func (s *Store) checkComposeName(c *ComposeProfile) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || utf8.RuneCountInString(c.Name) > MaxComposeProfileName {
		return ErrComposeProfileName
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM compose_profiles WHERE folder_id = ? AND name = ? AND id != ?`,
		c.FolderID, c.Name, c.ID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrComposeProfileName
	}
	return nil
}

// CreateComposeProfile adds a profile at the end of its folder's list. The folder must belong to the project.
func (s *Store) CreateComposeProfile(c *ComposeProfile) error {
	if err := s.checkComposeName(c); err != nil {
		return err
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM project_folders WHERE id = ? AND project_id = ?`, c.FolderID, c.ProjectID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("folder %d is not in project %d: %w", c.FolderID, c.ProjectID, ErrNotFound)
	}
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM compose_profiles WHERE folder_id = ?`, c.FolderID).Scan(&c.Position); err != nil {
		return err
	}
	ts := now()
	res, err := s.db.Exec(`INSERT INTO compose_profiles (project_id, folder_id, name, files, compose_profiles, services, for_agents, position,
		created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.ProjectID, c.FolderID, c.Name, jsonList(c.Files),
		jsonList(c.Profiles), jsonList(c.Services), c.ForAgents, c.Position, ts, ts)
	if err != nil {
		return err
	}
	c.ID, err = res.LastInsertId()
	c.CreatedAt, c.UpdatedAt = parseTime(ts), parseTime(ts)
	return err
}

// UpdateComposeProfile saves the name, files, profiles, services and the agents' flag (not the folder).
func (s *Store) UpdateComposeProfile(c ComposeProfile) error {
	old, err := s.GetComposeProfile(c.ID)
	if err != nil {
		return err
	}
	c.FolderID = old.FolderID
	if err := s.checkComposeName(&c); err != nil {
		return err
	}
	return mustAffect(s.db.Exec(`UPDATE compose_profiles SET name = ?, files = ?, compose_profiles = ?, services = ?, for_agents = ?,
		updated_at = ? WHERE id = ?`, c.Name, jsonList(c.Files), jsonList(c.Profiles), jsonList(c.Services), c.ForAgents, now(), c.ID))
}

// DeleteComposeProfile deletes the profile; a folder that had it active goes back to the default selection.
func (s *Store) DeleteComposeProfile(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE project_folders SET compose_profile_id = NULL WHERE compose_profile_id = ?`, id); err != nil {
		return err
	}
	if err := mustAffect(tx.Exec(`DELETE FROM compose_profiles WHERE id = ?`, id)); err != nil {
		return err
	}
	return tx.Commit()
}

// SetActiveComposeProfile makes the profile the folder's active one (nil = the default selection). The profile
// must belong to the folder.
func (s *Store) SetActiveComposeProfile(folderID int64, profileID *int64) error {
	if profileID != nil {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM compose_profiles WHERE id = ? AND folder_id = ?`, *profileID, folderID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("profile %d is not in folder %d: %w", *profileID, folderID, ErrNotFound)
		}
	}
	return mustAffect(s.db.Exec(`UPDATE project_folders SET compose_profile_id = ? WHERE id = ?`, nullPtr(profileID), folderID))
}

// BranchRun is the latest run on a git branch in a folder: who worked on it, when and on which task.
type BranchRun struct {
	AgentName string    `json:"agent"`
	TaskID    *int64    `json:"taskId"`
	TaskRef   string    `json:"taskRef"`
	EndedAt   time.Time `json:"when"`
}

// LatestRunsOnBranches returns, for each of the branches, the latest finished run that started on it in an agent
// whose home folder has this path (any project). Branches with no run have no entry.
func (s *Store) LatestRunsOnBranches(folderPath string, branches []string) (map[string]BranchRun, error) {
	out := map[string]BranchRun{}
	if len(branches) == 0 {
		return out, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(branches)), ",")
	args := []any{folderPath}
	for _, b := range branches {
		args = append(args, b)
	}
	rows, err := s.db.Query(`SELECT r.git_branch, a.name, r.task_id, t.number, r.ended_at
		FROM runs r JOIN agents a ON a.id = r.agent_id
		JOIN project_folders f ON f.id = COALESCE(a.folder_id,
			(SELECT id FROM project_folders WHERE project_id = a.project_id ORDER BY position, id LIMIT 1))
		LEFT JOIN tasks t ON t.id = r.task_id
		WHERE f.path = ? AND r.ended_at IS NOT NULL AND r.git_branch IN (`+marks+`)
		ORDER BY r.ended_at DESC, r.rowid DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var branch, agent, ended string
		var task, number sql.NullInt64
		if err := rows.Scan(&branch, &agent, &task, &number, &ended); err != nil {
			return nil, err
		}
		if _, seen := out[branch]; seen {
			continue
		}
		br := BranchRun{AgentName: agent, EndedAt: parseTime(ended)}
		if task.Valid {
			id := task.Int64
			br.TaskID = &id
			br.TaskRef = fmt.Sprintf("T-%d", number.Int64)
		}
		out[branch] = br
	}
	return out, rows.Err()
}
