package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/lynolz163/lynol/notify"
)

type LegacyOwnerMailIssue struct {
	BatchID     int64  `json:"batch_id"`
	RecipientID int64  `json:"recipient_id"`
	Reason      string `json:"reason"`
}

type LegacyOwnerMailRepair struct {
	Recipients int                    `json:"recipients"`
	Candidates int                    `json:"candidates"` // finding/recipient pairs missing a receipt
	Existing   int                    `json:"existing"`
	Inserted   int64                  `json:"inserted"`
	Unresolved int                    `json:"unresolved"` // recipients missing verifiable evidence
	Issues     []LegacyOwnerMailIssue `json:"issues"`     // first 100 ordered by recipient ID
}

// The old acknowledgement transaction copied the first sent_at into history_recorded_at
// even when every finding in the recipient's snapshot had already been archived.
// Duplicate acknowledgements could later overwrite sent_at. Prefer that first receipt.
const legacyOwnerMailReceiptSQL = `SELECT r.batch_id,r.name,r.email,r.findings,
 COALESCE(r.history_recorded_at,r.sent_at,d.sent_at),
 CASE WHEN r.history_recorded_at IS NOT NULL THEN 'recipient.history_recorded_at'
 WHEN r.sent_at IS NOT NULL THEN 'recipient.sent_at' ELSE 'delivery.sent_at' END,
 CASE WHEN r.state<>'sent' OR (d.id IS NOT NULL AND d.state<>'sent') THEN '收件记录与投递状态不一致'
 WHEN r.history_recorded_at>r.sent_at OR r.history_recorded_at>d.sent_at
   OR (r.sent_at IS NOT NULL AND d.sent_at IS NOT NULL AND r.sent_at<>d.sent_at) THEN '成功回执时间相互矛盾'
 WHEN d.id IS NOT NULL AND e.kind<>'finding_owner_dispatch' THEN '投递不属于负责人下发批次'
 ELSE '' END,
 e.snapshot->'owner_dispatch', d.email_recipient_results
 FROM finding_owner_dispatch_recipients r
 LEFT JOIN notification_deliveries d ON d.id=r.delivery_id
 LEFT JOIN notification_events e ON e.id=d.event_id WHERE r.id=$1`

// RepairLegacyOwnerMail compares the frozen recipient manifest with the journal,
// including receipts with an existing completion marker. It never sends mail or
// changes a delivery, finding, lifecycle milestone or historical report.
func (d *DB) RepairLegacyOwnerMail(ctx context.Context, apply bool) (LegacyOwnerMailRepair, error) {
	out := LegacyOwnerMailRepair{Issues: []LegacyOwnerMailIssue{}}
	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: !apply})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT r.id FROM finding_owner_dispatch_recipients r
 LEFT JOIN notification_deliveries d ON d.id=r.delivery_id WHERE r.state='sent' OR d.state='sent' ORDER BY r.id`)
	if err != nil {
		return out, err
	}
	var receipts []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		receipts = append(receipts, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	receiptQuery := legacyOwnerMailReceiptSQL
	if apply {
		receiptQuery += " FOR UPDATE OF r"
	}
	var inserted int64
	for _, id := range receipts {
		var batchID int64
		var name, email, timeSource, issue string
		var findings, event, envelope []byte
		var sent sql.NullTime
		err = tx.QueryRowContext(ctx, receiptQuery, id).Scan(&batchID, &name, &email, &findings, &sent, &timeSource, &issue, &event, &envelope)
		if err != nil {
			return out, err
		}
		out.Recipients++
		var ids []int64
		var manifestSource string
		if issue == "" {
			if !sent.Valid {
				issue = "缺少可核实的发送成功时间"
			} else {
				ids, manifestSource, issue = legacyOwnerMailManifest(batchID, id, email, findings, event, envelope)
			}
		}
		if issue != "" {
			out.Unresolved++
			if len(out.Issues) < 100 {
				out.Issues = append(out.Issues, LegacyOwnerMailIssue{batchID, id, issue})
			}
			continue
		}
		var missingJSON []byte
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(json_agg(f.id),'[]') FROM unnest($1::bigint[]) f(id)
 WHERE NOT EXISTS (SELECT 1 FROM finding_history h WHERE h.finding_id=f.id AND h.kind='owner_email_sent'
 AND (h.event_key='owner-mail:'||$2::bigint OR (h.metadata->>'batch_id'=$3::bigint::text
 AND lower(h.metadata->>'recipient_email')=lower($4))))`, ids, id, batchID, email).Scan(&missingJSON)
		if err != nil {
			return out, err
		}
		var missing []int64
		if err = json.Unmarshal(missingJSON, &missing); err != nil {
			return out, err
		}
		out.Existing += len(ids) - len(missing)
		out.Candidates += len(missing)
		if apply && len(missing) > 0 {
			res, err := tx.ExecContext(ctx, `INSERT INTO finding_history(finding_id,event_key,kind,actor,occurred_at,source,metadata)
 SELECT f.id,'owner-mail:'||$2::bigint,'owner_email_sent','历史邮件回执',$3,'backfill',
 jsonb_build_object('batch_id',$4::bigint,'recipient_id',$2::bigint,'recipient_name',$5::text,'recipient_email',$6::text,
 'dispatch_recorded',false,'dispatch_reason','依据原始回执补录发送事实，未更改下发时间',
 'receipt_time_source',$7::text,'manifest_source',$8::text)
 FROM unnest($1::bigint[]) f(id) ON CONFLICT(finding_id,event_key) DO NOTHING`,
				missing, id, sent.Time, batchID, name, email, timeSource, manifestSource)
			if err != nil {
				return out, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return out, err
			}
			inserted += n
		}
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.Inserted = inserted
	return out, nil
}

