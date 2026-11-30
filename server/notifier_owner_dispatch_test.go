package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/notify"
	"github.com/google/uuid"
)

type ownerDispatchSMTPMessage struct {
	Recipients []string
	Data       string
}

// The listener lives only for this test and has bounded accept/read deadlines.
// It records the actual SMTP envelope as well as MIME, including rejected sends.
func ownerDispatchSMTP(t *testing.T, replies ...string) (string, int, <-chan ownerDispatchSMTPMessage) {
	t.Helper()
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.SetDeadline(time.Now().Add(15 * time.Second))
	messages := make(chan ownerDispatchSMTPMessage, len(replies))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, reply := range replies {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			reader := bufio.NewReader(conn)
			write := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
			write("220 isolated.example ESMTP ready")
			message := ownerDispatchSMTPMessage{}
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					break
				}
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "RCPT TO:") {
					message.Recipients = append(message.Recipients, strings.TrimPrefix(line, "RCPT TO:"))
					write(reply)
					continue
				}
				if line == "DATA" {
					write("354 send message")
					var body strings.Builder
					for {
						part, readErr := reader.ReadString('\n')
						if readErr != nil || part == ".\r\n" {
							break
						}
						body.WriteString(part)
					}
					message.Data = body.String()
					write("250 accepted")
					continue
				}
				if line == "QUIT" {
					write("221 bye")
					break
				}
				write("250 isolated.example")
			}
			_ = conn.Close()
			messages <- message
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("owner SMTP receiver did not stop")
		}
	})
	return "127.0.0.1", ln.Addr().(*net.TCPAddr).Port, messages
}

func ownerDispatchDeliveryFixture(t *testing.T, mode string, replies ...string) (*Notifier, *db.NotificationChannel, context.Context, <-chan ownerDispatchSMTPMessage) {
	t.Helper()
	dsn := os.Getenv("ARTEX_PG_DSN")
	if dsn == "" {
		t.Skip("explicit disposable ARTEX_PG_DSN is required")
	}
	pg, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pg.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	t.Cleanup(cancel)
	t.Setenv(notify.AllowLocalTargetsEnv, "1")
	host, port, messages := ownerDispatchSMTP(t, replies...)
	cfg, _ := json.Marshal(map[string]any{"host": host, "port": port, "from": "artex@example.invalid",
		"to": []any{"global-recipient@example.invalid"}, "cc": []any{"global-copy@example.invalid"}})
	enabled := true
	channel := &db.NotificationChannel{Name: "owner-dispatch-fixture-" + uuid.NewString(), Kind: notify.KindEmail,
		Config: cfg, Enabled: &enabled, Mode: mode, OrgManaged: true}
	channel.ID, err = pg.SaveNotificationChannel(ctx, channel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pg.DeleteNotificationChannel(context.Background(), channel.ID) })
	return &Notifier{pg: pg, buckets: map[int64]*notifyBucket{}}, channel, ctx, messages
}

