package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var cstZone = time.FixedZone("UTC+8", 8*3600)

const (
	shortIDAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	maxRecentCache  = 4096
)

// ShortIDForURL derives a deterministic 10-character lowercase alphanumeric ID
// from a normalized media URL (~51.7 bits of entropy, non-enumerable and deduplicated).
func ShortIDForURL(normalizedURL string) string {
	sum := sha256.Sum256([]byte("mediakit:v1:" + strings.TrimSpace(normalizedURL)))
	v := binary.BigEndian.Uint64(sum[:8])
	var buf [10]byte
	for i := 9; i >= 0; i-- {
		buf[i] = shortIDAlphabet[v%36]
		v /= 36
	}
	return string(buf[:])
}

// MediaRecord represents permanent metadata saved for every successfully parsed URL.
type MediaRecord struct {
	ShortID         string
	NormalizedURL   string
	RawURL          string
	Platform        string
	Title           string
	Author          string
	CoverURL        string
	DurationSeconds int64
	Kind            string
}

// ParseEvent records a single parse attempt for observability and public counters.
type ParseEvent struct {
	Platform      string
	NormalizedURL string
	ResolvedBy    string
	RequestID     string
	TraceID       string
	CacheHit      bool
	Success       bool
	ErrorCode     string
	LatencyMs     int64
	CreatedAt     time.Time
}

// Summary holds aggregate counters exposed via GetStats and /status.
type Summary struct {
	TotalParses int64            `json:"total_parses"`
	TodayParses int64            `json:"today_parses"`
	UniqueItems int64            `json:"unique_items"`
	ByPlatform  map[string]int64 `json:"by_platform,omitempty"`
}

type writeJob struct {
	media *MediaRecord
	event ParseEvent
}

