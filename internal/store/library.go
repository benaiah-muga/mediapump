package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

const librarySelect = `SELECT id, job_id, kind, source_file_id, project_id, path, root, title, description, channel, channel_id,
	platform, duration, width, height, fps, video_codec, audio_codec, container, format_label, size, fingerprint, subtitle_files,
	category, tags, playlist_id, playlist_title, source_url, video_id, upload_date, favorite, missing, watched,
	watch_position, downloaded_at, created_at, updated_at FROM library_files`

type LibraryFilter struct {
	Query        string
	Channel      string
	Category     string
	Kind         string
	Tag          string
	PlaylistID   string
	CollectionID string
	View         string
	Sort         string
	Order        string
	Limit        int
	Offset       int
}

type LibraryFacets struct {
	Channels   []string `json:"channels"`
	Categories []string `json:"categories"`
	Tags       []string `json:"tags"`
}

type UsageSlice struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Count int    `json:"count"`
}

type StorageBreakdown struct {
	TotalBytes int64        `json:"totalBytes"`
	FileCount  int          `json:"fileCount"`
	ByCategory []UsageSlice `json:"byCategory"`
	ByFormat   []UsageSlice `json:"byFormat"`
	ByChannel  []UsageSlice `json:"byChannel"`
}

func scanLibrary(row rowScanner) (*model.LibraryFile, error) {
	f := &model.LibraryFile{}
	var subtitles, tags string
	var favorite, missing, watched int
	if err := row.Scan(&f.ID, &f.JobID, &f.Kind, &f.SourceFileID, &f.ProjectID, &f.Path, &f.Root, &f.Title, &f.Description, &f.Channel, &f.ChannelID,
		&f.Platform, &f.Duration, &f.Width, &f.Height, &f.FPS, &f.VideoCodec, &f.AudioCodec, &f.Container,
		&f.FormatLabel, &f.Size, &f.Fingerprint, &subtitles, &f.Category, &tags, &f.PlaylistID, &f.PlaylistTitle,
		&f.SourceURL, &f.VideoID, &f.UploadDate, &favorite, &missing, &watched, &f.WatchPosition, &f.DownloadedAt,
		&f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	f.Favorite, f.Missing, f.Watched = favorite != 0, missing != 0, watched != 0
	f.SubtitleFiles = []model.SubtitleFile{}
	if subtitles != "" && subtitles != "null" {
		if err := json.Unmarshal([]byte(subtitles), &f.SubtitleFiles); err != nil {
			return nil, err
		}
	}
	f.Tags = []string{}
	if tags != "" && tags != "null" {
		if err := json.Unmarshal([]byte(tags), &f.Tags); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (s *Store) annotateLibrary(files []*model.LibraryFile) error {
	if len(files) == 0 {
		return nil
	}
	dupRows, err := s.db.Query(`SELECT fingerprint, COUNT(*) FROM library_files WHERE fingerprint != '' GROUP BY fingerprint`)
	if err != nil {
		return err
	}
	dupCounts := map[string]int{}
	for dupRows.Next() {
		var fp string
		var n int
		if err := dupRows.Scan(&fp, &n); err != nil {
			dupRows.Close()
			return err
		}
		dupCounts[fp] = n
	}
	dupRows.Close()
	if err := dupRows.Err(); err != nil {
		return err
	}
	colls := map[string][]string{}
	collRows, err := s.db.Query(`SELECT cf.file_id, c.name FROM collection_files cf JOIN collections c ON c.id = cf.collection_id ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	for collRows.Next() {
		var fileID, name string
		if err := collRows.Scan(&fileID, &name); err != nil {
			collRows.Close()
			return err
		}
		colls[fileID] = append(colls[fileID], name)
	}
	collRows.Close()
	if err := collRows.Err(); err != nil {
		return err
	}
	for _, f := range files {
		if f.Kind == "" {
			f.Kind = inferLibraryKind(f)
		}
		if f.Fingerprint != "" {
			f.DuplicateCount = dupCounts[f.Fingerprint]
		}
		f.Collections = colls[f.ID]
		if f.Collections == nil {
			f.Collections = []string{}
		}
	}
	return nil
}

func (s *Store) buildLibraryWhere(f LibraryFilter) (string, []any) {
	var where []string
	var args []any
	if q := strings.TrimSpace(f.Query); q != "" {
		pattern := "%" + escapeLike(q) + "%"
		where = append(where, `(title LIKE ? ESCAPE '\' OR description LIKE ? ESCAPE '\' OR channel LIKE ? ESCAPE '\' OR category LIKE ? ESCAPE '\' OR tags LIKE ? ESCAPE '\' OR playlist_title LIKE ? ESCAPE '\' OR path LIKE ? ESCAPE '\')`)
		for i := 0; i < 7; i++ {
			args = append(args, pattern)
		}
	}
	if v := strings.TrimSpace(f.Channel); v != "" {
		where = append(where, "channel = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Category); v != "" {
		where = append(where, "category = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Kind); v != "" {
		where = append(where, "kind = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Tag); v != "" {
		where = append(where, "EXISTS (SELECT 1 FROM json_each(library_files.tags) WHERE value = ?)")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.PlaylistID); v != "" {
		where = append(where, "playlist_id = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.CollectionID); v != "" {
		where = append(where, "EXISTS (SELECT 1 FROM collection_files cf WHERE cf.file_id = library_files.id AND cf.collection_id = ?)")
		args = append(args, v)
	}
	switch strings.ToLower(f.View) {
	case "favorites":
		where = append(where, "favorite = 1")
	case "recent":
		threshold := time.Now().AddDate(0, 0, -30).UTC().Format(time.RFC3339)
		where = append(where, "downloaded_at >= ?")
		args = append(args, threshold)
	case "continue":
		where = append(where, "watch_position > 0 AND watched = 0 AND missing = 0")
	case "watched":
		where = append(where, "watched = 1")
	case "missing":
		where = append(where, "missing = 1")
	case "duplicates":
		where = append(where, "fingerprint != '' AND fingerprint IN (SELECT fingerprint FROM library_files WHERE fingerprint != '' GROUP BY fingerprint HAVING COUNT(*) > 1)")
	case "available":
		where = append(where, "missing = 0")
	}
	if len(where) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

func (s *Store) ListLibrary(f LibraryFilter) ([]model.LibraryFile, int, error) {
	where, args := s.buildLibraryWhere(f)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM library_files`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	orderCol := "downloaded_at"
	switch strings.ToLower(f.Sort) {
	case "", "downloaded_at", "recent":
		orderCol = "downloaded_at"
	case "title":
		orderCol = "title COLLATE NOCASE"
	case "size":
		orderCol = "size"
	case "duration":
		orderCol = "duration"
	case "channel":
		orderCol = "channel COLLATE NOCASE"
	case "created_at":
		orderCol = "created_at"
	case "updated_at":
		orderCol = "updated_at"
	}
	dir := "DESC"
	if strings.EqualFold(f.Order, "asc") {
		dir = "ASC"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	query := librarySelect + where + ` ORDER BY ` + orderCol + ` ` + dir + `, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, maxIntStore(f.Offset, 0))
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.LibraryFile
	ptrs := []*model.LibraryFile{}
	for rows.Next() {
		f, err := scanLibrary(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	ptrs = make([]*model.LibraryFile, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	if err := s.annotateLibrary(ptrs); err != nil {
		return nil, 0, err
	}
	if out == nil {
		out = []model.LibraryFile{}
	}
	return out, total, nil
}

func (s *Store) GetLibraryFile(id string) (*model.LibraryFile, error) {
	f, err := scanLibrary(s.db.QueryRow(librarySelect+` WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	if err := s.annotateLibrary([]*model.LibraryFile{f}); err != nil {
		return nil, err
	}
	return f, nil
}

func (s *Store) FindLibraryFileByPath(path string) (*model.LibraryFile, error) {
	return scanLibrary(s.db.QueryRow(librarySelect+` WHERE path = ?`, path))
}

func (s *Store) ListAllLibraryFiles() ([]model.LibraryFile, error) {
	rows, err := s.db.Query(librarySelect + ` ORDER BY path ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.LibraryFile{}
	for rows.Next() {
		f, err := scanLibrary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

func (s *Store) CreateLibraryFile(f model.LibraryFile) (*model.LibraryFile, error) {
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	if f.Root == "" {
		f.Root = ""
	}
	if f.Platform == "" {
		f.Platform = "YouTube"
	}
	if f.Title == "" {
		f.Title = "Untitled"
	}
	ts := now()
	if f.DownloadedAt == "" {
		f.DownloadedAt = ts
	}
	f.CreatedAt, f.UpdatedAt = ts, ts
	if f.Tags == nil {
		f.Tags = []string{}
	}
	if f.SubtitleFiles == nil {
		f.SubtitleFiles = []model.SubtitleFile{}
	}
	subs, _ := json.Marshal(f.SubtitleFiles)
	tags, _ := json.Marshal(f.Tags)
	_, err := s.db.Exec(`INSERT INTO library_files (id, job_id, kind, source_file_id, project_id, path, root, title, description, channel, channel_id,
		platform, duration, width, height, fps, video_codec, audio_codec, container, format_label, size, fingerprint,
		subtitle_files, category, tags, playlist_id, playlist_title, source_url, video_id, upload_date, favorite, missing,
		watched, watch_position, downloaded_at, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.ID, f.JobID, f.Kind, f.SourceFileID, f.ProjectID, f.Path, f.Root, f.Title, f.Description, f.Channel, f.ChannelID, f.Platform, f.Duration,
		f.Width, f.Height, f.FPS, f.VideoCodec, f.AudioCodec, f.Container, f.FormatLabel, f.Size, f.Fingerprint,
		string(subs), f.Category, string(tags), f.PlaylistID, f.PlaylistTitle, f.SourceURL, f.VideoID, f.UploadDate,
		boolInt(f.Favorite), boolInt(f.Missing), boolInt(f.Watched), f.WatchPosition, f.DownloadedAt, f.CreatedAt, f.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return s.GetLibraryFile(f.ID)
}

func (s *Store) UpdateLibraryFileMetadata(id, title, description, category string, tags []string, favorite bool) (*model.LibraryFile, error) {
	if tags == nil {
		tags = []string{}
	}
	rawTags, _ := json.Marshal(tags)
	_, err := s.db.Exec(`UPDATE library_files SET title=?, description=?, category=?, tags=?, favorite=?, updated_at=? WHERE id=?`,
		title, description, category, string(rawTags), boolInt(favorite), now(), id)
	if err != nil {
		return nil, err
	}
	f, err := s.GetLibraryFile(id)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (s *Store) UpdateLibraryFileWatch(id string, position float64, watched bool) error {
	_, err := s.db.Exec(`UPDATE library_files SET watch_position=?, watched=?, updated_at=? WHERE id=?`,
		position, boolInt(watched), now(), id)
	return err
}

func (s *Store) UpdateLibraryFileLocation(id, path, root string, size int64, fingerprint string, missing bool) error {
	_, err := s.db.Exec(`UPDATE library_files SET path=?, root=?, size=?, fingerprint=?, missing=?, updated_at=? WHERE id=?`,
		path, root, size, fingerprint, boolInt(missing), now(), id)
	return err
}

func (s *Store) UpdateLibraryFileSubtitles(id string, subs []model.SubtitleFile) error {
	if subs == nil {
		subs = []model.SubtitleFile{}
	}
	raw, _ := json.Marshal(subs)
	_, err := s.db.Exec(`UPDATE library_files SET subtitle_files=?, updated_at=? WHERE id=?`, string(raw), now(), id)
	return err
}

func (s *Store) UpdateLibraryFileProbe(id string, f model.LibraryFile) error {
	_, err := s.db.Exec(`UPDATE library_files SET title=CASE WHEN title='' THEN ? ELSE title END, duration=?, width=?, height=?,
		fps=?, video_codec=?, audio_codec=?, container=?, format_label=?, size=?, fingerprint=?, updated_at=? WHERE id=?`,
		f.Title, f.Duration, f.Width, f.Height, f.FPS, f.VideoCodec, f.AudioCodec, f.Container, f.FormatLabel,
		f.Size, f.Fingerprint, now(), id)
	return err
}

func (s *Store) SetLibraryMissing(id string, missing bool) error {
	_, err := s.db.Exec(`UPDATE library_files SET missing=?, updated_at=? WHERE id=?`, boolInt(missing), now(), id)
	return err
}

func (s *Store) DeleteLibraryFile(id string) error {
	res, err := s.db.Exec(`DELETE FROM library_files WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeleteLibraryFiles(ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	res, err := s.db.Exec(`DELETE FROM library_files WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) LibraryFacets() (LibraryFacets, error) {
	out := LibraryFacets{Channels: []string{}, Categories: []string{}, Tags: []string{}}
	queries := []struct {
		query string
		dest  *[]string
	}{
		{`SELECT DISTINCT channel FROM library_files WHERE channel != '' ORDER BY channel COLLATE NOCASE`, &out.Channels},
		{`SELECT DISTINCT category FROM library_files WHERE category != '' ORDER BY category COLLATE NOCASE`, &out.Categories},
		{`SELECT DISTINCT json_each.value FROM library_files, json_each(library_files.tags) WHERE json_each.value != '' ORDER BY json_each.value COLLATE NOCASE`, &out.Tags},
	}
	for _, item := range queries {
		rows, err := s.db.Query(item.query)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return out, err
			}
			*item.dest = append(*item.dest, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}

// StorageBreakdown aggregates library usage by category, container, and channel.
func (s *Store) StorageBreakdown() (StorageBreakdown, error) {
	b := StorageBreakdown{ByCategory: []UsageSlice{}, ByFormat: []UsageSlice{}, ByChannel: []UsageSlice{}}
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(size),0), COUNT(*) FROM library_files WHERE missing = 0`).Scan(&b.TotalBytes, &b.FileCount); err != nil {
		return b, err
	}
	queries := []struct {
		query string
		dest  *[]UsageSlice
	}{
		{`SELECT COALESCE(NULLIF(category,''),'Uncategorized') AS name, SUM(size), COUNT(*) FROM library_files WHERE missing = 0 GROUP BY name ORDER BY SUM(size) DESC LIMIT 12`, &b.ByCategory},
		{`SELECT COALESCE(NULLIF(container,''),'Unknown') AS name, SUM(size), COUNT(*) FROM library_files WHERE missing = 0 GROUP BY name ORDER BY SUM(size) DESC LIMIT 12`, &b.ByFormat},
		{`SELECT COALESCE(NULLIF(channel,''),'Unknown creator') AS name, SUM(size), COUNT(*) FROM library_files WHERE missing = 0 GROUP BY name ORDER BY SUM(size) DESC LIMIT 8`, &b.ByChannel},
	}
	for _, item := range queries {
		rows, err := s.db.Query(item.query)
		if err != nil {
			return b, err
		}
		for rows.Next() {
			var u UsageSlice
			if err := rows.Scan(&u.Name, &u.Bytes, &u.Count); err != nil {
				rows.Close()
				return b, err
			}
			*item.dest = append(*item.dest, u)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return b, err
		}
	}
	return b, nil
}

const collectionSelect = `SELECT c.id, c.name, c.description, (SELECT COUNT(*) FROM collection_files cf WHERE cf.collection_id = c.id),
	c.created_at, c.updated_at FROM collections c`

func scanCollection(row rowScanner) (*model.Collection, error) {
	c := &model.Collection{}
	if err := row.Scan(&c.ID, &c.Name, &c.Description, &c.FileCount, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) ListCollections() ([]model.Collection, error) {
	rows, err := s.db.Query(collectionSelect + ` ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Collection{}
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) GetCollection(id string) (*model.Collection, error) {
	return scanCollection(s.db.QueryRow(collectionSelect+` WHERE c.id = ?`, id))
}

func (s *Store) CreateCollection(name, description string) (*model.Collection, error) {
	id := uuid.NewString()
	ts := now()
	_, err := s.db.Exec(`INSERT INTO collections (id, name, description, created_at, updated_at) VALUES (?,?,?,?,?)`, id, name, description, ts, ts)
	if err != nil {
		return nil, err
	}
	return s.GetCollection(id)
}

func (s *Store) UpdateCollection(id, name, description string) (*model.Collection, error) {
	res, err := s.db.Exec(`UPDATE collections SET name=?, description=?, updated_at=? WHERE id=?`, name, description, now(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return s.GetCollection(id)
}

func (s *Store) DeleteCollection(id string) error {
	res, err := s.db.Exec(`DELETE FROM collections WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SetFileCollections replaces the collections assigned to one library file.
func (s *Store) SetFileCollections(fileID string, collectionIDs []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM library_files WHERE id = ?`, fileID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return sql.ErrNoRows
	}
	if _, err := tx.Exec(`DELETE FROM collection_files WHERE file_id = ?`, fileID); err != nil {
		return err
	}
	ts := now()
	seen := map[string]bool{}
	for _, cid := range collectionIDs {
		if cid == "" || seen[cid] {
			continue
		}
		seen[cid] = true
		_, err := tx.Exec(`INSERT OR IGNORE INTO collection_files (collection_id, file_id, added_at)
			SELECT id, ?, ? FROM collections WHERE id = ?`, fileID, ts, cid)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) AddFilesToCollection(collectionID string, fileIDs []string) (int64, error) {
	if len(fileIDs) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM collections WHERE id = ?`, collectionID).Scan(&exists); err != nil {
		return 0, err
	}
	if exists == 0 {
		return 0, sql.ErrNoRows
	}
	ts := now()
	var added int64
	for _, fid := range fileIDs {
		res, err := tx.Exec(`INSERT OR IGNORE INTO collection_files (collection_id, file_id, added_at)
			SELECT id, ?, ? FROM library_files WHERE id = ?`, fid, ts, collectionID)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		added += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return added, nil
}

func (s *Store) RemoveFilesFromCollection(collectionID string, fileIDs []string) (int64, error) {
	if len(fileIDs) == 0 {
		return 0, nil
	}
	args := []any{collectionID}
	for _, id := range fileIDs {
		args = append(args, id)
	}
	res, err := s.db.Exec(`DELETE FROM collection_files WHERE collection_id = ? AND file_id IN (`+placeholders(len(fileIDs))+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteJobIfOrphan is a helper used when a file is removed.
var ErrLibraryFileNotFound = errors.New("library file not found")

func inferLibraryKind(f *model.LibraryFile) string {
	if f == nil {
		return ""
	}
	container := strings.ToLower(strings.TrimSpace(f.Container))
	switch container {
	case "jpg", "jpeg", "png", "webp", "avif", "bmp", "tiff", "tif", "gif", "heic", "heif", "ico", "svg":
		return "image"
	case "mp3", "m4a", "opus", "flac", "wav", "ogg", "aac", "wma", "aiff":
		if f.Width == 0 && f.Height == 0 {
			return "audio"
		}
	}
	if f.Width > 0 || f.Height > 0 {
		return "video"
	}
	return "audio"
}
