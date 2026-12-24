package db

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func ownerDispatchTestChannel(t *testing.T, d *DB) int64 {
	t.Helper()
	id, err := d.SaveNotificationChannel(t.Context(), &NotificationChannel{Name: "Owner dispatch test", Kind: "email", Config: json.RawMessage(`{"host":"smtp.example.invalid","port":587,"from":"lynol@example.invalid","to":["must-not-receive@example.invalid"]}`), Mode: NotifyModeDigest, Filter: json.RawMessage(`{}`), RatePerMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.DeleteNotificationChannel(t.Context(), id) })
	return id
}

func ownerDispatchTestContact(t *testing.T, d *DB, id int64, name, email string) {
	t.Helper()
	if _, err := d.SetFindingManualContact(t.Context(), id, name, email); err != nil {
		t.Fatal(err)
	}
}

func TestOwnerDispatchPreviewQueueHistoryAndRetry(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	task := taskDispatchTask(t, d)
	outside := taskDispatchTask(t, d)
	if _, err := d.Exec(`UPDATE tasks SET status='done' WHERE id=ANY($1::bigint[])`, []int64{task.ID, outside.ID}); err != nil {
		t.Fatal(err)
	}
	channel := ownerDispatchTestChannel(t, d)
	created := time.Now().Add(-72 * time.Hour)
	a := taskDispatchFinding(t, d, task.ID, FindingPending, created)
	b := taskDispatchFinding(t, d, task.ID, FindingConfirmed, created)
	c := taskDispatchFinding(t, d, task.ID, FindingInProgress, created)
	missing := taskDispatchFinding(t, d, task.ID, FindingPending, created)
	invalid := taskDispatchFinding(t, d, task.ID, FindingPending, created)
	closed := taskDispatchFinding(t, d, task.ID, FindingFixed, created)
	other := taskDispatchFinding(t, d, outside.ID, FindingPending, created)
	for _, id := range []int64{a, b, closed, other} {
		ownerDispatchTestContact(t, d, id, "甲", "A@example.invalid")
	}
	ownerDispatchTestContact(t, d, b, "甲的别名", "a@EXAMPLE.invalid")
	ownerDispatchTestContact(t, d, c, "乙", "b@example.invalid")
	ownerDispatchTestContact(t, d, missing, "无邮箱", "")
	// Legacy/imported invalid contacts must be listed for correction, never queued.
	ownerDispatchTestContact(t, d, invalid, "旧数据", "broken-email")
	oldDispatch := time.Now().Add(-48 * time.Hour).Truncate(time.Microsecond)
	if _, err := d.Exec(`UPDATE findings SET dispatched_at=$2 WHERE id=$1`, a, oldDispatch); err != nil {
		t.Fatal(err)
	}
	scope := OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{task.ID}, ChannelID: channel}
	before := taskDispatchFacts(t, d)
	p, err := d.PreviewOwnerDispatch(ctx, scope)
	if err != nil || p.Total != 6 || p.Eligible != 3 || p.Excluded != 1 || len(p.MissingEmail) != 2 || len(p.Groups) != 2 || p.Groups[0].Email != "a@example.invalid" || len(p.Groups[0].Findings) != 2 {
		t.Fatalf("preview %+v err %v", p, err)
	}
	if taskDispatchFacts(t, d) != before {
		t.Fatal("preview wrote data")
	}
	in := OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: p.Fingerprint, RequestKey: fmt.Sprintf("queue-%d", a), SelectedFindingIDs: []int64{a, b, c}}
	batch, err := d.QueueOwnerDispatch(ctx, in)
	if err != nil || batch.Total != 3 || len(batch.Recipients) != 2 {
		t.Fatalf("queue %+v %v", batch, err)
	}
	again, err := d.QueueOwnerDispatch(ctx, in)
	if err != nil || again.ID != batch.ID {
		t.Fatalf("idempotence %+v %v", again, err)
	}
	var count int
	if err = d.QueryRow(`SELECT count(*) FROM finding_owner_dispatch_recipients WHERE batch_id=$1`, batch.ID).Scan(&count); err != nil || count != 2 {
		t.Fatal("duplicate deliveries", count, err)
	}
	var nullDispatch *time.Time
	if err = d.QueryRow(`SELECT dispatched_at FROM findings WHERE id=$1`, b).Scan(&nullDispatch); err != nil || nullDispatch != nil {
		t.Fatal("queued mail changed milestone", nullDispatch, err)
	}
	var deliveryA, deliveryB int64
	if err = d.QueryRow(`SELECT delivery_id FROM finding_owner_dispatch_recipients WHERE batch_id=$1 AND email='a@example.invalid'`, batch.ID).Scan(&deliveryA); err != nil {
		t.Fatal(err)
	}
	if err = d.QueryRow(`SELECT delivery_id FROM finding_owner_dispatch_recipients WHERE batch_id=$1 AND email='b@example.invalid'`, batch.ID).Scan(&deliveryB); err != nil {
		t.Fatal(err)
	}
	if err = d.MarkDeliveriesSent(ctx, []int64{deliveryA}); err != nil {
		t.Fatal(err)
	}
	if err = d.MarkDeliveriesSent(ctx, []int64{deliveryA}); err != nil {
		t.Fatal(err)
	}
	var actualA, actualB time.Time
	if err = d.QueryRow(`SELECT dispatched_at FROM findings WHERE id=$1`, a).Scan(&actualA); err != nil || !actualA.Equal(oldDispatch) {
		t.Fatal("overwrote dispatch", actualA, err)
	}
	if err = d.QueryRow(`SELECT dispatched_at FROM findings WHERE id=$1`, b).Scan(&actualB); err != nil || actualB.Before(oldDispatch) {
		t.Fatal("missing success milestone", actualB, err)
	}
	for _, id := range []int64{a, b} {
		if err = d.QueryRow(`SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind='owner_email_sent'`, id).Scan(&count); err != nil || count != 1 {
			t.Fatal("duplicate/missing send audit", id, count, err)
		}
	}
	if err = d.FailDeliveries(ctx, []int64{deliveryB}, "SMTP refused local fixture"); err != nil {
		t.Fatal(err)
	}
	if err = d.QueryRow(`SELECT dispatched_at FROM findings WHERE id=$1`, c).Scan(&nullDispatch); err != nil || nullDispatch != nil {
		t.Fatal("failed mail changed milestone", nullDispatch, err)
	}
	retried, err := d.RetryOwnerDispatch(ctx, batch.ID)
	if err != nil || retried.Recipients[0].State != "sent" || retried.Recipients[1].State != "pending" {
		t.Fatal("retry included successful recipient", retried, err)
	}
	// Frozen mail history must not drift after a contact edit.
	ownerDispatchTestContact(t, d, a, "新负责人", "new@example.invalid")
	history, err := d.ListOwnerDispatchBatches(ctx, task.ID)
	if err != nil || len(history) == 0 || history[0].Recipients[0].Email != "a@example.invalid" {
		t.Fatal("mail history drifted", history, err)
	}
	if _, err = d.DeleteFinding(a); err != nil {
		t.Fatal(err)
	}
	if err = d.DeleteNotificationChannel(ctx, channel); err != nil {
		t.Fatal(err)
	}
	kept, err := d.OwnerDispatchBatch(ctx, batch.ID)
	if err != nil || kept.ChannelID != nil || kept.Total != 3 || kept.Recipients[0].State != "sent" || kept.Recipients[1].State != "skipped" {
		t.Fatalf("lost durable audit %+v %v", kept, err)
	}
	reopened, err := Open(testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	kept, err = reopened.OwnerDispatchBatch(ctx, batch.ID)
	if err != nil || kept.Total != 3 {
		t.Fatal("schema replay lost mail audit", kept, err)
	}
}

