package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 12, 28, 10, 0, 0, 123456789, time.UTC)
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return openStore(t, filepath.Join(t.TempDir(), "legarr.db"))
}

func queued(id string) translation.Job {
	return translation.Job{ID: id, Path: "/m/" + id + ".mkv", Status: translation.StatusQueued, CreatedAt: t0}
}

func done(id string, at time.Time) translation.Job {
	j := queued(id)
	j.Status, j.FinishedAt = translation.StatusDone, at
	return j
}

func insert(t *testing.T, s *Store, jobs ...translation.Job) {
	t.Helper()
	for _, j := range jobs {
		if err := s.Insert(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
}

func ids(jobs []translation.Job) string {
	out := make([]string, len(jobs))
	for i, j := range jobs {
		out[i] = j.ID
	}
	return strings.Join(out, ",")
}

// CA2: every field survives a restart, through Insert and through Update.
func TestRoundTrip(t *testing.T) {
	full := translation.Job{
		ID: "full", Path: "/m/a 'quoted'; -- ção.mkv", Status: translation.StatusDone,
		Reason: "why", Output: "/m/a.pt-BR.ass",
		Source:         &translation.Candidate{Language: "eng", Kind: translation.KindEmbedded, Format: subtitle.FormatASS, Track: 3},
		TranslatedCues: 50, TotalCues: 120,
		CreatedAt: t0, FinishedAt: t0.Add(time.Minute),
		Trigger:       &translation.Trigger{Instance: "tv", Event: "Download", Kind: translation.TriggerSeries, ItemID: 42},
		Rescan:        &translation.Rescan{Status: translation.RescanFailed, Reason: "http_status: 500"},
		Interruptions: 2,
	}
	external := queued("external")
	external.Source = &translation.Candidate{Language: "en", Kind: translation.KindExternal, Format: subtitle.FormatSRT, File: "/m/a.en.srt"}
	external.Trigger = &translation.Trigger{Instance: "movies", Event: "Download", Kind: translation.TriggerMovie}
	external.Rescan = &translation.Rescan{Status: translation.RescanPending}
	jobs := []translation.Job{full, external, queued("plain")}

	path := filepath.Join(t.TempDir(), "legarr.db")
	s := openStore(t, path)
	insert(t, s, jobs...)
	insert(t, s, queued("updated"))
	updated := full
	updated.ID = "updated"
	if err := s.Update(ctx, updated); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path)
	for _, want := range append(jobs, updated) {
		got, found, err := s.Get(ctx, want.ID)
		if err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("Get(%s) = %+v, %v, %v\nwant %+v", want.ID, got, found, err, want)
		}
	}
	if _, found, err := s.Get(ctx, "nope"); found || err != nil {
		t.Errorf("Get(unknown) = %v, %v", found, err)
	}
	if err := s.Update(ctx, queued("nope")); err != nil {
		t.Errorf("Update of a deleted job: %v", err)
	}
}

func TestUnfinishedOrder(t *testing.T) {
	s := newStore(t)
	insert(t, s, queued("c"), done("x", t0), queued("a"), queued("b"))
	running := queued("c")
	running.Status = translation.StatusRunning
	if err := s.Update(ctx, running); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.Unfinished(ctx)
	if err != nil || ids(jobs) != "c,a,b" || jobs[0].Status != translation.StatusRunning {
		t.Errorf("Unfinished = %+v, %v; want c,a,b", jobs, err)
	}
}

func TestOneUnfinishedJobPerPath(t *testing.T) {
	s := newStore(t)
	insert(t, s, queued("a"))
	dup := queued("dup")
	dup.Path = "/m/a.mkv"
	if err := s.Insert(ctx, dup); err == nil {
		t.Error("a second unfinished job for the same video was accepted")
	}
	dup.Status, dup.FinishedAt = translation.StatusDone, t0
	insert(t, s, dup)
}

func TestPendingRescans(t *testing.T) {
	s := newStore(t)
	for id, status := range map[string]translation.RescanStatus{"ok": translation.RescanOK, "failed": translation.RescanFailed} {
		j := done(id, t0)
		j.Rescan = &translation.Rescan{Status: status}
		insert(t, s, j)
	}
	for _, id := range []string{"p2", "p1"} {
		j := done(id, t0)
		j.Rescan = &translation.Rescan{Status: translation.RescanPending}
		insert(t, s, j)
	}
	jobs, err := s.PendingRescans(ctx)
	if err != nil || ids(jobs) != "p2,p1" {
		t.Errorf("PendingRescans = %s, %v", ids(jobs), err)
	}
}

// CA11, CA12: latest end first, ties by queue order, with the total.
func TestFinishedPages(t *testing.T) {
	s := newStore(t)
	insert(t, s,
		done("mid", t0.Add(2*time.Hour)), done("old", t0), done("new", t0.Add(3*time.Hour)),
		queued("active"), done("tie1", t0.Add(time.Hour)), done("tie2", t0.Add(time.Hour)))
	for _, tt := range []struct {
		limit, offset int
		want          string
	}{{50, 0, "new,mid,tie2,tie1,old"}, {2, 0, "new,mid"}, {2, 4, "old"}, {2, 6, ""}} {
		jobs, total, err := s.Finished(ctx, tt.limit, tt.offset)
		if err != nil || total != 5 || ids(jobs) != tt.want {
			t.Errorf("Finished(%d, %d) = %s, %d, %v; want %s, 5", tt.limit, tt.offset, ids(jobs), total, err, tt.want)
		}
	}
}

func TestDeleteOnlyFinished(t *testing.T) {
	s := newStore(t)
	insert(t, s, queued("active"), done("a", t0), done("b", t0), done("c", t0))
	for id, want := range map[string]bool{"active": false, "nope": false, "a": true} {
		if deleted, err := s.DeleteFinished(ctx, id); err != nil || deleted != want {
			t.Errorf("DeleteFinished(%s) = %v, %v; want %v", id, deleted, err, want)
		}
	}
	if n, err := s.DeleteAllFinished(ctx); err != nil || n != 2 {
		t.Errorf("DeleteAllFinished = %d, %v; want 2", n, err)
	}
	if _, found, _ := s.Get(ctx, "active"); !found {
		t.Error("the active job was deleted")
	}
}

// A page of the history must not scan or sort the whole table.
func TestFinishedUsesIndex(t *testing.T) {
	s := newStore(t)
	for _, query := range []string{finishedQuery, finishedCount} {
		args := []any{50, 0}[:strings.Count(query, "?")]
		rows, err := s.db.Query("EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
		if got := strings.Join(plan, "; "); !strings.Contains(got, "jobs_finished") || strings.Contains(got, "TEMP B-TREE") {
			t.Errorf("plan of %q = %s", query, got)
		}
	}
}

// The spec's limit is 200 ms per page with 50 thousand jobs.
func BenchmarkFinished50k(b *testing.B) {
	s, err := Open(ctx, filepath.Join(b.TempDir(), "legarr.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	const n = 50_000
	tx, err := s.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	for i := range n {
		j := done(fmt.Sprintf("%016x", i), t0.Add(time.Duration(i)*time.Second))
		if _, err := tx.Exec(insertQuery, values(j)...); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	for name, offset := range map[string]int{"first": 0, "last": n - 50} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if jobs, total, err := s.Finished(ctx, 50, offset); err != nil || len(jobs) != 50 || total != n {
					b.Fatal(len(jobs), total, err)
				}
			}
		})
	}
}
