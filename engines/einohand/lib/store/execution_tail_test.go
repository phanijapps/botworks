package store

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestExecutionTailPlan(t *testing.T) {
	db := openMem(t)
	rows, err := db.db.QueryContext(t.Context(), `EXPLAIN QUERY PLAN SELECT id,content FROM messages WHERE session_id=? AND execution_id=? AND seq<? ORDER BY seq DESC LIMIT ?`, "session", "root", 10001, 401)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, aux int
		var detail string
		if err := rows.Scan(&id, &parent, &aux, &detail); err != nil {
			t.Fatal(err)
		}
		t.Log(detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func seedExecutionTail(t testing.TB, n int) (*Store, string, string) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	root, err := db.EnsureSession("fixture", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := db.CreateChildExecution("fixture", root, "child")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 1; i <= n+2; i++ {
		exec, role := root, "assistant"
		if i%5 == 0 {
			exec = child
		}
		if i%2 == 1 {
			role = "user"
		}
		if i >= n+1 {
			exec = root
			role = "user"
		}
		_, err = tx.ExecContext(t.Context(), `INSERT INTO messages(id,session_id,execution_id,seq,role,content,created_at) VALUES(?,?,?,?,?,?,?)`, fmt.Sprint(i), "fixture", exec, i, role, "synthetic prior message", "2026-01-01T00:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return db, root, child
}

func TestExecutionTailScope(t *testing.T) {
	db, root, child := seedExecutionTail(t, 10000)
	for _, exec := range []string{root, child} {
		rows, err := db.ExecutionTail(t.Context(), "fixture", exec, 10001, 401)
		if err != nil || len(rows) != 401 {
			t.Fatal(len(rows), err)
		}
		for i, m := range rows {
			if m.ExecutionID != exec || m.Seq >= 10001 || i > 0 && rows[i-1].Seq >= m.Seq {
				t.Fatal(m)
			}
		}
	}
	if _, err := db.ExecutionTail(t.Context(), "fixture", root, 10001, -1); err == nil {
		t.Fatal("unbounded read")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecutionTail(t.Context(), "fixture", root, 10001, 401); err == nil {
		t.Fatal("closed database looked empty")
	}
}

func BenchmarkExecutionHistory(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			db, root, _ := seedExecutionTail(b, n)
			var rows []Message
			times := make([]int64, 0, b.N)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var err error
				started := time.Now()
				rows, err = db.ExecutionTail(b.Context(), "fixture", root, int64(n+1), 401)
				if err != nil {
					b.Fatal(err)
				}
				times = append(times, time.Since(started).Microseconds())
			}
			b.StopTimer()
			slices.Sort(times)
			b.ReportMetric(float64(times[(len(times)-1)/2]), "p50_us")
			b.ReportMetric(float64(times[(len(times)*95-1)/100]), "p95_us")
			b.ReportMetric(float64(len(rows)), "rows/op")
		})
	}
}