// Queue the real durable payload without starting the global notification loop.
// Backend preview/confirmation validation is covered separately; these tests
// exercise only this fixture's channel and cannot route to existing channels.
func queueOwnerDispatchFixture(t *testing.T, n *Notifier, ctx context.Context, ch *db.NotificationChannel, email string, names ...string) ([]int64, int64, int64) {
	t.Helper()
	task, err := n.pg.CreateTaskWithOptions("邮件任务-"+uuid.NewString(), "local SMTP fixture", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.pg.DeleteTask(task.ID) })
	content := notify.OwnerDispatchContent{RecipientName: "人工负责人", RecipientEmail: email}
	findings := []db.OwnerDispatchFinding{}
	ids := []int64{}
	for _, name := range names {
		var id int64
		if err = n.pg.QueryRowContext(ctx, `INSERT INTO findings(task_id,name,severity,status,created_at) VALUES($1,$2,'high','pending',now()-interval '1 day') RETURNING id`, task.ID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { n.pg.DeleteFinding(id) })
		if _, err = n.pg.SetFindingManualContact(ctx, id, content.RecipientName, email); err != nil {
			t.Fatal(err)
		}
		item := notify.OwnerDispatchItem{FindingID: id, TaskID: task.ID, TaskName: task.Name, Name: name,
			Severity: "high", Status: "pending", Summary: "预览时保存的摘要", Assets: []string{"fixture.example.invalid"}}
		content.Items = append(content.Items, item)
		findings = append(findings, db.OwnerDispatchFinding{ID: id, TaskID: task.ID, TaskName: task.Name, Name: name,
			Severity: item.Severity, Status: item.Status, Summary: item.Summary, Assets: item.Assets, ContactName: content.RecipientName})
		ids = append(ids, id)
	}
	if err = n.pg.QueryRowContext(ctx, `INSERT INTO finding_owner_dispatch_batches(request_key,request_hash,channel_id,channel_name,scope,task_ids)
 VALUES($1,'fixture',$2,$3,'tasks',$4) RETURNING id`, uuid.NewString(), ch.ID, ch.Name, []int64{task.ID}).Scan(&content.BatchID); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(findings)
	if err = n.pg.QueryRowContext(ctx, `INSERT INTO finding_owner_dispatch_recipients(batch_id,name,email,findings) VALUES($1,$2,$3,$4) RETURNING id`,
		content.BatchID, content.RecipientName, email, raw).Scan(&content.RecipientID); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(notify.Snapshot{Kind: notify.EventFindingOwnerDispatch, OwnerDispatch: &content})
	var eventID, deliveryID int64
	if err = n.pg.QueryRowContext(ctx, `INSERT INTO notification_events(kind,finding_id,snapshot,fanned_out) VALUES($1,0,$2,true) RETURNING id`, notify.EventFindingOwnerDispatch, raw).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.pg.Exec(`DELETE FROM notification_events WHERE id=$1`, eventID) })
	if err = n.pg.QueryRowContext(ctx, `INSERT INTO notification_deliveries(event_id,channel_id) VALUES($1,$2) RETURNING id`, eventID, ch.ID).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	if _, err = n.pg.ExecContext(ctx, `UPDATE finding_owner_dispatch_recipients SET delivery_id=$1 WHERE id=$2`, deliveryID, content.RecipientID); err != nil {
		t.Fatal(err)
	}
	return ids, deliveryID, content.RecipientID
}

