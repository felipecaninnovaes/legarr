package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

var _ translation.Store = (*Store)(nil)

// columns, values and scanJob list the fields in the same order.
var columns = []string{
	"id", "path", "status", "reason", "output",
	"source_language", "source_kind", "source_format", "source_file", "source_track",
	"translated_cues", "total_cues",
	"trigger_instance", "trigger_event", "trigger_kind", "trigger_item_id",
	"rescan_status", "rescan_reason",
	"interruptions", "created_at", "finished_at",
}

var (
	//nolint:gosec // built only from the constant column names above
	insertQuery = "INSERT INTO jobs (" + strings.Join(columns, ", ") +
		") VALUES (?" + strings.Repeat(", ?", len(columns)-1) + ")"
	//nolint:gosec // built only from the constant column names above
	updateQuery = "UPDATE jobs SET " + strings.Join(columns, " = ?, ") + " = ? WHERE id = ?"
	selectJobs  = "SELECT " + strings.Join(columns, ", ") + " FROM jobs "

	finishedQuery = selectJobs + "WHERE finished_at IS NOT NULL ORDER BY finished_at DESC, seq DESC LIMIT ? OFFSET ?"
	finishedCount = "SELECT count(*) FROM jobs WHERE finished_at IS NOT NULL"
)

// values are the columns of j. Of the source, only what still matters after
// it was chosen is kept.
func values(j translation.Job) []any {
	var srcLang, srcKind, srcFormat, srcFile, srcTrack any
	if s := j.Source; s != nil {
		srcLang, srcKind, srcFormat, srcFile, srcTrack = s.Language, string(s.Kind), string(s.Format), s.File, s.Track
	}
	var instance, event, kind, itemID any
	if t := j.Trigger; t != nil {
		instance, event, kind, itemID = t.Instance, t.Event, string(t.Kind), t.ItemID
	}
	var rescan, rescanReason any
	if r := j.Rescan; r != nil {
		rescan, rescanReason = string(r.Status), r.Reason
	}
	var finishedAt any
	if !j.FinishedAt.IsZero() {
		finishedAt = j.FinishedAt.UnixNano()
	}
	return []any{
		j.ID, j.Path, string(j.Status), j.Reason, j.Output,
		srcLang, srcKind, srcFormat, srcFile, srcTrack,
		j.TranslatedCues, j.TotalCues,
		instance, event, kind, itemID,
		rescan, rescanReason,
		j.Interruptions, j.CreatedAt.UnixNano(), finishedAt,
	}
}

func scanJob(scan func(...any) error) (translation.Job, error) {
	var (
		j                                    translation.Job
		srcLang, srcKind, srcFormat, srcFile sql.NullString
		instance, event, kind                sql.NullString
		rescan, rescanReason                 sql.NullString
		srcTrack, itemID, finishedAt         sql.NullInt64
		createdAt                            int64
	)
	err := scan(
		&j.ID, &j.Path, &j.Status, &j.Reason, &j.Output,
		&srcLang, &srcKind, &srcFormat, &srcFile, &srcTrack,
		&j.TranslatedCues, &j.TotalCues,
		&instance, &event, &kind, &itemID,
		&rescan, &rescanReason,
		&j.Interruptions, &createdAt, &finishedAt,
	)
	if err != nil {
		return translation.Job{}, err
	}
	if srcKind.Valid {
		j.Source = &translation.Candidate{
			Language: srcLang.String, Kind: translation.Kind(srcKind.String),
			Format: subtitle.Format(srcFormat.String), File: srcFile.String, Track: int(srcTrack.Int64),
		}
	}
	if instance.Valid {
		j.Trigger = &translation.Trigger{
			Instance: instance.String, Event: event.String,
			Kind: translation.TriggerKind(kind.String), ItemID: int(itemID.Int64),
		}
	}
	if rescan.Valid {
		j.Rescan = &translation.Rescan{Status: translation.RescanStatus(rescan.String), Reason: rescanReason.String}
	}
	j.CreatedAt = time.Unix(0, createdAt).UTC()
	if finishedAt.Valid {
		j.FinishedAt = time.Unix(0, finishedAt.Int64).UTC()
	}
	return j, nil
}

func (s *Store) list(ctx context.Context, query string, args ...any) ([]translation.Job, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var jobs []translation.Job
	for rows.Next() {
		j, err := scanJob(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("read job: %w", err)
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	return jobs, nil
}

// Unfinished implements translation.Store.
func (s *Store) Unfinished(ctx context.Context) ([]translation.Job, error) {
	return s.list(ctx, selectJobs+"WHERE finished_at IS NULL ORDER BY seq")
}

// PendingRescans implements translation.Store.
func (s *Store) PendingRescans(ctx context.Context) ([]translation.Job, error) {
	return s.list(ctx, selectJobs+"WHERE finished_at IS NOT NULL AND rescan_status = ? ORDER BY seq", string(translation.RescanPending))
}

// Insert implements translation.Store.
func (s *Store) Insert(ctx context.Context, j translation.Job) error {
	if _, err := s.db.ExecContext(ctx, insertQuery, values(j)...); err != nil {
		return fmt.Errorf("insert job %s: %w", j.ID, err)
	}
	return nil
}

// Update implements translation.Store.
func (s *Store) Update(ctx context.Context, j translation.Job) error {
	if _, err := s.db.ExecContext(ctx, updateQuery, append(values(j), j.ID)...); err != nil {
		return fmt.Errorf("update job %s: %w", j.ID, err)
	}
	return nil
}

// Get implements translation.Store.
func (s *Store) Get(ctx context.Context, id string) (translation.Job, bool, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, selectJobs+"WHERE id = ?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return translation.Job{}, false, nil
	}
	if err != nil {
		return translation.Job{}, false, fmt.Errorf("read job: %w", err)
	}
	return j, true, nil
}

// Finished implements translation.Store.
func (s *Store) Finished(ctx context.Context, limit, offset int) ([]translation.Job, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, finishedCount).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count jobs: %w", err)
	}
	jobs, err := s.list(ctx, finishedQuery, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return jobs, total, nil
}

// DeleteFinished implements translation.Store.
func (s *Store) DeleteFinished(ctx context.Context, id string) (bool, error) {
	n, err := s.delete(ctx, "DELETE FROM jobs WHERE finished_at IS NOT NULL AND id = ?", id)
	return n > 0, err
}

// DeleteAllFinished implements translation.Store.
func (s *Store) DeleteAllFinished(ctx context.Context) (int, error) {
	return s.delete(ctx, "DELETE FROM jobs WHERE finished_at IS NOT NULL")
}

func (s *Store) delete(ctx context.Context, query string, args ...any) (int, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("delete jobs: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("delete jobs: %w", err)
	}
	return int(n), nil
}