// Both manifests are frozen at confirmation. Use the notification copy if the
// recipient's finding list is missing. Contradictory evidence needs review.
func legacyOwnerMailManifest(batch, recipient int64, email string, findings, event, envelope []byte) ([]int64, string, string) {
	if strings.TrimSpace(email) == "" {
		return nil, "", "缺少已确认的收件邮箱"
	}
	var result []notify.EmailRecipientResult
	if len(envelope) > 0 && json.Unmarshal(envelope, &result) != nil {
		return nil, "", "无法读取 SMTP 回执明细"
	}
	if len(result) > 0 && !slices.ContainsFunc(result, func(r notify.EmailRecipientResult) bool {
		return r.Role == "to" && strings.EqualFold(r.Email, email) && r.State == "sent"
	}) {
		return nil, "", "SMTP 明细没有该主收件人的成功回执"
	}
	var records []struct {
		ID int64 `json:"id"`
	}
	var ids []int64
	if json.Unmarshal(findings, &records) == nil {
		for _, item := range records {
			if item.ID <= 0 {
				ids = nil
				break
			}
			ids = append(ids, item.ID)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	source := "recipient.findings"
	if len(event) > 0 && string(event) != "null" {
		var copy notify.OwnerDispatchContent
		if json.Unmarshal(event, &copy) != nil || copy.RecipientID != recipient || copy.BatchID != batch || !strings.EqualFold(copy.RecipientEmail, email) {
			return nil, "", "通知事件的收件记录、邮箱或批次与确认快照不一致"
		}
		var eventIDs []int64
		for _, item := range copy.Items {
			if item.FindingID <= 0 {
				return nil, "", "通知事件含无法识别的漏洞编号"
			}
			eventIDs = append(eventIDs, item.FindingID)
		}
		slices.Sort(eventIDs)
		eventIDs = slices.Compact(eventIDs)
		if len(ids) > 0 && len(eventIDs) > 0 && !slices.Equal(ids, eventIDs) {
			return nil, "", "收件人与实际通知中的漏洞清单不一致"
		}
		if len(ids) == 0 {
			ids, source = eventIDs, "notification_event.owner_dispatch.items"
		}
	}
	if len(ids) == 0 {
		return nil, "", "缺少可核实的已发送漏洞清单"
	}
	return ids, source, ""
}
