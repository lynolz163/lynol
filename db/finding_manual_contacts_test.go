package db

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestFindingManualContactHistoryIsolationAndClear(t *testing.T) {
	d := taskDispatchDB(t)
	ctx := t.Context()
	id := taskDispatchFinding(t, d, 0, FindingPending, time.Now())
	other := taskDispatchFinding(t, d, 0, FindingConfirmed, time.Now())
	var unchangedBefore string
	unchangedSQL := `SELECT concat_ws(':',
 (SELECT md5(COALESCE(string_agg(to_jsonb(f)::text,',' ORDER BY id),'')) FROM findings f),
 (SELECT md5(COALESCE(string_agg(to_jsonb(h)::text,',' ORDER BY id),'')) FROM finding_history h WHERE kind<>'manual_contact_changed'),
 (SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,',' ORDER BY id),'')) FROM org.asset_ownership a),
 (SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,',' ORDER BY id),'')) FROM org.business_line_owner_history a),
 (SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,',' ORDER BY id),'')) FROM org.department_head_history a),
 (SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,',' ORDER BY id),'')) FROM finding_reports a),
 (SELECT count(*) FROM notification_events),(SELECT count(*) FROM notification_deliveries))`
	if err := d.QueryRow(unchangedSQL).Scan(&unchangedBefore); err != nil {
		t.Fatal(err)
	}
	empty, err := d.GetFindingManualContact(ctx, id)
	if err != nil || empty.Name != "" || empty.Email != "" || empty.UpdatedAt != nil {
		t.Fatalf("empty contact %+v: %v", empty, err)
	}
	if _, err := d.SetFindingManualContact(ctx, id, "", ""); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM finding_manual_contacts WHERE finding_id=$1`, id).Scan(&count); err != nil || count != 0 {
		t.Fatalf("empty no-op wrote contact: %d %v", count, err)
	}
	first, err := d.SetFindingManualContact(ctx, id, "张三", "zhang@example.invalid")
	if err != nil || first.Name != "张三" || first.Email != "zhang@example.invalid" || first.UpdatedAt == nil {
		t.Fatalf("first contact %+v: %v", first, err)
	}
	repeat, err := d.SetFindingManualContact(ctx, id, first.Name, first.Email)
	if err != nil || repeat.UpdatedAt == nil || !repeat.UpdatedAt.Equal(*first.UpdatedAt) {
		t.Fatalf("no-op changed updated_at: %+v %v", repeat, err)
	}
	second, err := d.SetFindingManualContact(ctx, id, "李四", "li@example.invalid")
	if err != nil || second.UpdatedAt == nil {
		t.Fatal(second, err)
	}
	cleared, err := d.SetFindingManualContact(ctx, id, "", "")
	if err != nil || cleared.Name != "" || cleared.Email != "" || cleared.UpdatedAt == nil {
		t.Fatalf("clear %+v: %v", cleared, err)
	}
	actual, err := d.GetFindingManualContact(ctx, id)
	if err != nil || actual.Name != "" || actual.Email != "" || !actual.UpdatedAt.Equal(*cleared.UpdatedAt) {
		t.Fatal("saved clear not returned", actual, err)
	}
	otherContact, err := d.GetFindingManualContact(ctx, other)
	if err != nil || otherContact.Name != "" || otherContact.UpdatedAt != nil {
		t.Fatal("changed another finding", otherContact, err)
	}
	rows, err := d.Query(`SELECT actor,occurred_at,metadata FROM finding_history WHERE finding_id=$1 AND kind='manual_contact_changed' ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	wants := []map[string]string{
		{"old_name": "", "name": "张三", "old_email": "", "email": "zhang@example.invalid"},
		{"old_name": "张三", "name": "李四", "old_email": "zhang@example.invalid", "email": "li@example.invalid"},
		{"old_name": "李四", "name": "", "old_email": "li@example.invalid", "email": ""},
	}
	index := 0
	for rows.Next() {
		var actor string
		var at time.Time
		var raw []byte
		if err = rows.Scan(&actor, &at, &raw); err != nil {
			t.Fatal(err)
		}
		if index >= len(wants) || actor != "ARTEX 管理员" {
			t.Fatalf("unexpected audit row %d %s", index, actor)
		}
		var metadata map[string]string
		if err = json.Unmarshal(raw, &metadata); err != nil {
			t.Fatal(err)
		}
		for key, want := range wants[index] {
			if metadata[key] != want {
				t.Fatalf("audit %d %s = %q want %q", index, key, metadata[key], want)
			}
		}
		index++
	}
	if err = rows.Err(); err != nil || index != 3 {
		t.Fatalf("audit row count=%d error=%v", index, err)
	}
	rows.Close()
	var unchangedAfter string
	if err = d.QueryRow(unchangedSQL).Scan(&unchangedAfter); err != nil || unchangedBefore != unchangedAfter {
		t.Fatalf("contact changed findings/ownership/other history/reports/notifications: %v", err)
	}
}

func TestFindingManualContactSchemaRepeatAndDelete(t *testing.T) {
	d := taskDispatchDB(t)
	id := taskDispatchFinding(t, d, 0, FindingPending, time.Now())
	if _, err := d.SetFindingManualContact(t.Context(), id, "回归验证", "qa@example.invalid"); err != nil {
		t.Fatal(err)
	}
	// Application startup repeats the schema; existing contact details must survive.
	reopened, err := Open(testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.GetFindingManualContact(t.Context(), id)
	if err != nil || got.Name != "回归验证" || got.Email != "qa@example.invalid" {
		t.Fatal(got, err)
	}
	if _, err = d.DeleteFinding(id); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = d.QueryRow(`SELECT count(*) FROM finding_manual_contacts WHERE finding_id=$1`, id).Scan(&count); err != nil || count != 0 {
		t.Fatal("delete did not cascade", count, err)
	}
	if _, err = d.GetFindingManualContact(t.Context(), id); !errors.Is(err, ErrFindingNotFound) {
		t.Fatal("deleted finding read accepted", err)
	}
	if _, err = d.SetFindingManualContact(t.Context(), id, "不存在", ""); !errors.Is(err, ErrFindingNotFound) {
		t.Fatal("deleted finding write accepted", err)
	}
}