func TestOwnerDispatchChangedScopeAndDisabled(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	task := taskDispatchTask(t, d)
	channel := ownerDispatchTestChannel(t, d)
	f := taskDispatchFinding(t, d, task.ID, FindingPending, time.Now().Add(-time.Hour))
	ownerDispatchTestContact(t, d, f, "原负责人", "original@example.invalid")
	scope := OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{task.ID}, ChannelID: channel}
	if _, err := d.PreviewOwnerDispatch(ctx, scope); !errors.Is(err, ErrOwnerDispatchScope) {
		t.Fatal("running task accepted", err)
	}
	if _, err := d.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, task.ID); err != nil {
		t.Fatal(err)
	}
	p, err := d.PreviewOwnerDispatch(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	in := OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: p.Fingerprint, RequestKey: fmt.Sprintf("stale-%d", f), SelectedFindingIDs: []int64{f}}
	ownerDispatchTestContact(t, d, f, "新负责人", "new@example.invalid")
	before := taskDispatchFacts(t, d)
	if _, err = d.QueueOwnerDispatch(ctx, in); !errors.Is(err, ErrOwnerDispatchChanged) {
		t.Fatal("stale preview accepted", err)
	}
	if taskDispatchFacts(t, d) != before {
		t.Fatal("stale preview queued mail")
	}
	p, err = d.PreviewOwnerDispatch(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	in.Fingerprint = p.Fingerprint
	in.SelectedFindingIDs = []int64{f, 999999999}
	if _, err = d.QueueOwnerDispatch(ctx, in); !errors.Is(err, ErrOwnerDispatchSelection) {
		t.Fatal("foreign finding accepted", err)
	}
	in.SelectedFindingIDs = []int64{f}
	if err = d.SetBool("notify_enabled", false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.SetBool("notify_enabled", true) })
	if _, err = d.QueueOwnerDispatch(ctx, in); !errors.Is(err, ErrOwnerDispatchDisabled) {
		t.Fatal("queued while globally disabled", err)
	}
	if err = d.SetBool("notify_enabled", true); err != nil {
		t.Fatal(err)
	}
	batch, err := d.QueueOwnerDispatch(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.SelectedFindingIDs = []int64{f, 999999999}
	if _, err = d.QueueOwnerDispatch(ctx, in); !errors.Is(err, ErrOwnerDispatchKey) {
		t.Fatal("reused request key accepted changed payload", err)
	}
	if batch.Total != 1 {
		t.Fatal(batch)
	}
	all, err := d.PreviewOwnerDispatch(ctx, OwnerDispatchScope{Scope: "all_open", TaskIDs: []int64{}, ChannelID: channel})
	if err != nil || all.Eligible != 1 {
		t.Fatal("global scope", all, err)
	}
}

