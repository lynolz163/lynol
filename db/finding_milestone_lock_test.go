package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// The first transaction changes a milestone while the second request is
// waiting. Observing pg_blocking_pids makes the contention deterministic.
func TestFindingMilestonesRevalidateAfterRowLock(t *testing.T) {
	d := taskDispatchDB(t)
	base := time.Now().Add(-72 * time.Hour).Truncate(time.Second)
	for _, name := range []string{"single retains first dispatch", "batch feedback cannot precede dispatch", "batch dispatch cannot follow feedback", "batch sees newly reopened cycle", "task sees newly reopened cycle"} {
		t.Run(name, func(t *testing.T) {
			task := taskDispatchTask(t, d)
			if _, err := d.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, task.ID); err != nil {
				t.Fatal(err)
			}
			id := taskDispatchFinding(t, d, task.ID, FindingPending, base)
			writer, pid := openSingleConnectionTestDB(t, testDSN(t))
			blocker, err := d.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Rollback()
			first := base.Add(24 * time.Hour)
			chosen := base.Add(36 * time.Hour)
			if _, err = blocker.Exec(`SELECT id FROM findings WHERE id=$1 FOR UPDATE`, id); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "single retains first dispatch":
				_, err = blocker.Exec(`UPDATE findings SET dispatched_at=$2 WHERE id=$1`, id, first)
			case "batch feedback cannot precede dispatch":
				chosen = base.Add(12 * time.Hour)
				_, err = blocker.Exec(`UPDATE findings SET dispatched_at=$2 WHERE id=$1`, id, first)
			case "batch dispatch cannot follow feedback":
				_, err = blocker.Exec(`UPDATE findings SET developer_fixed_at=$2 WHERE id=$1`, id, first)
			default:
				chosen = base.Add(12 * time.Hour)
				_, err = blocker.Exec(`INSERT INTO finding_history(finding_id,kind,actor,occurred_at,old_status,new_status) VALUES($1,'status_changed','lock test',$2,'fixed','pending')`, id, first)
			}
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			var actual time.Time
			go func() {
				var err error
				switch name {
				case "single retains first dispatch":
					actual, err = writer.RecordFindingMilestone(ctx, id, "dispatched", &chosen)
				case "batch feedback cannot precede dispatch":
					_, err = writer.RecordFindingMilestoneBatch(ctx, []int64{id}, "developer_fixed", &chosen)
				case "task sees newly reopened cycle":
					_, err = writer.DispatchTaskFindings(ctx, task.ID, &chosen)
				default:
					_, err = writer.RecordFindingMilestoneBatch(ctx, []int64{id}, "dispatched", &chosen)
				}
				done <- err
			}()
			if err := waitForBackendBlock(d, pid, done); err != nil {
				t.Fatal(err)
			}
			if err := blocker.Commit(); err != nil {
				t.Fatal(err)
			}
			err = waitForMutationResult(done)
			if name == "single retains first dispatch" {
				if err != nil || !actual.Equal(first) {
					t.Fatalf("first timestamp replaced: %s %v", actual, err)
				}
			} else if !errors.Is(err, ErrInvalidFindingMilestoneTime) {
				t.Fatalf("stale chronology accepted: %v", err)
			}
			var dispatch, feedback *time.Time
			if err := d.QueryRow(`SELECT dispatched_at,developer_fixed_at FROM findings WHERE id=$1`, id).Scan(&dispatch, &feedback); err != nil {
				t.Fatal(err)
			}
			if dispatch != nil && feedback != nil && dispatch.After(*feedback) {
				t.Fatalf("inverted chronology: %s > %s", dispatch, feedback)
			}
			var events int
			if err := d.QueryRow(`SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind IN ('dispatched','developer_fixed')`, id).Scan(&events); err != nil {
				t.Fatal(err)
			}
			want := 1
			if name == "batch sees newly reopened cycle" || name == "task sees newly reopened cycle" {
				want = 0
			}
			if events != want {
				t.Fatalf("unexpected milestone events %d want %d", events, want)
			}
		})
	}
}

func TestOwnerDispatchCompletionWaitsForManualMilestone(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	task := taskDispatchTask(t, d)
	if _, err := d.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, task.ID); err != nil {
		t.Fatal(err)
	}
	id := taskDispatchFinding(t, d, task.ID, FindingPending, time.Now().Add(-72*time.Hour))
	ownerDispatchTestContact(t, d, id, "并发测试", "lock@example.invalid")
	scope := OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{task.ID}, ChannelID: ownerDispatchTestChannel(t, d)}
	p, err := d.PreviewOwnerDispatch(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := d.QueueOwnerDispatch(ctx, OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: p.Fingerprint, RequestKey: fmt.Sprintf("lock-%d", id), SelectedFindingIDs: []int64{id}})
	if err != nil {
		t.Fatal(err)
	}
	var delivery int64
	if err = d.QueryRow(`SELECT delivery_id FROM finding_owner_dispatch_recipients WHERE batch_id=$1`, batch.ID).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	blocker, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	first := time.Now().Add(-24 * time.Hour).Truncate(time.Microsecond)
	if _, err = blocker.Exec(`UPDATE findings SET dispatched_at=$2 WHERE id=$1`, id, first); err != nil {
		t.Fatal(err)
	}
	writer, pid := openSingleConnectionTestDB(t, testDSN(t))
	done := make(chan error, 1)
	go func() { done <- writer.MarkDeliveriesSent(ctx, []int64{delivery}) }()
	if err := waitForBackendBlock(d, pid, done); err != nil {
		t.Fatal(err)
	}
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := waitForMutationResult(done); err != nil {
		t.Fatal(err)
	}
	var actual time.Time
	var dispatchEvents int
	if err := d.QueryRow(`SELECT dispatched_at,(SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind='dispatched') FROM findings WHERE id=$1`, id).Scan(&actual, &dispatchEvents); err != nil || !actual.Equal(first) || dispatchEvents != 1 {
		t.Fatalf("mail overwrote manual milestone: %s count=%d err=%v", actual, dispatchEvents, err)
	}
}
