package store

import (
	"database/sql"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

const channelSelect = `SELECT id, url, channel_id, name, thumbnail, description, auto_download,
	check_interval_minutes, profile_id, destination, ignore_shorts, min_duration_seconds, max_duration_seconds,
	subtitles_mode, subtitle_languages, notify, last_checked_at, next_check_at, last_check_status, last_check_error,
	created_at, updated_at FROM channels`

func scanChannel(row rowScanner, _ bool) (*model.Channel, error) {
	c := &model.Channel{}
	var autoDownload, ignoreShorts, notify int
	if err := row.Scan(&c.ID, &c.URL, &c.ChannelID, &c.Name, &c.Thumbnail, &c.Description, &autoDownload,
		&c.CheckIntervalMinutes, &c.ProfileID, &c.Destination, &ignoreShorts, &c.MinDurationSeconds,
		&c.MaxDurationSeconds, &c.SubtitlesMode, &c.SubtitleLanguages, &notify, &c.LastCheckedAt, &c.NextCheckAt,
		&c.LastCheckStatus, &c.LastCheckError, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.AutoDownload = autoDownload != 0
	c.IgnoreShorts = ignoreShorts != 0
	c.Notify = notify != 0
	return c, nil
}

func (s *Store) ListChannels() ([]model.Channel, error) {
	rows, err := s.db.Query(channelSelect + ` ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	var out []model.Channel
	for rows.Next() {
		c, err := scanChannel(rows, false)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *c)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		vids, err := s.ListChannelVideos(out[i].ID, 3)
		if err != nil {
			return nil, err
		}
		out[i].Videos = vids
	}
	if out == nil {
		out = []model.Channel{}
	}
	return out, nil
}

func (s *Store) GetChannel(id string) (*model.Channel, error) {
	c, err := scanChannel(s.db.QueryRow(channelSelect+` WHERE id = ?`, id), false)
	if err != nil {
		return nil, err
	}
	vids, err := s.ListChannelVideos(id, 200)
	if err != nil {
		return nil, err
	}
	c.Videos = vids
	runs, err := s.ListSyncRuns("channel", id, 20)
	if err != nil {
		return nil, err
	}
	c.SyncRuns = runs
	return c, nil
}

func validateChannelDefaults(c *model.Channel) {
	if c.CheckIntervalMinutes <= 0 {
		c.CheckIntervalMinutes = 360
	}
	if c.SubtitlesMode == "" {
		c.SubtitlesMode = "profile"
	}
}

func (s *Store) CreateChannel(c model.Channel, videos []model.ChannelVideo) (*model.Channel, error) {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	validateChannelDefaults(&c)
	ts := now()
	c.CreatedAt, c.UpdatedAt = ts, ts
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO channels (id, url, channel_id, name, thumbnail, description, auto_download,
		check_interval_minutes, profile_id, destination, ignore_shorts, min_duration_seconds, max_duration_seconds,
		subtitles_mode, subtitle_languages, notify, last_checked_at, next_check_at, last_check_status, last_check_error,
		created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.URL, c.ChannelID, c.Name, c.Thumbnail, c.Description, boolInt(c.AutoDownload), c.CheckIntervalMinutes,
		c.ProfileID, c.Destination, boolInt(c.IgnoreShorts), c.MinDurationSeconds, c.MaxDurationSeconds,
		c.SubtitlesMode, c.SubtitleLanguages, boolInt(c.Notify), c.LastCheckedAt, c.NextCheckAt, c.LastCheckStatus,
		c.LastCheckError, ts, ts)
	if err != nil {
		return nil, err
	}
	for i := range videos {
		v := videos[i]
		if v.ID == "" {
			v.ID = uuid.NewString()
		}
		if v.VideoID == "" {
			v.VideoID = v.URL
		}
		if v.Position == 0 {
			v.Position = i + 1
		}
		firstSeen := v.FirstSeenAt
		if firstSeen == "" {
			firstSeen = ts
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO channel_videos (id, channel_id, video_id, url, title, thumbnail,
			duration, upload_date, position, downloaded, job_id, first_seen_at, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.ID, c.ID, v.VideoID, v.URL, v.Title, v.Thumbnail, v.Duration,
			v.UploadDate, v.Position, boolInt(v.Downloaded), v.JobID, firstSeen, firstSeen, firstSeen)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetChannel(c.ID)
}

func (s *Store) UpdateChannel(c model.Channel) (*model.Channel, error) {
	validateChannelDefaults(&c)
	ts := now()
	res, err := s.db.Exec(`UPDATE channels SET url=?, channel_id=?, name=?, thumbnail=?, description=?, auto_download=?,
		check_interval_minutes=?, profile_id=?, destination=?, ignore_shorts=?, min_duration_seconds=?, max_duration_seconds=?,
		subtitles_mode=?, subtitle_languages=?, notify=?, next_check_at=?, updated_at=? WHERE id=?`,
		c.URL, c.ChannelID, c.Name, c.Thumbnail, c.Description, boolInt(c.AutoDownload), c.CheckIntervalMinutes,
		c.ProfileID, c.Destination, boolInt(c.IgnoreShorts), c.MinDurationSeconds, c.MaxDurationSeconds,
		c.SubtitlesMode, c.SubtitleLanguages, boolInt(c.Notify), c.NextCheckAt, ts, c.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return s.GetChannel(c.ID)
}

func (s *Store) UpdateChannelCheckState(id, lastCheckedAt, nextCheckAt, status, errMsg string) error {
	_, err := s.db.Exec(`UPDATE channels SET last_checked_at=?, next_check_at=?, last_check_status=?, last_check_error=?,
		updated_at=? WHERE id=?`, lastCheckedAt, nextCheckAt, status, errMsg, now(), id)
	return err
}

// UpdateChannelMeta refreshes metadata discovered during a check without
// touching user configuration or check state.
func (s *Store) UpdateChannelMeta(id, channelID, name, thumbnail, description string) error {
	_, err := s.db.Exec(`UPDATE channels SET channel_id=?, name=?, thumbnail=?, description=?, updated_at=? WHERE id=?`,
		channelID, name, thumbnail, description, now(), id)
	return err
}

func (s *Store) DeleteChannel(id string) error {
	res, err := s.db.Exec(`DELETE FROM channels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListDueChannels(nowStr string) ([]model.Channel, error) {
	rows, err := s.db.Query(channelSelect+` WHERE next_check_at = '' OR next_check_at <= ? ORDER BY next_check_at ASC`, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Channel{}
	for rows.Next() {
		c, err := scanChannel(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

const channelVideoSelect = `SELECT id, channel_id, video_id, url, title, thumbnail, duration, upload_date, position,
	downloaded, job_id, first_seen_at, created_at, updated_at FROM channel_videos`

func scanChannelVideo(row rowScanner) (*model.ChannelVideo, error) {
	v := &model.ChannelVideo{}
	var downloaded int
	if err := row.Scan(&v.ID, &v.ChannelID, &v.VideoID, &v.URL, &v.Title, &v.Thumbnail, &v.Duration,
		&v.UploadDate, &v.Position, &downloaded, &v.JobID, &v.FirstSeenAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return nil, err
	}
	v.Downloaded = downloaded != 0
	return v, nil
}

func (s *Store) ListChannelVideos(channelID string, limit int) ([]model.ChannelVideo, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(channelVideoSelect+` WHERE channel_id = ? ORDER BY position ASC, first_seen_at DESC LIMIT ?`, channelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ChannelVideo{}
	for rows.Next() {
		v, err := scanChannelVideo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (s *Store) GetChannelVideo(id string) (*model.ChannelVideo, error) {
	return scanChannelVideo(s.db.QueryRow(channelVideoSelect+` WHERE id = ?`, id))
}

// UpsertChannelVideos adds newly seen uploads and refreshes known ones without
// losing their downloaded/job state. It returns the newly inserted rows.
func (s *Store) UpsertChannelVideos(channelID string, videos []model.ChannelVideo) ([]model.ChannelVideo, error) {
	existingList, err := s.ListChannelVideos(channelID, 2000)
	if err != nil {
		return nil, err
	}
	existing := map[string]model.ChannelVideo{}
	for _, v := range existingList {
		existing[v.VideoID] = v
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ts := now()
	inserted := []model.ChannelVideo{}
	for i, v := range videos {
		if v.VideoID == "" {
			v.VideoID = v.URL
		}
		if v.VideoID == "" {
			continue
		}
		if old, ok := existing[v.VideoID]; ok {
			pos := v.Position
			if pos == 0 {
				pos = old.Position
			}
			if _, err := tx.Exec(`UPDATE channel_videos SET url=?, title=?, thumbnail=?, duration=?, upload_date=?, position=?,
				updated_at=? WHERE id=?`, v.URL, v.Title, v.Thumbnail, v.Duration, v.UploadDate, pos, ts, old.ID); err != nil {
				return nil, err
			}
			continue
		}
		if v.ID == "" {
			v.ID = uuid.NewString()
		}
		if v.Position == 0 {
			v.Position = i + 1
		}
		firstSeen := v.FirstSeenAt
		if firstSeen == "" {
			firstSeen = ts
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO channel_videos (id, channel_id, video_id, url, title, thumbnail,
			duration, upload_date, position, downloaded, job_id, first_seen_at, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.ID, channelID, v.VideoID, v.URL, v.Title, v.Thumbnail,
			v.Duration, v.UploadDate, v.Position, boolInt(v.Downloaded), v.JobID, firstSeen, ts, ts)
		if err != nil {
			return nil, err
		}
		v.ChannelID = channelID
		v.FirstSeenAt = firstSeen
		v.CreatedAt, v.UpdatedAt = ts, ts
		inserted = append(inserted, v)
		existing[v.VideoID] = v
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return inserted, nil
}

func (s *Store) SetChannelVideoJob(videoID, jobID string) error {
	_, err := s.db.Exec(`UPDATE channel_videos SET job_id=?, updated_at=? WHERE id=?`, jobID, now(), videoID)
	return err
}

func (s *Store) SetChannelVideoDownloaded(videoID string, downloaded bool) error {
	_, err := s.db.Exec(`UPDATE channel_videos SET downloaded=?, updated_at=? WHERE id=?`, boolInt(downloaded), now(), videoID)
	return err
}