// Store persists permanent media metadata and parse events in embedded SQLite (WAL mode).
// Writes are queued asynchronously so /Parse never blocks on disk I/O.
type Store struct {
	db     *sql.DB
	logger *slog.Logger
	queue  chan writeJob
	done   chan struct{}
	once   sync.Once

	mu     sync.RWMutex
	recent map[string]MediaRecord
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS media_items (
	normalized_url   TEXT PRIMARY KEY,
	short_id         TEXT NOT NULL DEFAULT '',
	raw_url          TEXT NOT NULL DEFAULT '',
	platform         TEXT NOT NULL,
	title            TEXT NOT NULL DEFAULT '',
	author           TEXT NOT NULL DEFAULT '',
	cover_url        TEXT NOT NULL DEFAULT '',
	duration_seconds INTEGER NOT NULL DEFAULT 0,
	kind             TEXT NOT NULL DEFAULT '',
	parse_count      INTEGER NOT NULL DEFAULT 1,
	first_seen_at    INTEGER NOT NULL,
	last_parsed_at   INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_media_items_platform_last ON media_items(platform, last_parsed_at DESC);

CREATE TABLE IF NOT EXISTS parse_events (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	platform       TEXT NOT NULL,
	normalized_url TEXT NOT NULL,
	resolved_by    TEXT NOT NULL DEFAULT '',
	request_id     TEXT NOT NULL DEFAULT '',
	trace_id       TEXT NOT NULL DEFAULT '',
	cache_hit      INTEGER NOT NULL DEFAULT 0,
	success        INTEGER NOT NULL DEFAULT 0,
	error_code     TEXT NOT NULL DEFAULT '',
	latency_ms     INTEGER NOT NULL DEFAULT 0,
	created_at     INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_parse_events_created_at ON parse_events(created_at);
`

// Open initializes a WAL-mode SQLite database at dbPath (supports ":memory:" for tests).
func Open(dbPath string, logger *slog.Logger) (*Store, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if dbPath != ":memory:" {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create db dir: %w", err)
			}
		}
	}

	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", dbPath)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single writer connection eliminates SQLITE_BUSY contention cleanly.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	// Idempotent column migrations for existing production SQLite databases.
	_, _ = db.Exec(`ALTER TABLE parse_events ADD COLUMN request_id TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE parse_events ADD COLUMN trace_id TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_parse_events_trace_id ON parse_events(trace_id)`)
	_, _ = db.Exec(`ALTER TABLE media_items ADD COLUMN short_id TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE media_items ADD COLUMN raw_url TEXT NOT NULL DEFAULT ''`)

	if err := backfillShortIDs(db); err != nil {
		logger.Warn("short_id backfill encountered error", "error", err)
	}
	_, _ = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_media_items_short_id ON media_items(short_id) WHERE short_id != ''`)

	s := &Store{
		db:     db,
		logger: logger,
		queue:  make(chan writeJob, 1024),
		done:   make(chan struct{}),
		recent: make(map[string]MediaRecord, 256),
	}
	go s.runWriter()
	return s, nil
}

func backfillShortIDs(db *sql.DB) error {
	rows, err := db.Query(`SELECT normalized_url FROM media_items WHERE short_id = ''`)
	if err != nil {
		return err
	}
	var urls []string
	for rows.Next() {
		var u string
		if scanErr := rows.Scan(&u); scanErr == nil && u != "" {
			urls = append(urls, u)
		}
	}
	_ = rows.Close()
	for _, u := range urls {
		if _, err := db.Exec(`UPDATE media_items SET short_id = ? WHERE normalized_url = ?`, ShortIDForURL(u), u); err != nil {
			return err
		}
	}
	return nil
}

// RecordParse enqueues a parse event and (on success) permanent metadata upsert without blocking.
func (s *Store) RecordParse(media *MediaRecord, event ParseEvent) {
	if s == nil {
		return
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	var mediaCopy *MediaRecord
	if media != nil && media.NormalizedURL != "" {
		cp := *media
		if cp.ShortID == "" {
			cp.ShortID = ShortIDForURL(cp.NormalizedURL)
		}
		mediaCopy = &cp
		s.rememberRecent(cp)
	}
	select {
	case s.queue <- writeJob{media: mediaCopy, event: event}:
	default:
		s.logger.Warn("sqlite write queue full, dropping parse event", "platform", event.Platform)
	}
}

func (s *Store) rememberRecent(rec MediaRecord) {
	if rec.ShortID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.recent) >= maxRecentCache {
		clear(s.recent)
	}
	s.recent[rec.ShortID] = rec
}

// GetByShortID looks up a previously parsed item by its permanent short_id.
// Checks the synchronous recent map first to eliminate read-after-write races with the async writer.
func (s *Store) GetByShortID(ctx context.Context, shortID string) (*MediaRecord, bool, error) {
	if s == nil {
		return nil, false, nil
	}
	id := strings.ToLower(strings.TrimSpace(shortID))
	if id == "" {
		return nil, false, nil
	}

	s.mu.RLock()
	if rec, ok := s.recent[id]; ok {
		s.mu.RUnlock()
		return &rec, true, nil
	}
	s.mu.RUnlock()

	var rec MediaRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT short_id, normalized_url, raw_url, platform, title, author, cover_url, duration_seconds, kind
		FROM media_items
		WHERE short_id = ?
		LIMIT 1
	`, id).Scan(
		&rec.ShortID,
		&rec.NormalizedURL,
		&rec.RawURL,
		&rec.Platform,
		&rec.Title,
		&rec.Author,
		&rec.CoverURL,
		&rec.DurationSeconds,
		&rec.Kind,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	s.rememberRecent(rec)
	return &rec, true, nil
}

func (s *Store) runWriter() {
	defer close(s.done)
	for job := range s.queue {
		if err := s.applyJob(job); err != nil {
			s.logger.Warn("failed to persist parse record", "error", err)
		}
	}
}

func (s *Store) applyJob(job writeJob) error {
	ts := job.event.CreatedAt.Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if job.media != nil && job.media.NormalizedURL != "" {
		shortID := job.media.ShortID
		if shortID == "" {
			shortID = ShortIDForURL(job.media.NormalizedURL)
		}
		_, err = tx.Exec(`
			INSERT INTO media_items (
				normalized_url, short_id, raw_url, platform, title, author, cover_url, duration_seconds, kind, parse_count, first_seen_at, last_parsed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
			ON CONFLICT(normalized_url) DO UPDATE SET
				short_id = CASE WHEN media_items.short_id != '' THEN media_items.short_id ELSE excluded.short_id END,
				raw_url = CASE WHEN excluded.raw_url != '' THEN excluded.raw_url ELSE media_items.raw_url END,
				title = CASE WHEN excluded.title != '' THEN excluded.title ELSE media_items.title END,
				author = CASE WHEN excluded.author != '' THEN excluded.author ELSE media_items.author END,
				cover_url = CASE WHEN excluded.cover_url != '' THEN excluded.cover_url ELSE media_items.cover_url END,
				duration_seconds = CASE WHEN excluded.duration_seconds > 0 THEN excluded.duration_seconds ELSE media_items.duration_seconds END,
				parse_count = media_items.parse_count + 1,
				last_parsed_at = excluded.last_parsed_at
		`, job.media.NormalizedURL, shortID, job.media.RawURL, job.media.Platform, job.media.Title, job.media.Author, job.media.CoverURL, job.media.DurationSeconds, job.media.Kind, ts, ts)
		if err != nil {
			return err
		}
	}

	cacheHitInt := 0
	if job.event.CacheHit {
		cacheHitInt = 1
	}
	successInt := 0
	if job.event.Success {
		successInt = 1
	}
	_, err = tx.Exec(`
		INSERT INTO parse_events (
			platform, normalized_url, resolved_by, request_id, trace_id, cache_hit, success, error_code, latency_ms, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, job.event.Platform, job.event.NormalizedURL, job.event.ResolvedBy, job.event.RequestID, job.event.TraceID, cacheHitInt, successInt, job.event.ErrorCode, job.event.LatencyMs, ts)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Summary returns aggregate successful parse counters (today computed in UTC+8).
func (s *Store) Summary(ctx context.Context) (Summary, error) {
	if s == nil {
		return Summary{}, nil
	}
	nowCST := time.Now().In(cstZone)
	startOfToday := time.Date(nowCST.Year(), nowCST.Month(), nowCST.Day(), 0, 0, 0, 0, cstZone).Unix()

	var out Summary
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM parse_events WHERE success = 1`).Scan(&out.TotalParses); err != nil {
		return Summary{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM parse_events WHERE success = 1 AND created_at >= ?`, startOfToday).Scan(&out.TodayParses); err != nil {
		return Summary{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_items`).Scan(&out.UniqueItems); err != nil {
		return Summary{}, err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT platform, COUNT(*) FROM parse_events WHERE success = 1 GROUP BY platform`)
	if err == nil {
		defer rows.Close()
		out.ByPlatform = make(map[string]int64)
		for rows.Next() {
			var p string
			var cnt int64
			if scanErr := rows.Scan(&p, &cnt); scanErr == nil {
				out.ByPlatform[p] = cnt
			}
		}
	}
	return out, nil
}

// Close flushes all queued writes and closes the SQLite handle cleanly.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	s.once.Do(func() {
		close(s.queue)
		<-s.done
		closeErr = s.db.Close()
	})
	return closeErr
}
