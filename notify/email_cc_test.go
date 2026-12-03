package notify

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestEmailCCAppearsInHeaderAndEnvelopeWithoutDuplicates(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := emailCfg(t, f, map[string]any{"to": []any{"head@example.invalid"}, "cc": []string{"HEAD@example.invalid", "dev@example.invalid", "DEV@example.invalid", "other@example.invalid"}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := (emailChannel{}).Send(ctx, cfg, singleMsg()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	commands := append([]string{}, f.commands...)
	f.mu.Unlock()
	recipients := []string{}
	for _, command := range commands {
		if strings.HasPrefix(command, "RCPT TO:") {
			recipients = append(recipients, command)
		}
	}
	want := []string{"RCPT TO:<head@example.invalid>", "RCPT TO:<dev@example.invalid>", "RCPT TO:<other@example.invalid>"}
	if !reflect.DeepEqual(recipients, want) {
		t.Fatalf("SMTP recipients=%v want=%v", recipients, want)
	}
	body := f.body()
	if !strings.Contains(body, "To: head@example.invalid\r\n") || !strings.Contains(body, "Cc: dev@example.invalid, other@example.invalid\r\n") {
		t.Fatalf("incorrect To/Cc headers: %s", body)
	}
	if !reflect.DeepEqual(cfg["cc"], []string{"HEAD@example.invalid", "dev@example.invalid", "DEV@example.invalid", "other@example.invalid"}) {
		t.Fatal("sender mutated shared channel configuration")
	}
}

func TestEmailCCRejectsMalformedAddressBeforeSending(t *testing.T) {
	for _, address := range []string{"invalid", "person@example.invalid\r\nBcc: other@example.invalid"} {
		cfg := map[string]any{"host": "smtp.example.invalid", "port": 25, "from": "from@example.invalid", "to": []any{"to@example.invalid"}, "cc": []any{address}}
		if err := (emailChannel{}).Validate(cfg); err == nil {
			t.Fatalf("accepted malformed CC %q", address)
		}
	}
}

func TestEmailRejectedCCDoesNotBlockAcceptedPrimary(t *testing.T) {
	for _, reply := range []string{"550 5.1.1 User unknown", "450 4.7.1 Try later"} {
		t.Run(reply[:3], func(t *testing.T) {
			f := newFakeSMTP(t)
			f.rcptReplies = map[string]string{"bad@example.invalid": reply}
			cfg := emailCfg(t, f, map[string]any{"to": []string{"head@example.invalid"}, "cc": []string{"bad@example.invalid", "dev@example.invalid"}})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := (emailChannel{}).SendWithResults(ctx, cfg, singleMsg())
			if err != nil || result.Delivered != len(singleMsg().Items) {
				t.Fatalf("accepted primary blocked: %+v %v", result, err)
			}
			if len(result.Recipients) != 3 || result.Recipients[0].State != "sent" || result.Recipients[1].State != "rejected" || result.Recipients[2].State != "sent" || result.Recipients[1].Role != "cc" || result.Recipients[1].Retryable != (reply[:3] == "450") {
				t.Fatalf("incorrect recipient results: %+v", result)
			}
			if !f.sawCommand("DATA") || !f.sawCommand("RCPT TO:<dev@example.invalid>") || f.body() == "" {
				t.Fatal("accepted recipients did not receive body")
			}
		})
	}
}
func TestEmailNoAcceptedPrimaryDoesNotDeliverOnlyToCC(t *testing.T) {
	f := newFakeSMTP(t)
	f.rcptReplies = map[string]string{"head@example.invalid": "550 5.1.1 User unknown"}
	cfg := emailCfg(t, f, map[string]any{"to": []string{"head@example.invalid"}, "cc": []string{"dev@example.invalid"}})
	result, err := (emailChannel{}).SendWithResults(t.Context(), cfg, singleMsg())
	if err == nil || !IsPermanent(err) || result.Delivered != 0 || f.sawCommand("DATA") {
		t.Fatalf("delivered without primary: %+v %v", result, err)
	}
	if result.Recipients[1].State != "not_sent" {
		t.Fatalf("CC incorrectly marked sent: %+v", result)
	}
}
func TestEmailPartialToAndFailedDATAResults(t *testing.T) {
	for _, dataReply := range []string{"", "451 4.3.0 storage failure"} {
		t.Run(dataReply, func(t *testing.T) {
			f := newFakeSMTP(t)
			f.rcptReplies = map[string]string{"bad@example.invalid": "550 5.1.1 User unknown"}
			f.dataReply = dataReply
			cfg := emailCfg(t, f, map[string]any{"to": []string{"bad@example.invalid", "head@example.invalid"}})
			result, err := (emailChannel{}).SendWithResults(t.Context(), cfg, singleMsg())
			if (err != nil) != (dataReply != "") {
				t.Fatalf("unexpected DATA result: %+v %v", result, err)
			}
			want := "sent"
			if dataReply != "" {
				want = "not_sent"
			}
			if result.Recipients[0].State != "rejected" || result.Recipients[1].State != want {
				t.Fatalf("incorrect DATA recipient states: %+v", result)
			}
		})
	}
}

func TestEmailRetryabilityFollowsPrimaryWhenNoneAccepted(t *testing.T) {
	for _, primary := range []string{"550 5.1.1 User unknown", "450 4.7.1 Try later"} {
		t.Run(primary[:3], func(t *testing.T) {
			f := newFakeSMTP(t)
			copyReply := "450 4.7.1 Try later"
			if primary[:3] == "450" {
				copyReply = "550 5.1.1 User unknown"
			}
			f.rcptReplies = map[string]string{"head@example.invalid": primary, "copy@example.invalid": copyReply}
			cfg := emailCfg(t, f, map[string]any{"to": []string{"head@example.invalid"}, "cc": []string{"copy@example.invalid"}})
			_, err := (emailChannel{}).SendWithResults(t.Context(), cfg, singleMsg())
			if err == nil || IsPermanent(err) != (primary[:3] == "550") || f.sawCommand("DATA") {
				t.Fatalf("retryability changed by CC: %v", err)
			}
		})
	}
}
