package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/berk/dev-line/apps/api/internal/models"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	s := &Store{db: sqlDB}
	if err := s.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS projects (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  requirement TEXT NOT NULL,
  repo_path TEXT NOT NULL DEFAULT '',
  repo_url TEXT NOT NULL DEFAULT '',
  starting_ref TEXT NOT NULL DEFAULT '',
  deploy_script TEXT NOT NULL DEFAULT '',
  prod_deploy_script TEXT NOT NULL DEFAULT '',
  stage TEXT NOT NULL,
  prd_markdown TEXT NOT NULL DEFAULT '',
  tech_markdown TEXT NOT NULL DEFAULT '',
  code_summary TEXT NOT NULL DEFAULT '',
  deploy_log TEXT NOT NULL DEFAULT '',
  verify_notes TEXT NOT NULL DEFAULT '',
  agent_id TEXT NOT NULL DEFAULT '',
  agent_url TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  run_status TEXT NOT NULL DEFAULT '',
  git_branch TEXT NOT NULL DEFAULT '',
  pr_url TEXT NOT NULL DEFAULT '',
  branch_url TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  type TEXT NOT NULL,
  message TEXT NOT NULL,
  created_at TEXT NOT NULL,
  FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
);
`)
	if err != nil {
		return err
	}
	for _, col := range []string{
		"ALTER TABLE projects ADD COLUMN agent_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE projects ADD COLUMN run_id TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE projects ADD COLUMN run_status TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE projects ADD COLUMN git_branch TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE projects ADD COLUMN pr_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE projects ADD COLUMN branch_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE projects ADD COLUMN starting_ref TEXT NOT NULL DEFAULT ''",
	} {
		_, _ = s.db.Exec(col) // ignore "duplicate column" on existing DBs
	}
	return nil
}

func (s *Store) ListProjects() ([]models.Project, error) {
	rows, err := s.db.Query(`SELECT ` + projectCols + ` FROM projects ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProject(id string) (*models.Project, error) {
	row := s.db.QueryRow(`SELECT `+projectCols+` FROM projects WHERE id = ?`, id)
	p, err := scanProject(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

const projectCols = `id, title, requirement, repo_path, repo_url, starting_ref, deploy_script, prod_deploy_script,
  stage, prd_markdown, tech_markdown, code_summary, deploy_log, verify_notes,
  agent_id, agent_url, run_id, run_status, git_branch, pr_url, branch_url,
  last_error, created_at, updated_at`

func (s *Store) InsertProject(p models.Project) error {
	_, err := s.db.Exec(`
INSERT INTO projects (
  id, title, requirement, repo_path, repo_url, starting_ref, deploy_script, prod_deploy_script,
  stage, prd_markdown, tech_markdown, code_summary, deploy_log, verify_notes,
  agent_id, agent_url, run_id, run_status, git_branch, pr_url, branch_url,
  last_error, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Title, p.Requirement, p.RepoPath, p.RepoURL, p.StartingRef, p.DeployScript, p.ProdDeployScript,
		string(p.Stage), p.PRDMarkdown, p.TechMarkdown, p.CodeSummary, p.DeployLog, p.VerifyNotes,
		p.AgentID, p.AgentURL, p.RunID, p.RunStatus, p.GitBranch, p.PrURL, p.BranchURL,
		p.LastError, p.CreatedAt.UTC().Format(time.RFC3339Nano), p.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) UpdateProject(p models.Project) error {
	p.UpdatedAt = time.Now().UTC()
	_, err := s.db.Exec(`
UPDATE projects SET
  title=?, requirement=?, repo_path=?, repo_url=?, starting_ref=?, deploy_script=?, prod_deploy_script=?,
  stage=?, prd_markdown=?, tech_markdown=?, code_summary=?, deploy_log=?, verify_notes=?,
  agent_id=?, agent_url=?, run_id=?, run_status=?, git_branch=?, pr_url=?, branch_url=?,
  last_error=?, updated_at=?
WHERE id=?`,
		p.Title, p.Requirement, p.RepoPath, p.RepoURL, p.StartingRef, p.DeployScript, p.ProdDeployScript,
		string(p.Stage), p.PRDMarkdown, p.TechMarkdown, p.CodeSummary, p.DeployLog, p.VerifyNotes,
		p.AgentID, p.AgentURL, p.RunID, p.RunStatus, p.GitBranch, p.PrURL, p.BranchURL,
		p.LastError, p.UpdatedAt.Format(time.RFC3339Nano), p.ID,
	)
	return err
}

func (s *Store) DeleteProject(id string) error {
	_, err := s.db.Exec(`DELETE FROM projects WHERE id = ?`, id)
	return err
}

func (s *Store) AddEvent(e models.Event) error {
	_, err := s.db.Exec(
		`INSERT INTO events (id, project_id, type, message, created_at) VALUES (?, ?, ?, ?, ?)`,
		e.ID, e.ProjectID, e.Type, e.Message, e.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) ListEvents(projectID string) ([]models.Event, error) {
	rows, err := s.db.Query(
		`SELECT id, project_id, type, message, created_at FROM events WHERE project_id = ? ORDER BY created_at DESC LIMIT 100`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Event
	for rows.Next() {
		var e models.Event
		var created string
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.Type, &e.Message, &created); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, err
		}
		e.CreatedAt = t
		out = append(out, e)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProject(r rowScanner) (models.Project, error) {
	var p models.Project
	var stage, created, updated string
	err := r.Scan(
		&p.ID, &p.Title, &p.Requirement, &p.RepoPath, &p.RepoURL, &p.StartingRef, &p.DeployScript, &p.ProdDeployScript,
		&stage, &p.PRDMarkdown, &p.TechMarkdown, &p.CodeSummary, &p.DeployLog, &p.VerifyNotes,
		&p.AgentID, &p.AgentURL, &p.RunID, &p.RunStatus, &p.GitBranch, &p.PrURL, &p.BranchURL,
		&p.LastError, &created, &updated,
	)
	if err != nil {
		return p, err
	}
	p.Stage = models.Stage(stage)
	p.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return p, fmt.Errorf("created_at: %w", err)
	}
	p.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return p, fmt.Errorf("updated_at: %w", err)
	}
	return p, nil
}
