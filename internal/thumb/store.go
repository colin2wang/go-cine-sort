// Package thumb persists scaled-down poster thumbnails in a standalone SQLite
// database, keyed by the source image name (e.g. "p2638827823"). Thumbnails are
// stored as lossy JPEG bytes; generation and scaling live in the same package so
// the management page, the history page and the import/export flows share one
// implementation.
package thumb

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/model"
)

const schema = `
CREATE TABLE IF NOT EXISTS thumbnails (
    id TEXT PRIMARY KEY,
    mime TEXT NOT NULL,
    width INTEGER NOT NULL,
    height INTEGER NOT NULL,
    data BLOB NOT NULL,
    source_url TEXT,
    file_size INTEGER NOT NULL,
    created_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_thumbnails_created ON thumbnails(created_at);
`

// ExportVersion is stamped into every export file so future readers can detect
// incompatible layouts.
const ExportVersion = 1

type Store struct {
	db  *sql.DB
	log *logging.Logger
}

// Open creates (or opens) the thumbnail database at dbPath.
func Open(dbPath string, log *logging.Logger) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("创建缩略图库目录失败: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("打开缩略图 SQLite 失败: %w", err)
	}
	// SQLite is single-writer; one connection keeps writes serialized.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(context.Background(), schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化缩略图表结构失败: %w", err)
	}
	log.Info("thumb", "缩略图数据库已就绪: %s", dbPath)
	return &Store{db: db, log: log}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Get returns the stored thumbnail for id, or sql.ErrNoRows when absent.
func (s *Store) Get(ctx context.Context, id string) (*model.ThumbRecord, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, mime, width, height, data, COALESCE(source_url,''), file_size, COALESCE(created_at,'')
		 FROM thumbnails WHERE id = ?`, id)
	var rec model.ThumbRecord
	if err := row.Scan(&rec.ID, &rec.MIME, &rec.Width, &rec.Height, &rec.Data,
		&rec.SourceURL, &rec.FileSize, &rec.CreatedAt); err != nil {
		return nil, err
	}
	return &rec, nil
}

// Exists reports whether a thumbnail for id is already stored.
func (s *Store) Exists(ctx context.Context, id string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM thumbnails WHERE id = ?`, id).Scan(&n)
	return n > 0, err
}

// Put inserts or replaces one thumbnail row.
func (s *Store) Put(ctx context.Context, rec model.ThumbRecord) error {
	if strings.TrimSpace(rec.ID) == "" {
		return fmt.Errorf("缩略图 id 不能为空")
	}
	if len(rec.Data) == 0 {
		return fmt.Errorf("缩略图数据为空: %s", rec.ID)
	}
	if rec.FileSize == 0 {
		rec.FileSize = int64(len(rec.Data))
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = time.Now().Format(time.RFC3339)
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO thumbnails
        (id, mime, width, height, data, source_url, file_size, created_at)
        VALUES (?,?,?,?,?,?,?,?)`,
		rec.ID, rec.MIME, rec.Width, rec.Height, rec.Data, rec.SourceURL, rec.FileSize, rec.CreatedAt)
	if err != nil {
		return fmt.Errorf("写入缩略图 %s 失败: %w", rec.ID, err)
	}
	return nil
}

// Delete removes one thumbnail; it reports whether a row was actually deleted.
func (s *Store) Delete(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM thumbnails WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// List returns thumbnails matching keyword (empty matches all), newest first.
// The image bytes are excluded unless withData is true — the management grid
// only needs metadata plus a per-item data URL fetch.
func (s *Store) List(ctx context.Context, keyword string, withData bool) ([]model.ThumbRecord, error) {
	cols := `id, mime, width, height, COALESCE(source_url,''), file_size, COALESCE(created_at,'')`
	dataCol := ""
	if withData {
		cols = `id, mime, width, height, data, COALESCE(source_url,''), file_size, COALESCE(created_at,'')`
		dataCol = "data"
	}
	q := fmt.Sprintf(`SELECT %s FROM thumbnails`, cols)
	var args []any
	if strings.TrimSpace(keyword) != "" {
		q += ` WHERE id LIKE ? OR COALESCE(source_url,'') LIKE ?`
		k := "%" + strings.TrimSpace(keyword) + "%"
		args = []any{k, k}
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.ThumbRecord, 0)
	for rows.Next() {
		var rec model.ThumbRecord
		var dest []any
		if withData {
			dest = []any{&rec.ID, &rec.MIME, &rec.Width, &rec.Height, &rec.Data,
				&rec.SourceURL, &rec.FileSize, &rec.CreatedAt}
			_ = dataCol
		} else {
			dest = []any{&rec.ID, &rec.MIME, &rec.Width, &rec.Height,
				&rec.SourceURL, &rec.FileSize, &rec.CreatedAt}
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// Stats reports row count and total stored bytes.
func (s *Store) Stats(ctx context.Context) (model.ThumbStats, error) {
	var st model.ThumbStats
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(file_size),0) FROM thumbnails`).Scan(&st.Total, &st.TotalBytes)
	return st, err
}

// ExportAll returns every thumbnail with base64-encoded bytes for the JSON
// export format.
func (s *Store) ExportAll(ctx context.Context) ([]model.ExportedThumb, error) {
	recs, err := s.List(ctx, "", true)
	if err != nil {
		return nil, err
	}
	out := make([]model.ExportedThumb, 0, len(recs))
	for _, r := range recs {
		out = append(out, model.ExportedThumb{
			ID:        r.ID,
			MIME:      r.MIME,
			Width:     r.Width,
			Height:    r.Height,
			DataB64:   base64.StdEncoding.EncodeToString(r.Data),
			SourceURL: r.SourceURL,
			FileSize:  r.FileSize,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// ImportResult reports an import run after id-based deduplication.
type ImportResult = model.ImportResult

// Import inserts thumbnails that are not stored yet, skipping ids already
// present and duplicates within the file (first occurrence wins).
func (s *Store) Import(ctx context.Context, thumbs []model.ExportedThumb) (model.ImportResult, error) {
	result := model.ImportResult{Total: len(thumbs)}
	seen := make(map[string]struct{}, len(thumbs))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()

	for _, t := range thumbs {
		id := strings.TrimSpace(t.ID)
		if id == "" {
			result.Skipped++
			continue
		}
		if _, dup := seen[id]; dup {
			result.Skipped++
			continue
		}
		seen[id] = struct{}{}

		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM thumbnails WHERE id = ?`, id).Scan(&n); err != nil {
			return result, err
		}
		if n > 0 {
			result.Skipped++
			continue
		}
		data, err := base64.StdEncoding.DecodeString(t.DataB64)
		if err != nil || len(data) == 0 {
			result.Skipped++
			continue
		}
		mime := t.MIME
		if mime == "" {
			mime = "image/jpeg"
		}
		createdAt := t.CreatedAt
		if createdAt == "" {
			createdAt = time.Now().Format(time.RFC3339)
		}
		fileSize := t.FileSize
		if fileSize == 0 {
			fileSize = int64(len(data))
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO thumbnails
            (id, mime, width, height, data, source_url, file_size, created_at)
            VALUES (?,?,?,?,?,?,?,?)`,
			id, mime, t.Width, t.Height, data, t.SourceURL, fileSize, createdAt); err != nil {
			return result, fmt.Errorf("导入缩略图 %s 失败: %w", id, err)
		}
		result.Imported++
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	return result, nil
}