func TestOwnerDispatchDeliveryIsolatedFrozenRecipientsAndFullMIME(t *testing.T) {
	n, ch, ctx, messages := ownerDispatchDeliveryFixture(t, db.NotifyModeDigest, "250 accepted", "250 accepted")
	idsA, deliveryA, recipientA := queueOwnerDispatchFixture(t, n, ctx, ch, "a@example.invalid", "A-访问控制", "A-输入检查")
	idsB, _, recipientB := queueOwnerDispatchFixture(t, n, ctx, ch, "b@example.invalid", "B-权限检查")
	previous := time.Now().Add(-12 * time.Hour).Truncate(time.Second)
	if _, err := n.pg.RecordFindingMilestone(ctx, idsA[0], "dispatched", &previous); err != nil {
		t.Fatal(err)
	}
	// Changes after confirmation do not change the actual destination or contents.
	if _, err := n.pg.SetFindingManualContact(ctx, idsA[1], "后来更换的人", "changed@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err := n.pg.ExecContext(ctx, `UPDATE findings SET name='改名后不应进入已确认邮件' WHERE id=$1`, idsA[1]); err != nil {
		t.Fatal(err)
	}
	due, err := n.pg.DigestBatchDue(ctx, ch.ID, 0)
	if err != nil || due {
		t.Fatalf("owner dispatch entered digest: %v %v", due, err)
	}
	digest, err := n.pg.ClaimDigestBatch(ctx, ch.ID, 500, notifyLease)
	if err != nil || len(digest) != 0 {
		t.Fatalf("digest claimed recipients: %d %v", len(digest), err)
	}
	n.stepRealtime(ctx, ch, 2, "https://artex.example.invalid")
	for i, recipient := range []string{"a@example.invalid", "b@example.invalid"} {
		var raw ownerDispatchSMTPMessage
		select {
		case raw = <-messages:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if !reflect.DeepEqual(raw.Recipients, []string{"<" + recipient + ">"}) {
			t.Fatalf("SMTP envelope leaked recipients: %#v", raw.Recipients)
		}
		message, err := mail.ReadMessage(strings.NewReader(raw.Data))
		if err != nil {
			t.Fatal(err)
		}
		if message.Header.Get("To") != recipient || message.Header.Get("Cc") != "" {
			t.Fatalf("MIME recipients leaked: %#v", message.Header)
		}
		body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, message.Body))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"A-访问控制", "A-输入检查", "B-权限检查"} {
			want := strings.HasPrefix(name, []string{"A-", "B-"}[i])
			if strings.Contains(string(body), name) != want {
				t.Fatalf("recipient %s omitted/leaked %s: %s", recipient, name, body)
			}
		}
		if strings.Contains(string(body), "改名后") || !strings.Contains(string(body), "预览时保存的摘要") || !strings.Contains(string(body), "detail?id=") {
			t.Fatalf("message did not use frozen content: %s", body)
		}
	}
	for _, id := range []int64{recipientA, recipientB} {
		var state string
		var attempts int
		var sent *time.Time
		if err = n.pg.QueryRowContext(ctx, `SELECT state,attempts,sent_at FROM finding_owner_dispatch_recipients WHERE id=$1`, id).Scan(&state, &attempts, &sent); err != nil || state != "sent" || attempts != 1 || sent == nil {
			t.Fatalf("durable send result: %s %d %v %v", state, attempts, sent, err)
		}
	}
	if err = n.pg.RetryNotificationDelivery(ctx, deliveryA); err == nil {
		t.Fatal("generic notification retry requeued an already sent owner email")
	}
	for _, id := range append(idsA, idsB...) {
		finding, err := n.pg.GetFinding(id)
		if err != nil || finding.DispatchedAt == nil || (id == idsA[0] && !finding.DispatchedAt.Equal(previous)) {
			t.Fatalf("dispatch timestamp missing/overwritten: %+v %v", finding, err)
		}
	}
	var stored []byte
	if err = n.pg.QueryRowContext(ctx, `SELECT config FROM notification_channels WHERE id=$1`, ch.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(stored, &cfg); err != nil || !reflect.DeepEqual(cfg["to"], []any{"global-recipient@example.invalid"}) || !reflect.DeepEqual(cfg["cc"], []any{"global-copy@example.invalid"}) {
		t.Fatalf("shared SMTP config mutated: %s %v", stored, err)
	}
}

func TestOwnerDispatchDeliveryGenericRetryHonorsGlobalPause(t *testing.T) {
	n, ch, ctx, _ := ownerDispatchDeliveryFixture(t, db.NotifyModeRealtime)
	_, deliveryID, recipientID := queueOwnerDispatchFixture(t, n, ctx, ch, "paused@example.invalid", "暂停时禁止重试")
	if err := n.pg.FailDeliveries(ctx, []int64{deliveryID}, "fixture failed"); err != nil {
		t.Fatal(err)
	}
	if err := n.pg.SetBool(settingNotifyEnabled, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.pg.SetBool(settingNotifyEnabled, true) })
	var batchID int64
	if err := n.pg.QueryRowContext(ctx, `SELECT batch_id FROM finding_owner_dispatch_recipients WHERE id=$1`, recipientID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := n.pg.RetryOwnerDispatch(ctx, batchID); !errors.Is(err, db.ErrOwnerDispatchDisabled) {
		t.Fatalf("owner retry while paused: %v", err)
	}
	if err := n.pg.RetryNotificationDelivery(ctx, deliveryID); !errors.Is(err, db.ErrOwnerDispatchDisabled) {
		t.Fatalf("generic owner retry while paused: %v", err)
	}
	// The global worker returns before touching any channel when paused.
	n.step(ctx)
	var state string
	var attempts int
	if err := n.pg.QueryRowContext(ctx, `SELECT state,attempts FROM notification_deliveries WHERE id=$1`, deliveryID).Scan(&state, &attempts); err != nil || state != "failed" || attempts != 0 {
		t.Fatalf("paused retry changed delivery: %s %d %v", state, attempts, err)
	}
}

