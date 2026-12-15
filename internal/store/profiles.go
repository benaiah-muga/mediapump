package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

var ErrBuiltinProfile = errors.New("built-in profiles cannot be deleted")

const profileSelect = `SELECT id, name, description, builtin, config, created_at, updated_at FROM profiles`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProfile(row rowScanner) (*model.DownloadProfile, error) {
	p := &model.DownloadProfile{}
	var builtin int
	var raw string
	if err := row.Scan(&p.ID, &p.Name, &p.Description, &builtin, &raw, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Builtin = builtin != 0
	if err := json.Unmarshal([]byte(raw), &p.Config); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Store) ListProfiles() ([]model.DownloadProfile, error) {
	rows, err := s.db.Query(profileSelect + ` ORDER BY builtin DESC, name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.DownloadProfile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetProfile(id string) (*model.DownloadProfile, error) {
	return scanProfile(s.db.QueryRow(profileSelect+` WHERE id = ?`, id))
}

func (s *Store) CreateProfile(p model.DownloadProfile) (*model.DownloadProfile, error) {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	raw, err := json.Marshal(p.Config)
	if err != nil {
		return nil, err
	}
	ts := now()
	p.CreatedAt, p.UpdatedAt = ts, ts
	builtin := 0
	if p.Builtin {
		builtin = 1
	}
	_, err = s.db.Exec(`INSERT INTO profiles (id, name, description, builtin, config, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, p.ID, p.Name, p.Description, builtin, string(raw), p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) UpdateProfile(p model.DownloadProfile) (*model.DownloadProfile, error) {
	raw, err := json.Marshal(p.Config)
	if err != nil {
		return nil, err
	}
	p.UpdatedAt = now()
	res, err := s.db.Exec(`UPDATE profiles SET name = ?, description = ?, config = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.Description, string(raw), p.UpdatedAt, p.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return s.GetProfile(p.ID)
}

func (s *Store) DeleteProfile(id string) error {
	p, err := s.GetProfile(id)
	if err != nil {
		return err
	}
	if p.Builtin {
		return ErrBuiltinProfile
	}
	_, err = s.db.Exec(`DELETE FROM profiles WHERE id = ?`, id)
	return err
}