func TestOwnerDispatchCompletionPreservesLifecycleChronology(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	task := taskDispatchTask(t, d)
	channel := ownerDispatchTestChannel(t, d)
	if _, err := d.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, task.ID); err != nil {
		t.Fatal(err)
	}
	created := time.Now().Add(-72 * time.Hour)
	feedback := time.Now().Add(-48 * time.Hour)
	reopened := time.Now().Add(-24 * time.Hour)
	sameCycle := taskDispatchFinding(t, d, task.ID, FindingPending, created)
	newCycle := taskDispatchFinding(t, d, task.ID, FindingPending, created)
	for _, id := range []int64{sameCycle, newCycle} {
		ownerDispatchTestContact(t, d, id, "时序测试", "cycle@example.invalid")
		if _, err := d.Exec(`UPDATE findings SET developer_fixed_at=$2 WHERE id=$1`, id, feedback); err != nil {
			t.Fatal(err)
		}
	}
	firstDispatch := created.Add(time.Hour)
	if _, err := d.Exec(`UPDATE findings SET dispatched_at=$2 WHERE id=$1`, newCycle, firstDispatch); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO finding_history(finding_id,kind,actor,occurred_at,metadata)
		VALUES($1,'retest_completed','test fixture',$2,'{"status":"completed","verdict":"reproduced"}')`, newCycle, reopened); err != nil {
		t.Fatal(err)
	}
	scope := OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{task.ID}, ChannelID: channel}
	p, err := d.PreviewOwnerDispatch(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := d.QueueOwnerDispatch(ctx, OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: p.Fingerprint, RequestKey: fmt.Sprintf("cycle-%d", sameCycle), SelectedFindingIDs: []int64{sameCycle, newCycle}})
	if err != nil {
		t.Fatal(err)
	}
	var delivery int64
	if err = d.QueryRow(`SELECT delivery_id FROM finding_owner_dispatch_recipients WHERE batch_id=$1`, batch.ID).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	if err = d.MarkDeliveriesSent(ctx, []int64{delivery}); err != nil {
		t.Fatal(err)
	}
	var dispatch *time.Time
	if err = d.QueryRow(`SELECT dispatched_at FROM findings WHERE id=$1`, sameCycle).Scan(&dispatch); err != nil || dispatch != nil {
		t.Fatal("email success introduced inverted chronology", dispatch, err)
	}
	var recorded bool
	var reason string
	if err = d.QueryRow(`SELECT (metadata->>'dispatch_recorded')::boolean,metadata->>'dispatch_reason' FROM finding_history WHERE finding_id=$1 AND kind='owner_email_sent'`, sameCycle).Scan(&recorded, &reason); err != nil || recorded || reason == "" {
		t.Fatal("missing chronology audit explanation", recorded, reason, err)
	}
	if err = d.QueryRow(`SELECT dispatched_at FROM findings WHERE id=$1`, newCycle).Scan(&dispatch); err != nil || dispatch == nil || dispatch.Before(reopened) {
		t.Fatal("prior cycle feedback incorrectly blocks new cycle", dispatch, err)
	}
	var events int
	if err = d.QueryRow(`SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind='dispatched'`, newCycle).Scan(&events); err != nil || events != 2 {
		t.Fatal("new-cycle dispatch journal", events, err)
	}

}

func TestOwnerDispatchSentAcrossArchive(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	task := taskDispatchTask(t, d)
	other := taskDispatchTask(t, d)
	for _, id := range []int64{task.ID, other.ID} {
		if err := d.SetStatus(id, "done"); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.EnsureLLMRecordsTable(); err != nil {
		t.Fatal(err)
	}
	if err := d.EnsureLLMUsageTable(); err != nil {
		t.Fatal(err)
	}
	created := time.Now().Add(-time.Hour)
	cold := taskDispatchFinding(t, d, task.ID, FindingConfirmed, created)
	hot := taskDispatchFinding(t, d, other.ID, FindingPending, created)
	for _, id := range []int64{cold, hot} {
		ownerDispatchTestContact(t, d, id, "同一收件人", "archive@example.invalid")
	}
	scope := OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{task.ID, other.ID}, ChannelID: ownerDispatchTestChannel(t, d)}
	preview, err := d.PreviewOwnerDispatch(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	var deliveries [2]int64
	for i := range deliveries {
		batch, err := d.QueueOwnerDispatch(ctx, OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: preview.Fingerprint,
			RequestKey: fmt.Sprintf("archive-%d-%d", cold, i), SelectedFindingIDs: []int64{hot, cold}})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.QueryRow(`SELECT delivery_id FROM finding_owner_dispatch_recipients WHERE batch_id=$1`, batch.ID).Scan(&deliveries[i]); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := d.QueueTaskArchive(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Exec(`DELETE FROM task_archives WHERE id=$1`, archive.ID) })
	if _, err := d.ClaimTaskArchiveJob(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot, err := d.SnapshotTaskArchive(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.RecordFindingMilestoneBatch(ctx, []int64{hot, cold}, "developer_fixed", nil); !errors.Is(err, ErrTaskArchiveState) {
		t.Fatal("mixed batch accepted after snapshot", err)
	}
	if _, _, _, err := d.CreateFindingRetest(ctx, cold, "archive in progress"); !errors.Is(err, ErrTaskArchiveState) {
		t.Fatal("retest accepted after snapshot", err)
	}
	if err := d.MarkDeliveriesSent(ctx, []int64{deliveries[0]}); err != nil {
		t.Fatal(err)
	}
	if err := d.CompleteTaskArchive(archive.ID, snapshot, "fixture", "fixture-checksum", 10, 5); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := d.MarkDeliveriesSent(ctx, deliveries[:]); err != nil {
			t.Fatal(err)
		}
	}
	// Old packages lack the detail table, but can still restore the finding and its mail journal.
	snapshot.FormatVersion = 3
	delete(snapshot.Tables, "finding_retests")
	delete(snapshot.DataCounts, "finding_retests")
	if _, err := d.QueueTaskArchiveRestore(archive.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ClaimTaskArchiveJob(ctx); err != nil {
		t.Fatal(err)
	}
	warnings, err := d.RestoreTaskArchive(archive.ID, snapshot, 0)
	if err != nil || !strings.Contains(strings.Join(warnings, " "), "旧版归档") {
		t.Fatal(warnings, err)
	}
	if err := d.CompleteTaskArchiveRestore(archive.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{cold, hot} {
		var emails, milestoneEvents, archiveReasons int
		var sentMatches bool
		if err := d.QueryRow(`SELECT count(*),count(*) FILTER (WHERE metadata->>'dispatch_reason' LIKE '%归档%'),
			bool_and(r.sent_at=h.occurred_at AND r.history_recorded_at=h.occurred_at)
			FROM finding_history h JOIN finding_owner_dispatch_recipients r ON r.batch_id=(h.metadata->>'batch_id')::bigint
			WHERE h.finding_id=$1 AND h.kind='owner_email_sent'`, id).Scan(&emails, &archiveReasons, &sentMatches); err != nil || emails != 2 || !sentMatches {
			t.Fatal(id, emails, sentMatches, err)
		}
		f, err := d.GetFinding(id)
		if err != nil || f == nil || f.DeveloperFixedAt != nil {
			t.Fatal("mixed manual batch was not atomic", f, err)
		}
		if err := d.QueryRow(`SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind='dispatched'`, id).Scan(&milestoneEvents); err != nil {
			t.Fatal(err)
		}
		if id == cold && (f.DispatchedAt != nil || milestoneEvents != 0 || archiveReasons != 2) ||
			id == hot && (f.DispatchedAt == nil || milestoneEvents != 1 || archiveReasons != 0) {
			t.Fatal("delivery lifecycle mismatch", id, f.DispatchedAt, milestoneEvents, archiveReasons)
		}
	}
}
