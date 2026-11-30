package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestOwnerDispatchAPIAuthenticationAndValidation(t *testing.T) {
	handler := (&Server{}).Handler()
	for _, route := range []struct{ method, path string }{{"GET", "/api/finding-owner-dispatch/options"}, {"POST", "/api/finding-owner-dispatch/preview"}, {"POST", "/api/finding-owner-dispatch"}, {"GET", "/api/finding-owner-dispatch"}, {"GET", "/api/finding-owner-dispatch/1"}, {"POST", "/api/finding-owner-dispatch/1/retry"}} {
		r := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("unauth %s %s -> %d", route.method, route.path, w.Code)
		}
	}
}

func TestOwnerDispatchAPIPreviewConfirmHistory(t *testing.T) {
	if os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("owner dispatch integration requires explicit ARTEX_PG_DSN")
	}
	s, finding, request := trafficEvidenceServer(t)
	pg := s.m.pg
	ctx := t.Context()
	var taskID int64
	if err := pg.QueryRow(`SELECT task_id FROM findings WHERE id=$1`, finding.FindingID).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	channel, err := pg.SaveNotificationChannel(ctx, &db.NotificationChannel{Name: "Mail API fixture", Kind: "email", Config: json.RawMessage(`{"host":"smtp.example.invalid","port":587,"from":"artex@example.invalid","password":"should-not-be-exposed","to":["legacy@example.invalid"]}`), Mode: db.NotifyModeRealtime, Filter: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pg.SetFindingManualContact(ctx, finding.FindingID, "测试负责人", "owner@example.invalid"); err != nil {
		t.Fatal(err)
	}
	options := request("GET", "/api/finding-owner-dispatch/options", "")
	if options.Code != 200 || strings.Contains(options.Body.String(), "should-not-be-exposed") || strings.Contains(options.Body.String(), "smtp.example.invalid") {
		t.Fatal("options leaks config", options.Code, options.Body.String())
	}
	for _, body := range []string{`{`, fmt.Sprintf(`{"scope":"unknown","channel_id":%d}`, channel), fmt.Sprintf(`{"scope":"tasks","channel_id":%d,"task_ids":[]}`, channel), fmt.Sprintf(`{"scope":"all_open","channel_id":%d,"task_ids":[1]}`, channel), fmt.Sprintf(`{"scope":"tasks","channel_id":%d,"task_ids":[-1]}`, channel)} {
		if res := request("POST", "/api/finding-owner-dispatch/preview", body); res.Code != 400 {
			t.Fatal("invalid preview input accepted", res.Code, res.Body.String())
		}
	}
	if res := request("POST", "/api/finding-owner-dispatch/preview", `{"scope":"`+strings.Repeat("x", 65536)+`"}`); res.Code != 413 {
		t.Fatal("body limit", res.Code)
	}
	scope := db.OwnerDispatchScope{Scope: "tasks", TaskIDs: []int64{taskID}, ChannelID: channel}
	raw, _ := json.Marshal(scope)
	res := request("POST", "/api/finding-owner-dispatch/preview", string(raw))
	var preview db.OwnerDispatchPreview
	if err = json.Unmarshal(res.Body.Bytes(), &preview); err != nil || res.Code != 200 || preview.Eligible != 1 || len(preview.Groups) != 1 {
		t.Fatal("preview", res.Code, res.Body.String(), err)
	}
	in := db.OwnerDispatchConfirm{OwnerDispatchScope: scope, Fingerprint: preview.Fingerprint, RequestKey: fmt.Sprintf("api-dispatch-%d", finding.FindingID), SelectedFindingIDs: []int64{finding.FindingID}}
	raw, _ = json.Marshal(in)
	res = request("POST", "/api/finding-owner-dispatch", string(raw))
	var batch db.OwnerDispatchBatch
	if err = json.Unmarshal(res.Body.Bytes(), &batch); err != nil || res.Code != 200 || batch.Total != 1 || batch.Recipients[0].State != "pending" {
		t.Fatal("confirm", res.Code, res.Body.String(), err)
	}
	res = request("POST", "/api/finding-owner-dispatch", string(raw))
	var duplicate db.OwnerDispatchBatch
	if err = json.Unmarshal(res.Body.Bytes(), &duplicate); err != nil || res.Code != 200 || duplicate.ID != batch.ID {
		t.Fatal("duplicate confirm", res.Code, res.Body.String(), err)
	}
	res = request("GET", fmt.Sprintf("/api/finding-owner-dispatch/%d", batch.ID), "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), "owner@example.invalid") {
		t.Fatal("batch detail", res.Code, res.Body.String())
	}
	res = request("GET", fmt.Sprintf("/api/finding-owner-dispatch?task_id=%d", taskID), "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), "owner@example.invalid") {
		t.Fatal("task history", res.Code, res.Body.String())
	}
	res = request("GET", "/api/finding-owner-dispatch/9223372036854775807", "")
	if res.Code != 404 {
		t.Fatal("missing batch", res.Code)
	}
	res = request("GET", "/api/finding-owner-dispatch?task_id=-1", "")
	if res.Code != 400 {
		t.Fatal("invalid history filter", res.Code)
	}
	if err = pg.SetBool("notify_enabled", false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pg.SetBool("notify_enabled", true) })
	res = request("POST", fmt.Sprintf("/api/finding-owner-dispatch/%d/retry", batch.ID), `{}`)
	if res.Code != 409 {
		t.Fatal("retry while disabled", res.Code, res.Body.String())
	}
}
