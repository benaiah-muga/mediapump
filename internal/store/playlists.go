package store

import (
	"database/sql"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

const playlistSelect = `SELECT id, url, title, uploader, thumbnail, description, item_count, auto_sync,
	sync_interval_minutes, auto_download_new, profile_id, last_synced_at, next_sync_at, last_sync_status,
	last_sync_error, created_at, updated_at FROM playlists`

func scanPlaylist(row rowScanner, _ bool) (*model.Playlist, error) {
	p := &model.Playlist{}
	var autoSync, autoDownload int
	if err := row.Scan(&p.ID, &p.URL, &p.Title, &p.Uploader, &p.Thumbnail, &p.Description, &p.ItemCount,
		&autoSync, &p.SyncIntervalMinutes, &autoDownload, &p.ProfileID, &p.LastSyncedAt, &p.NextSyncAt,
		&p.LastSyncStatus, &p.LastSyncError, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.AutoSync = autoSync != 0
	p.AutoDownloadNew = autoDownload != 0
	return p, nil
}

func (s *Store) ListPlaylists() ([]model.Playlist, error) {
	rows, err := s.db.Query(playlistSelect + ` ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Playlist{}
	for rows.Next() {
		p, err := scanPlaylist(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetPlaylist(id string) (*model.Playlist, error) {
	p, err := scanPlaylist(s.db.QueryRow(playlistSelect+` WHERE id = ?`, id), false)
	if err != nil {
		return nil, err
	}
	items, err := s.ListPlaylistItems(id)
	if err != nil {
		return nil, err
	}
	p.Items = items
	runs, err := s.ListSyncRuns("playlist", id, 20)
	if err != nil {
		return nil, err
	}
	p.SyncRuns = runs
	return p, nil
}

func (s *Store) CreatePlaylist(p model.Playlist, items []model.PlaylistItem) (*model.Playlist, error) {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	ts := now()
	p.CreatedAt, p.UpdatedAt = ts, ts
	if p.ItemCount == 0 {
		p.ItemCount = len(items)
	}
	if p.SyncIntervalMinutes <= 0 {
		p.SyncIntervalMinutes = 360
	}
	autoSync, autoDownload := 0, 0
	if p.AutoSync {
		autoSync = 1
	}
	if p.AutoDownloadNew {
		autoDownload = 1
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO playlists (id, url, title, uploader, thumbnail, description, item_count, auto_sync,
		sync_interval_minutes, auto_download_new, profile_id, last_synced_at, next_sync_at, last_sync_status,
		last_sync_error, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.URL, p.Title, p.Uploader, p.Thumbnail, p.Description, p.ItemCount, autoSync, p.SyncIntervalMinutes,
		autoDownload, p.ProfileID, p.LastSyncedAt, p.NextSyncAt, p.LastSyncStatus, p.LastSyncError, ts, ts)
	if err != nil {
		return nil, err
	}
	for i := range items {
		it := &items[i]
		if it.ID == "" {
			it.ID = uuid.NewString()
		}
		if it.Position == 0 {
			it.Position = i + 1
		}
		it.PlaylistID = p.ID
		it.CreatedAt, it.UpdatedAt = ts, ts
		it.Available = true
		if it.VideoID == "" {
			it.VideoID = it.URL
		}
		_, err = tx.Exec(`INSERT OR IGNORE INTO playlist_items (id, playlist_id, video_id, url, title, uploader, thumbnail,
			duration, upload_date, position, downloaded, job_id, available, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, it.ID, p.ID, it.VideoID, it.URL, it.Title, it.Uploader,
			it.Thumbnail, it.Duration, it.UploadDate, it.Position, boolInt(it.Downloaded), it.JobID, 1, ts, ts)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetPlaylist(p.ID)
}

func (s *Store) UpdatePlaylist(p model.Playlist) (*model.Playlist, error) {
	ts := now()
	autoSync, autoDownload := boolInt(p.AutoSync), boolInt(p.AutoDownloadNew)
	res, err := s.db.Exec(`UPDATE playlists SET title=?, uploader=?, thumbnail=?, description=?, item_count=?,
		auto_sync=?, sync_interval_minutes=?, auto_download_new=?, profile_id=?, last_synced_at=?, next_sync_at=?,
		last_sync_status=?, last_sync_error=?, updated_at=? WHERE id=?`,
		p.Title, p.Uploader, p.Thumbnail, p.Description, p.ItemCount, autoSync, p.SyncIntervalMinutes, autoDownload,
		p.ProfileID, p.LastSyncedAt, p.NextSyncAt, p.LastSyncStatus, p.LastSyncError, ts, p.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return s.GetPlaylist(p.ID)
}

func (s *Store) UpdatePlaylistSyncState(id, lastSyncedAt, nextSyncAt, status, errMsg string) error {
	_, err := s.db.Exec(`UPDATE playlists SET last_synced_at=?, next_sync_at=?, last_sync_status=?, last_sync_error=?, updated_at=? WHERE id=?`,
		lastSyncedAt, nextSyncAt, status, errMsg, now(), id)
	return err
}

func (s *Store) DeletePlaylist(id string) error {
	res, err := s.db.Exec(`DELETE FROM playlists WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListDuePlaylists(nowStr string) ([]model.Playlist, error) {
	rows, err := s.db.Query(playlistSelect+` WHERE auto_sync = 1 AND (next_sync_at = '' OR next_sync_at <= ?) ORDER BY next_sync_at ASC`, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Playlist{}
	for rows.Next() {
		p, err := scanPlaylist(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

const playlistItemSelect = `SELECT id, playlist_id, video_id, url, title, uploader, thumbnail, duration, upload_date,
	position, downloaded, job_id, available, created_at, updated_at FROM playlist_items`

func scanPlaylistItem(row rowScanner) (*model.PlaylistItem, error) {
	it := &model.PlaylistItem{}
	var downloaded, available int
	if err := row.Scan(&it.ID, &it.PlaylistID, &it.VideoID, &it.URL, &it.Title, &it.Uploader, &it.Thumbnail,
		&it.Duration, &it.UploadDate, &it.Position, &downloaded, &it.JobID, &available, &it.CreatedAt, &it.UpdatedAt); err != nil {
		return nil, err
	}
	it.Downloaded = downloaded != 0
	it.Available = available != 0
	return it, nil
}

func (s *Store) ListPlaylistItems(playlistID string) ([]model.PlaylistItem, error) {
	rows, err := s.db.Query(playlistItemSelect+` WHERE playlist_id = ? ORDER BY position ASC, created_at ASC`, playlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.PlaylistItem{}
	for rows.Next() {
		it, err := scanPlaylistItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *it)
	}
	return out, rows.Err()
}

func (s *Store) GetPlaylistItem(id string) (*model.PlaylistItem, error) {
	return scanPlaylistItem(s.db.QueryRow(playlistItemSelect+` WHERE id = ?`, id))
}

func (s *Store) InsertPlaylistItems(items []model.PlaylistItem) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now()
	for i := range items {
		it := items[i]
		if it.ID == "" {
			it.ID = uuid.NewString()
		}
		if it.VideoID == "" {
			it.VideoID = it.URL
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO playlist_items (id, playlist_id, video_id, url, title, uploader, thumbnail,
			duration, upload_date, position, downloaded, job_id, available, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, it.ID, it.PlaylistID, it.VideoID, it.URL, it.Title, it.Uploader,
			it.Thumbnail, it.Duration, it.UploadDate, it.Position, boolInt(it.Downloaded), it.JobID, 1, ts, ts)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpdatePlaylistItemsOrder refreshes metadata and positions without touching
// download state.
func (s *Store) UpdatePlaylistItemsOrder(items []model.PlaylistItem) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now()
	for _, it := range items {
		if _, err := tx.Exec(`UPDATE playlist_items SET url=?, title=?, uploader=?, thumbnail=?, duration=?, upload_date=?,
			position=?, available=?, downloaded=CASE WHEN downloaded = 1 THEN 1 ELSE ? END, updated_at=? WHERE id=?`, it.URL, it.Title, it.Uploader, it.Thumbnail,
			it.Duration, it.UploadDate, it.Position, boolInt(it.Available), boolInt(it.Downloaded), ts, it.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeletePlaylistItems(ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	res, err := s.db.Exec(`DELETE FROM playlist_items WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) SetPlaylistItemJob(itemID, jobID string) error {
	_, err := s.db.Exec(`UPDATE playlist_items SET job_id=?, updated_at=? WHERE id=?`, jobID, now(), itemID)
	return err
}

func (s *Store) SetPlaylistItemDownloaded(itemID string, downloaded bool) error {
	_, err := s.db.Exec(`UPDATE playlist_items SET downloaded=?, updated_at=? WHERE id=?`, boolInt(downloaded), now(), itemID)
	return err
}

func (s *Store) SetPlaylistItemCount(id string, count int) error {
	_, err := s.db.Exec(`UPDATE playlists SET item_count=?, updated_at=? WHERE id=?`, count, now(), id)
	return err
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
