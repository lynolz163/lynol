package db

import (
	"fmt"
	"testing"
	"time"
)

func TestRepairLegacyOwnerMailArchiveRoundTrip(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	baseline, err := d.RepairLegacyOwnerMail(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Candidates != 0 {
		t.Fatal("run this repair test on an isolated database without outstanding receipts")
	}
	task := taskDispatchTask(t, d)
	if _, err := d.Exec("UPDATE tasks SET status='done' WHERE id=$1", task.ID); err != nil {
		t.Fatal(err)
	}
	born := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Microsecond)
	alreadyRecorded := taskDispatchFinding(t, d, task.ID, FindingConfirmed, born)
	missing := taskDispatchFinding(t, d, task.ID, FindingConfirmed, born)
	const email = "archive-owner@example.invalid"
	for _, id := range []int64{alreadyRecorded, missing} {
		ownerDispatchTestContact(t, d, id, "原负责人", email)
	}
	scope := OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{task.ID}, ChannelID: ownerDispatchTestChannel(t, d)}
	preview, err := d.PreviewOwnerDispatch(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := d.QueueOwnerDispatch(ctx, OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: preview.Fingerprint,
		RequestKey: fmt.Sprintf("recover-mail-%d", missing), SelectedFindingIDs: []int64{alreadyRecorded, missing}})
	if err != nil {
		t.Fatal(err)
	}
	first, replay := born.Add(time.Hour), born.Add(2*time.Hour)
	if _, err = d.Exec(`UPDATE notification_deliveries SET state='sent',sent_at=$2 WHERE id IN
 (SELECT delivery_id FROM finding_owner_dispatch_recipients WHERE batch_id=$1)`, batch.ID, replay); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Exec(`UPDATE finding_owner_dispatch_recipients SET history_recorded_at=$2,findings='[]' WHERE batch_id=$1`, batch.ID, first); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Exec(`INSERT INTO finding_history(finding_id,kind,actor,occurred_at,metadata)
 VALUES($1,'owner_email_sent','lynol 管理员',$2,jsonb_build_object('batch_id',$3::bigint,'recipient_email',$4::text))`, alreadyRecorded, first, batch.ID, email); err != nil {
		t.Fatal(err)
	}
	archive, err := d.QueueTaskArchive(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Exec(`DELETE FROM task_archives WHERE id=$1`, archive.ID) })
	if _, err := d.ClaimTaskArchiveJob(ctx); err != nil {
		t.Fatal(err)
	}
	pack, err := d.SnapshotTaskArchive(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.CompleteTaskArchive(archive.ID, pack, "fixture", "fixture-checksum", 10, 5); err != nil {
		t.Fatal(err)
	}
	before, err := d.RepairLegacyOwnerMail(ctx, false)
	if err != nil || before.Candidates != baseline.Candidates+1 || before.Existing != baseline.Existing+1 || before.Inserted != 0 {
		t.Fatalf("preview %+v: %v", before, err)
	}
	after, err := d.RepairLegacyOwnerMail(ctx, true)
	if err != nil || after.Inserted != int64(before.Candidates) {
		t.Fatalf("apply %+v: %v", after, err)
	}
	if _, err = d.QueueTaskArchiveRestore(archive.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = d.ClaimTaskArchiveJob(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = d.RestoreTaskArchive(archive.ID, pack, 0); err != nil {
		t.Fatal(err)
	}
	if err = d.CompleteTaskArchiveRestore(archive.ID); err != nil {
		t.Fatal(err)
	}

	again, err := d.RepairLegacyOwnerMail(ctx, true)
	if err != nil || again.Candidates != 0 || again.Inserted != 0 {
		t.Fatalf("repeat %+v: %v", again, err)
	}
	var checked bool
	err = d.QueryRow(`SELECT count(*)=1 AND bool_and(h.occurred_at=$2 AND h.source='backfill'
 AND h.metadata->>'manifest_source'='notification_event.owner_dispatch.items' AND h.metadata->>'recipient_email'=$3
 AND r.state='sent' AND r.history_recorded_at=$2 AND r.sent_at=$4 AND f.dispatched_at IS NULL)
 FROM finding_history h JOIN findings f ON f.id=h.finding_id JOIN finding_owner_dispatch_recipients r ON r.batch_id=$5
 WHERE h.finding_id=$1 AND h.kind='owner_email_sent'`, missing, first, email, replay, batch.ID).Scan(&checked)
	if err != nil || !checked {
		t.Fatal("restored receipt time, source, or unchanged lifecycle/queue mismatch", err)
	}
}

func TestRepairLegacyOwnerMailMissingEvidence(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	initial, err := d.RepairLegacyOwnerMail(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Candidates != 0 {
		t.Fatal("run this repair test on an isolated database without outstanding receipts")
	}
	var batch int64
	if err = d.QueryRow(`INSERT INTO finding_owner_dispatch_batches(request_key,request_hash,channel_name,scope)
 VALUES(gen_random_uuid()::text,'fixture','test','all_open') RETURNING id`).Scan(&batch); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.Exec(`DELETE FROM finding_history WHERE event_key LIKE 'owner-mail:%' AND metadata->>'batch_id'=$1`, fmt.Sprint(batch))
		d.Exec(`DELETE FROM finding_owner_dispatch_recipients WHERE batch_id=$1`, batch)
		d.Exec(`DELETE FROM finding_owner_dispatch_batches WHERE id=$1`, batch)
	})
	if _, err = d.Exec(`INSERT INTO finding_owner_dispatch_recipients(batch_id,name,email,findings,state,sent_at)
 VALUES($1,'a','a@example.invalid','[{"id":781001}]','sent',now()),
       ($1,'b','b@example.invalid','[]','sent',now()),
       ($1,'c','c@example.invalid','[{"id":781003}]','sent',NULL),
       ($1,'d','d@example.invalid','[{"id":781004}]','failed',NULL)`, batch); err != nil {
		t.Fatal(err)
	}
	out, err := d.RepairLegacyOwnerMail(ctx, false)
	if err != nil || out.Candidates != initial.Candidates+1 || out.Unresolved != initial.Unresolved+2 || out.Recipients != initial.Recipients+3 {
		t.Fatal("unexpected recovery classification", out, err)
	}
	applied, err := d.RepairLegacyOwnerMail(ctx, true)
	if err != nil || applied.Inserted != int64(out.Candidates) {
		t.Fatal(applied, err)
	}
	var ids string
	if err := d.QueryRow(`SELECT string_agg(finding_id::text,',') FROM finding_history WHERE metadata->>'batch_id'=$1 AND source='backfill'`, fmt.Sprint(batch)).Scan(&ids); err != nil || ids != "781001" {
		t.Fatal(ids, err)
	}
}

func TestLegacyOwnerMailConflictingEvidence(t *testing.T) {
	manifest := []byte(`[{"id":51}]`)
	event := []byte(`{"batch_id":1,"recipient_id":2,"recipient_email":"one@example.invalid","items":[{"finding_id":52}]}`)
	denied := []byte(`[{"role":"to","email":"one@example.invalid","state":"rejected"}]`)
	for _, sample := range []struct {
		event, envelope []byte
	}{{event, nil}, {nil, denied}} {
		ids, _, reason := legacyOwnerMailManifest(1, 2, "one@example.invalid", manifest, sample.event, sample.envelope)
		if len(ids) != 0 || reason == "" {
			t.Fatalf("conflicting evidence accepted: %v %q", ids, reason)
		}
	}
}