func TestOwnerDispatchDeliveryRetryDoesNotRecordTimeBeforeSMTPAcceptance(t *testing.T) {
	n, ch, ctx, messages := ownerDispatchDeliveryFixture(t, db.NotifyModeRealtime, "450 retry later", "250 accepted")
	ids, deliveryID, recipientID := queueOwnerDispatchFixture(t, n, ctx, ch, "retry@example.invalid", "Retry-完整漏洞一", "Retry-完整漏洞二")
	n.stepRealtime(ctx, ch, 1, "")
	first := <-messages
	if first.Data != "" {
		t.Fatal("rejected recipient unexpectedly accepted DATA")
	}
	var state string
	var attempts int
	var sent *time.Time
	if err := n.pg.QueryRowContext(ctx, `SELECT state,attempts,sent_at FROM finding_owner_dispatch_recipients WHERE id=$1`, recipientID).Scan(&state, &attempts, &sent); err != nil || state != "pending" || attempts != 1 || sent != nil {
		t.Fatalf("failed attempt advanced history: %s %d %v %v", state, attempts, sent, err)
	}
	for _, id := range ids {
		finding, err := n.pg.GetFinding(id)
		if err != nil || finding.DispatchedAt != nil {
			t.Fatalf("failed attempt recorded finding dispatched_at: %+v %v", finding, err)
		}
	}
	if _, err := n.pg.ExecContext(ctx, `UPDATE notification_deliveries SET next_attempt_at=now() WHERE id=$1`, deliveryID); err != nil {
		t.Fatal(err)
	}
	n.stepRealtime(ctx, ch, 1, "")
	second := <-messages
	if !reflect.DeepEqual(second.Recipients, first.Recipients) || second.Data == "" {
		t.Fatalf("retry changed recipient/omitted payload: %#v", second)
	}
	if err := n.pg.QueryRowContext(ctx, `SELECT state,attempts,sent_at FROM finding_owner_dispatch_recipients WHERE id=$1`, recipientID).Scan(&state, &attempts, &sent); err != nil || state != "sent" || attempts != 2 || sent == nil {
		t.Fatalf("retry outcome: %s %d %v %v", state, attempts, sent, err)
	}
	for _, id := range ids {
		finding, err := n.pg.GetFinding(id)
		if err != nil || finding.DispatchedAt == nil {
			t.Fatalf("accepted message omitted dispatch milestone for #%d: %+v %v", id, finding, err)
		}
		var count int
		if err = n.pg.QueryRowContext(ctx, `SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind='dispatched'`, id).Scan(&count); err != nil || count != 1 {
			t.Fatalf("retry duplicated milestone %d: %d %v", id, count, err)
		}
	}
	// A successful recipient cannot be selected again just by another worker tick.
	n.stepRealtime(ctx, ch, 1, "")
	var actual int
	if err := n.pg.QueryRowContext(ctx, `SELECT attempts FROM notification_deliveries WHERE id=$1`, deliveryID).Scan(&actual); err != nil || actual != 2 {
		t.Fatalf("successful message was reclaimed: %s", fmt.Sprint(actual, err))
	}
}
