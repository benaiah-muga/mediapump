package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

const studioProjectSelect = `SELECT id, kind, name, version, document, created_at, updated_at FROM studio_projects`

func scanStudioProject(row rowScanner) (*model.StudioProject, error) {
	p := &model.StudioProject{}
	var document string
	if err := row.Scan(&p.ID, &p.Kind, &p.Name, &p.Version, &document, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Document = json.RawMessage(document)
	return p, nil
}

// CreateStudioProject stores a versioned non-destructive editing document.
func (s *Store) CreateStudioProject(p model.StudioProject) (*model.StudioProject, error) {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.Version <= 0 {
		p.Version = 1
	}
	if len(p.Document) == 0 {
		p.Document = json.RawMessage(`{}`)
	}
	ts := now()
	p.CreatedAt, p.UpdatedAt = ts, ts
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO studio_projects (id, kind, name, version, document, created_at, updated_at) VALUES (?,?,?,?,?,?,?)`,
		p.ID, p.Kind, p.Name, p.Version, string(p.Document), p.CreatedAt, p.UpdatedAt); err != nil {
		tx.Rollback()
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO studio_project_versions (project_id, version, document, created_at) VALUES (?,?,?,?)`,
		p.ID, p.Version, string(p.Document), p.CreatedAt); err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetStudioProject(p.ID)
}

func (s *Store) GetStudioProject(id string) (*model.StudioProject, error) {
	return scanStudioProject(s.db.QueryRow(studioProjectSelect+` WHERE id = ?`, id))
}

func (s *Store) ListStudioProjects(kind string, limit int) ([]model.StudioProject, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := studioProjectSelect
	args := []any{}
	if kind != "" {
		query += ` WHERE kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.StudioProject{}
	for rows.Next() {
		p, err := scanStudioProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// UpdateStudioProject saves a new version and keeps the previous versions.
func (s *Store) UpdateStudioProject(id, name string, document json.RawMessage) (*model.StudioProject, error) {
	if len(document) == 0 {
		document = json.RawMessage(`{}`)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	var version int
	if err := tx.QueryRow(`SELECT version FROM studio_projects WHERE id = ?`, id).Scan(&version); err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	next := version + 1
	ts := now()
	if _, err := tx.Exec(`UPDATE studio_projects SET name = ?, version = ?, document = ?, updated_at = ? WHERE id = ?`,
		name, next, string(document), ts, id); err != nil {
		tx.Rollback()
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO studio_project_versions (project_id, version, document, created_at) VALUES (?,?,?,?)`,
		id, next, string(document), ts); err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetStudioProject(id)
}

func (s *Store) DeleteStudioProject(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM studio_project_versions WHERE project_id = ?`, id); err != nil {
		tx.Rollback()
		return err
	}
	res, err := tx.Exec(`DELETE FROM studio_projects WHERE id = ?`, id)
	if err != nil {
		tx.Rollback()
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		tx.Rollback()
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (s *Store) ListStudioProjectVersions(id string) ([]model.StudioProjectVersion, error) {
	rows, err := s.db.Query(`SELECT project_id, version, document, created_at FROM studio_project_versions WHERE project_id = ? ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.StudioProjectVersion{}
	for rows.Next() {
		v := model.StudioProjectVersion{}
		var document string
		if err := rows.Scan(&v.ProjectID, &v.Version, &document, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.Document = json.RawMessage(document)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) GetStudioProjectVersion(projectID string, version int) (*model.StudioProjectVersion, error) {
	v := &model.StudioProjectVersion{}
	var document string
	err := s.db.QueryRow(`SELECT project_id, version, document, created_at FROM studio_project_versions WHERE project_id = ? AND version = ?`,
		projectID, version).Scan(&v.ProjectID, &v.Version, &document, &v.CreatedAt)
	if err != nil {
		return nil, err
	}
	v.Document = json.RawMessage(document)
	return v, nil
}
