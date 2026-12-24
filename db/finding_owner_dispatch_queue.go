package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/lynolz163/lynol/notify"
)

func (d *DB) QueueOwnerDispatch(ctx context.Context, in OwnerDispatchConfirm) (OwnerDispatchBatch, error) {
	if !d.GetBool("notify_enabled", true) {
		return OwnerDispatchBatch{}, ErrOwnerDispatchDisabled
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	sum := sha256.Sum256(raw)
	requestHash := hex.EncodeToString(sum[:])
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	defer tx.Rollback()
	var batchID int64
	var previousHash string
	err = tx.QueryRowContext(ctx, `SELECT id,request_hash FROM finding_owner_dispatch_batches WHERE request_key=$1`, in.RequestKey).Scan(&batchID, &previousHash)
	if err == nil {
		if previousHash != requestHash {
			return OwnerDispatchBatch{}, ErrOwnerDispatchKey
		}
		return ownerDispatchBatchTx(ctx, tx, batchID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return OwnerDispatchBatch{}, err
	}
	p, channelName, err := previewOwnerDispatchTx(ctx, tx, in.OwnerDispatchScope)
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	if p.Fingerprint != in.Fingerprint {
		return OwnerDispatchBatch{}, ErrOwnerDispatchChanged
	}
	selected := map[int64]bool{}
	for _, id := range in.SelectedFindingIDs {
		selected[id] = true
	}
	groups := []OwnerDispatchGroup{}
	matched := 0
	for _, g := range p.Groups {
		items := []OwnerDispatchFinding{}
		for _, f := range g.Findings {
			if selected[f.ID] {
				items = append(items, f)
				matched++
			}
		}
		if len(items) > 0 {
			g.Findings = items
			groups = append(groups, g)
		}
	}
	if matched == 0 || matched != len(in.SelectedFindingIDs) {
		return OwnerDispatchBatch{}, ErrOwnerDispatchSelection
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO finding_owner_dispatch_batches(request_key,request_hash,channel_id,channel_name,scope,task_ids)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(request_key) DO NOTHING RETURNING id`, in.RequestKey, requestHash, in.ChannelID, channelName, in.Scope, in.TaskIDs).Scan(&batchID)
	if errors.Is(err, sql.ErrNoRows) {
		if err = tx.QueryRowContext(ctx, `SELECT id,request_hash FROM finding_owner_dispatch_batches WHERE request_key=$1`, in.RequestKey).Scan(&batchID, &previousHash); err != nil {
			return OwnerDispatchBatch{}, err
		}
		if previousHash != requestHash {
			return OwnerDispatchBatch{}, ErrOwnerDispatchKey
		}
		return ownerDispatchBatchTx(ctx, tx, batchID)
	}
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	for _, g := range groups {
		itemsJSON, e := json.Marshal(g.Findings)
		if e != nil {
			return OwnerDispatchBatch{}, e
		}
		var recipientID, eventID, deliveryID int64
		if err = tx.QueryRowContext(ctx, `INSERT INTO finding_owner_dispatch_recipients(batch_id,name,email,findings) VALUES($1,$2,$3,$4) RETURNING id`, batchID, g.Name, g.Email, itemsJSON).Scan(&recipientID); err != nil {
			return OwnerDispatchBatch{}, err
		}
		content := &notify.OwnerDispatchContent{BatchID: batchID, RecipientID: recipientID, RecipientName: g.Name, RecipientEmail: g.Email, Items: []notify.OwnerDispatchItem{}}
		for _, f := range g.Findings {
			content.Items = append(content.Items, notify.OwnerDispatchItem{FindingID: f.ID, TaskID: f.TaskID, TaskName: f.TaskName, Name: f.Name, VulnClass: f.VulnClass, Severity: f.Severity, Summary: f.Summary, Assets: f.Assets, Status: f.Status})
		}
		snapshot, e := json.Marshal(notify.Snapshot{Kind: notify.EventFindingOwnerDispatch, OwnerDispatch: content})
		if e != nil {
			return OwnerDispatchBatch{}, e
		}
		if err = tx.QueryRowContext(ctx, `INSERT INTO notification_events(kind,finding_id,snapshot,fanned_out) VALUES($1,0,$2,true) RETURNING id`, notify.EventFindingOwnerDispatch, snapshot).Scan(&eventID); err != nil {
			return OwnerDispatchBatch{}, err
		}
		if err = tx.QueryRowContext(ctx, `INSERT INTO notification_deliveries(event_id,channel_id) VALUES($1,$2) RETURNING id`, eventID, in.ChannelID).Scan(&deliveryID); err != nil {
			return OwnerDispatchBatch{}, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE finding_owner_dispatch_recipients SET delivery_id=$2 WHERE id=$1`, recipientID, deliveryID); err != nil {
			return OwnerDispatchBatch{}, err
		}
	}
	result, err := ownerDispatchBatchTx(ctx, tx, batchID)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (d *DB) OwnerDispatchBatch(ctx context.Context, id int64) (OwnerDispatchBatch, error) {
	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	defer tx.Rollback()
	return ownerDispatchBatchTx(ctx, tx, id)
}

func ownerDispatchBatchTx(ctx context.Context, tx *sql.Tx, id int64) (OwnerDispatchBatch, error) {
	out := OwnerDispatchBatch{Recipients: []OwnerDispatchRecipient{}}
	var taskIDs []byte
	err := tx.QueryRowContext(ctx, `SELECT id,scope,to_json(task_ids),channel_id,channel_name,created_at FROM finding_owner_dispatch_batches WHERE id=$1`, id).Scan(&out.ID, &out.Scope, &taskIDs, &out.ChannelID, &out.ChannelName, &out.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrOwnerDispatchNotFound
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(taskIDs, &out.TaskIDs); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,name,email,findings,state,attempts,last_error,sent_at FROM finding_owner_dispatch_recipients WHERE batch_id=$1 ORDER BY id`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item OwnerDispatchRecipient
		var raw []byte
		if err = rows.Scan(&item.ID, &item.Name, &item.Email, &raw, &item.State, &item.Attempts, &item.LastError, &item.SentAt); err != nil {
			return out, err
		}
		if err = json.Unmarshal(raw, &item.Findings); err != nil {
			return out, err
		}
		out.Recipients = append(out.Recipients, item)
		out.Total += len(item.Findings)
	}
	out.RecipientCount = len(out.Recipients)
	return out, rows.Err()
}

func (d *DB) ListOwnerDispatchBatches(ctx context.Context, taskID int64) ([]OwnerDispatchBatch, error) {
	rows, err := d.QueryContext(ctx, `SELECT b.id FROM finding_owner_dispatch_batches b WHERE $1::bigint=0 OR EXISTS
 (SELECT 1 FROM finding_owner_dispatch_recipients r,jsonb_array_elements(r.findings) f WHERE r.batch_id=b.id AND (f->>'task_id')::bigint=$1)
 ORDER BY b.id DESC LIMIT 50`, taskID)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := []OwnerDispatchBatch{}
	for _, id := range ids {
		b, e := d.OwnerDispatchBatch(ctx, id)
		if e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, nil
}

// Only failed recipients are retried. Their reviewed recipient and finding
// snapshots remain fixed; successful recipients can never be queued by retry.
func (d *DB) RetryOwnerDispatch(ctx context.Context, id int64) (OwnerDispatchBatch, error) {
	if !d.GetBool("notify_enabled", true) {
		return OwnerDispatchBatch{}, ErrOwnerDispatchDisabled
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	defer tx.Rollback()
	var usable bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(c.enabled AND c.kind='email',false) FROM finding_owner_dispatch_batches b LEFT JOIN notification_channels c ON c.id=b.channel_id WHERE b.id=$1`, id).Scan(&usable)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnerDispatchBatch{}, ErrOwnerDispatchNotFound
	}
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	if !usable {
		return OwnerDispatchBatch{}, ErrOwnerDispatchChannel
	}
	_, err = tx.ExecContext(ctx, `UPDATE notification_deliveries d SET state='pending',attempts=0,last_error='',next_attempt_at=now()
 FROM finding_owner_dispatch_recipients r WHERE r.batch_id=$1 AND r.delivery_id=d.id AND d.state='failed'`, id)
	if err != nil {
		return OwnerDispatchBatch{}, err
	}
	result, err := ownerDispatchBatchTx(ctx, tx, id)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// MarkOwnerDispatchSentTx accompanies notification delivery acknowledgement.
// The delivery status, first dispatch milestone and recipient audit commit once.
// Each remediation cycle keeps its first dispatch, including a manually supplied date.
func (d *DB) MarkOwnerDispatchSentTx(ctx context.Context, tx *sql.Tx, deliveryIDs []int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,batch_id,name,email,findings,sent_at FROM finding_owner_dispatch_recipients
 WHERE delivery_id=ANY($1::bigint[]) AND state='sent' AND history_recorded_at IS NULL ORDER BY id FOR UPDATE`, deliveryIDs)
	if err != nil {
		return err
	}
	type sentRecipient struct {
		id, batchID int64
		name, email string
		findings    []OwnerDispatchFinding
		at          time.Time
	}
	sent := []sentRecipient{}
	for rows.Next() {
		var r sentRecipient
		var raw []byte
		if err = rows.Scan(&r.id, &r.batchID, &r.name, &r.email, &raw, &r.at); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(raw, &r.findings); err != nil {
			rows.Close()
			return err
		}
		sent = append(sent, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	// Archive queueing locks these same task rows. A receipt that arrives after
	// queueing records delivery history only, even if the snapshot is still hot.
	taskStates := map[int64]string{}
	for _, r := range sent {
		for _, f := range r.findings {
			if f.TaskID != 0 {
				taskStates[f.TaskID] = ""
			}
		}
	}
	for _, taskID := range slices.Sorted(maps.Keys(taskStates)) {
		state, err := taskArchiveWriteStateTx(tx, taskID, true)
		if errors.Is(err, sql.ErrNoRows) {
			state = "deleted"
		} else if err != nil {
			return err
		}
		taskStates[taskID] = state
	}
	for _, r := range sent {
		ids := make([]int64, 0, len(r.findings))
		for _, f := range r.findings {
			ids = append(ids, f.ID)
		}
		if _, e := tx.ExecContext(ctx, `SELECT id FROM findings WHERE id=ANY($1::bigint[]) ORDER BY id FOR UPDATE`, ids); e != nil {
			return e
		}
		milestones, e := tx.QueryContext(ctx, `SELECT f.id,f.status,f.created_at,f.dispatched_at,f.developer_fixed_at,`+findingRemediationCycleSQL+`
 FROM findings f WHERE f.id=ANY($1::bigint[]) ORDER BY f.id`, ids)
		if e != nil {
			return e
		}
		type findingState struct {
			id                int64
			status            string
			discovered, cycle time.Time
			dispatched, fixed *time.Time
		}
		states := make(map[int64]findingState, len(ids))
		for milestones.Next() {
			var f findingState
			if e = milestones.Scan(&f.id, &f.status, &f.discovered, &f.dispatched, &f.fixed, &f.cycle); e != nil {
				milestones.Close()
				return e
			}
			states[f.id] = f
		}
		e = milestones.Err()
		milestones.Close()
		if e != nil {
			return e
		}
		for _, item := range r.findings {
			f, exists := states[item.ID]
			reason := ""
			switch {
			case taskStates[item.TaskID] == "deleted":
				reason = "所属任务已删除，未写入下发时间"
			case taskStates[item.TaskID] != "":
				reason = "所属任务处于归档流程或已归档，未写入下发时间"
			case !exists:
				reason = "漏洞记录已移除，未写入下发时间"
			case f.dispatched != nil && !f.dispatched.Before(f.cycle):
				reason = "保留本轮首次下发时间"
			case f.status != FindingPending && f.status != FindingInProgress && f.status != FindingConfirmed:
				reason = "漏洞已不在待处置状态，保留生命周期时间"
			default:
				if e = validateFindingMilestoneTime(f.id, "dispatched", r.at, f.discovered, f.cycle, f.dispatched, f.fixed); e != nil {
					reason = e.Error()
				}
			}
			if reason == "" {
				// The existing trigger writes the milestone and attribution snapshot.
				if _, e = writeFindingMilestonesTx(ctx, tx, []int64{f.id}, "dispatched_at", r.at); e != nil {
					return e
				}
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO finding_history(finding_id,kind,actor,occurred_at,metadata,event_key)
 VALUES($1,'owner_email_sent','lynol 管理员',$2,jsonb_build_object('batch_id',$3::bigint,'recipient_name',$4::text,'recipient_email',$5::text,'dispatch_recorded',$6::boolean,'dispatch_reason',$7::text,'recipient_id',$8::bigint),'owner-mail:'||$8::bigint)
 ON CONFLICT(finding_id,event_key) DO NOTHING`, item.ID, r.at, r.batchID, r.name, r.email, reason == "", reason, r.id)
			if err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE finding_owner_dispatch_recipients SET history_recorded_at=$2 WHERE id=$1`, r.id, r.at); err != nil {
			return err
		}
	}
	return nil
}
