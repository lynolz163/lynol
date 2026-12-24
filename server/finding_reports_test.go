package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lynolz163/lynol/db"
	"github.com/lynolz163/lynol/internal/org"
	"github.com/google/uuid"
)

func TestFindingReportFullSLAAndQuality(t *testing.T) {
	report := &db.SavedFindingReport{Kind: "weekly", Current: &db.FindingMetricsReport{
		StockKnown: true, QualityKnown: true,
		Summary: db.FindingMetricBucket{SLAMet: 24, SLAClosed: 40, Open: 35, Overdue: 18,
			FirstRetestPassed: 28, FirstRetestTotal: 42, ReworkRounds: 12, VerifiedFixes: 40},
	}}
	content := strings.Join(findingReportContent(report).Lines, "\n")
	for _, want := range []string{"SLA 全量达标率 41.4%", "24 / 58", "已关闭口径 60.0%", "一次修复通过率 66.7%", "平均返工 0.30 轮"} {
		if !strings.Contains(content, want) {
			t.Fatalf("missing %q in %s", want, content)
		}
	}
	report.Current.StockKnown = false
	report.Current.QualityKnown = false
	content = strings.Join(findingReportContent(report).Lines, "\n")
	if strings.Contains(content, "全量达标率 41.4%") || !strings.Contains(content, "平均返工 0.30") || !strings.Contains(content, "已记录样本") {
		t.Fatalf("unknown stock/quality rendered as measured: %s", content)
	}
}

func TestFindingReportContentOmitsIncompleteComparison(t *testing.T) {
	at := time.Now()
	r := &db.SavedFindingReport{
		Current:  &db.FindingMetricsReport{GeneratedAt: &at, Summary: db.FindingMetricBucket{New: 6}},
		Previous: &db.FindingMetricsReport{GeneratedAt: &at, Summary: db.FindingMetricBucket{New: 2}},
	}
	for _, missing := range [][2]int{{1, 0}, {0, 2}, {0, 0}} {
		r.Current.DataQuality.MissingSnapshotDays = missing[0]
		r.Previous.DataQuality.MissingSnapshotDays = missing[1]
		line := findingReportContent(r).Lines[0]
		complete := missing == [2]int{}
		if strings.Contains(line, "较上期新增 +4") != complete ||
			!complete && !strings.Contains(line, fmt.Sprintf("本期缺少日快照 %d 天，上期缺少 %d 天", missing[0], missing[1])) {
			t.Fatalf("missing %v: %s", missing, line)
		}
	}
}

func TestGovernanceReportEndToEnd(t *testing.T) {
	if os.Getenv("LYNOL_PG_DSN") == "" {
		t.Skip("LYNOL_PG_DSN is required; no implicit production database")
	}
	f := newNotifyFixture(t)
	var body string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 8192))
		body = string(raw)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"errcode":0}`))
	}))
	t.Cleanup(receiver.Close)
	channelID := f.createChannel(t, map[string]any{"name": "治理报告测试", "kind": "wecom", "mode": "digest", "config": map[string]any{"webhook": receiver.URL}})
	bad := f.request("PUT", "/api/exploration/finding-report-schedules", `{"kind":"weekly","enabled":true,"weekday":1,"monthday":1,"hour":9,"minute":0,"channel_id":null,"filter":{}}`)
	if bad.Code != 400 {
		t.Fatalf("enabled without destination: %d", bad.Code)
	}
	change := func(kind string, id, revision int64, data any) org.ChangeResult {
		t.Helper()
		raw, _ := json.Marshal(data)
		result, err := org.New(f.pg.DB).Change(t.Context(), org.Command{Kind: kind, Action: "save", ID: id, Revision: revision, Data: raw, Scope: "all_open", ConfirmImpact: true, IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	department := org.Department{Name: "端到端部门-" + uuid.NewString(), Code: uuid.NewString(), Active: true, ChannelIDs: []int64{channelID}}
	created := change("department", 0, 0, department)
	department.ID = created.EntityID
	department.Revision = 1
	person := change("person", 0, 0, org.Person{Name: "端到端负责人", Email: uuid.NewString() + "@example.invalid", DepartmentID: &department.ID, Active: true})
	department.HeadID = &person.EntityID
	change("department", department.ID, department.Revision, department)
	// Both zero filters must survive in the JSON while absent organization
	// entities remain NULL. An all-scope report for the same period stays distinct.
	for _, scope := range []struct {
		fields    string
		jsonValue any
	}{{`,"business_line_id":0,"owner_id":0`, "0"}, {"", nil}} {
		manual := f.request("POST", "/api/exploration/finding-reports", fmt.Sprintf(`{"kind":"weekly","filter":{"department_id":%d%s}}`, department.ID, scope.fields))
		var generated struct{ ID int64 }
		if manual.Code != 200 || json.Unmarshal(manual.Body.Bytes(), &generated) != nil || generated.ID == 0 {
			t.Fatalf("manual generation for %q: %d %s", scope.fields, manual.Code, manual.Body.String())
		}
		var matches bool
		if err := f.pg.QueryRow(`SELECT business_line_id IS NULL AND owner_id IS NULL AND
		 (filter->'business_line_id' IS NOT DISTINCT FROM $2::jsonb) AND (filter->'owner_id' IS NOT DISTINCT FROM $2::jsonb)
		 FROM finding_reports WHERE id=$1`, generated.ID, scope.jsonValue).Scan(&matches); err != nil || !matches {
			t.Fatalf("manual report lost filter %q: matches=%t err=%v", scope.fields, matches, err)
		}
	}
	schedule := fmt.Sprintf(`{"kind":"weekly","enabled":true,"weekday":1,"monthday":1,"hour":9,"minute":0,"scope_mode":"departments","department_ids":[%d],"filter":{"severity":"","business_line_id":0,"owner_id":0}}`, department.ID)
	saved := f.request("PUT", "/api/exploration/finding-report-schedules", schedule)
	if saved.Code != 200 {
		t.Fatalf("save schedule: %d %s", saved.Code, saved.Body.String())
	}
	t.Cleanup(func() {
		f.pg.Exec(`UPDATE finding_report_schedules SET enabled=false,channel_id=NULL,org_department_ids='{}',org_scope_mode='legacy' WHERE kind='weekly'`)
	})
	monday := time.Date(2026, 11, 23, 9, 0, 0, 0, db.FindingMetricsLocation)
	var matches bool
	if err := f.pg.QueryRow(`SELECT org_business_line_id IS NULL AND org_owner_id IS NULL AND
		filter @> '{"business_line_id":0,"owner_id":0}'::jsonb FROM finding_report_schedules WHERE kind='weekly'`).Scan(&matches); err != nil || !matches {
		t.Fatalf("saved plan lost scope: matches=%t err=%v", matches, err)
	}
	var activated time.Time
	if err := f.pg.QueryRow(`SELECT pending_period FROM finding_report_schedules WHERE kind='weekly'`).Scan(&activated); err != nil {
		t.Fatal(err)
	}
	priorWeek := activated.AddDate(0, 0, -7)
	if err := f.n.s.generateDueFindingReports(t.Context(), priorWeek); err != nil {
		t.Fatal(err)
	}
	var retroactive int
	if err := f.pg.QueryRow(`SELECT count(*) FROM finding_reports WHERE department_id=$1 AND event_id IS NOT NULL`, department.ID).Scan(&retroactive); err != nil || retroactive != 0 {
		t.Fatalf("new plan queued reports before activation: count=%d err=%v", retroactive, err)
	}
	// Align the persisted activation with the scheduler's simulated clock.
	if _, err := f.pg.Exec(`UPDATE finding_report_schedules SET pending_period=$1 WHERE kind='weekly'`, monday); err != nil {
		t.Fatal(err)
	}
	if err := f.n.s.generateDueFindingReports(t.Context(), monday); err != nil {
		t.Fatal(err)
	}
	var snapshotsBefore, snapshotsAfter int64
	if err := f.pg.QueryRow(`SELECT count(*) FROM report.daily_snapshot`).Scan(&snapshotsBefore); err != nil {
		t.Fatal(err)
	}
	for _, later := range []time.Time{monday.Add(time.Minute), monday.Add(time.Hour)} {
		if err := f.n.s.generateDueFindingReports(t.Context(), later); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.pg.QueryRow(`SELECT count(*) FROM report.daily_snapshot`).Scan(&snapshotsAfter); err != nil || snapshotsAfter != snapshotsBefore {
		t.Fatalf("already queued department report regenerated daily snapshots: before=%d after=%d err=%v", snapshotsBefore, snapshotsAfter, err)
	}
	monthly := fmt.Sprintf(`{"kind":"monthly","enabled":true,"weekday":1,"monthday":1,"hour":9,"minute":0,"scope_mode":"departments","department_ids":[%d],"filter":{"severity":""}}`, department.ID)
	if response := f.request("PUT", "/api/exploration/finding-report-schedules", monthly); response.Code != 200 {
		t.Fatalf("save monthly schedule: %d %s", response.Code, response.Body.String())
	}
	t.Cleanup(func() {
		f.pg.Exec(`UPDATE finding_report_schedules SET enabled=false,channel_id=NULL,org_department_ids='{}',org_scope_mode='legacy' WHERE kind='monthly'`)
	})
	if _, err := f.pg.Exec(`UPDATE finding_report_schedules SET pending_period=$1 WHERE kind='monthly'`, monday); err != nil {
		t.Fatal(err)
	}
	if err := f.n.s.generateDueFindingReports(t.Context(), monday); err != nil {
		t.Fatal(err)
	}
	if err := f.pg.QueryRow(`SELECT count(*) FROM report.daily_snapshot`).Scan(&snapshotsBefore); err != nil {
		t.Fatal(err)
	}
	if err := f.n.s.generateDueFindingReports(t.Context(), monday.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := f.pg.QueryRow(`SELECT count(*) FROM report.daily_snapshot`).Scan(&snapshotsAfter); err != nil || snapshotsAfter != snapshotsBefore {
		t.Fatalf("already queued monthly report regenerated daily snapshots: before=%d after=%d err=%v", snapshotsBefore, snapshotsAfter, err)
	}
	var id, eventID int64
	if err := f.pg.QueryRow(`SELECT id,event_id FROM finding_reports WHERE kind='weekly' AND period_start='2026-11-16' AND attribution_version=1 AND department_id=$1 AND (filter->>'department_id')::bigint=$1 AND filter @> '{"business_line_id":0,"owner_id":0}'::jsonb`, department.ID).Scan(&id, &eventID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.pg.Exec(`DELETE FROM finding_reports WHERE id=$1`, id) })
	var deliveries int
	if err := f.pg.QueryRow(`SELECT count(*) FROM notification_deliveries WHERE event_id=$1`, eventID).Scan(&deliveries); err != nil || deliveries != 1 {
		t.Fatalf("scheduler duplicated report: %d %v", deliveries, err)
	}
	f.n.stepRealtime(t.Context(), f.channel(t, channelID), 1, "https://lynol.example.test")
	var sent struct {
		Markdown struct {
			Content string `json:"content"`
		} `json:"markdown"`
	}
	if err := json.Unmarshal([]byte(body), &sent); err != nil || !strings.Contains(sent.Markdown.Content, "漏洞治理周报") || !strings.Contains(sent.Markdown.Content, fmt.Sprintf("/remediation-report?id=%d", id)) {
		t.Fatalf("report not delivered correctly: %s %v", body, err)
	}
	detail := f.request("GET", fmt.Sprintf("/api/exploration/finding-reports/%d", id), "")
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), `"delivery_state":"sent"`) {
		t.Fatalf("delivery outcome absent: %d %s", detail.Code, detail.Body.String())
	}

	// Set both plans just before their due times and restart after multiple
	// calendar boundaries. The periods use each scheduled time, not restart time.
	for _, kind := range []string{"weekly", "monthly"} {
		plan := fmt.Sprintf(`{"kind":"%s","enabled":true,"weekday":7,"monthday":28,"hour":23,"minute":59,"scope_mode":"departments","department_ids":[%d],"filter":{"severity":"high"}}`, kind, department.ID)
		if response := f.request("PUT", "/api/exploration/finding-report-schedules", plan); response.Code != 200 {
			t.Fatalf("configure catch-up: %d %s", response.Code, response.Body.String())
		}
	}
	before := time.Date(2026, 11, 28, 23, 58, 0, 0, db.FindingMetricsLocation)
	if _, err := f.pg.Exec(`UPDATE finding_report_schedules SET pending_period=$1`, before); err != nil {
		t.Fatal(err)
	}
	restarted := time.Date(2027, 1, 1, 0, 1, 0, 0, db.FindingMetricsLocation)
	for _, at := range []time.Time{before, restarted, restarted.Add(time.Minute)} {
		if err := f.n.s.generateDueFindingReports(t.Context(), at); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ kind, periods string }{
		{"weekly", "2026-11-16,2026-11-23,2026-11-30,2026-12-07,2026-12-14"},
		{"monthly", "2026-10-01,2026-11-01"},
	} {
		var periods string
		if err := f.pg.QueryRow(`SELECT COALESCE(string_agg(r.period_start::text,',' ORDER BY r.period_start),'')
			FROM finding_reports r JOIN notification_deliveries d ON d.event_id=r.event_id
			WHERE r.kind=$1 AND r.department_id=$2 AND r.filter->>'severity'='high'`, test.kind, department.ID).Scan(&periods); err != nil || periods != test.periods {
			t.Fatalf("%s scheduled periods/deliveries=%s want=%s err=%v", test.kind, periods, test.periods, err)
		}
	}
}

func TestFindingReportHistoryFiltersBeforePagination(t *testing.T) {
	if os.Getenv("LYNOL_PG_DSN") == "" {
		t.Skip("requires isolated LYNOL_PG_DSN")
	}
	f := newNotifyFixture(t)
	fixture := uuid.NewString()
	t.Cleanup(func() { f.pg.Exec(`DELETE FROM finding_reports WHERE filter->>'fixture'=$1`, fixture) })
	var monthly int64
	if err := f.pg.QueryRow(`INSERT INTO finding_reports(kind,period_start,period_end,filter,current_payload,previous_payload)
		VALUES('monthly','2000-01-01','2000-01-31',jsonb_build_object('fixture',$1::text),'{}','{}') RETURNING id`, fixture).Scan(&monthly); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pg.Exec(`INSERT INTO finding_reports(kind,period_start,period_end,filter,current_payload,previous_payload)
		SELECT 'weekly',date '2000-01-03'+i*7,date '2000-01-09'+i*7,jsonb_build_object('fixture',$1::text),'{}','{}' FROM generate_series(1,50) i`, fixture); err != nil {
		t.Fatal(err)
	}
	read := func(query string) db.FindingReportPage {
		t.Helper()
		r := f.request("GET", "/api/exploration/finding-reports"+query, "")
		var page db.FindingReportPage
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &page) != nil {
			t.Fatalf("history %q: %d %s", query, r.Code, r.Body.String())
		}
		return page
	}
	first, second := read(""), read("?page=2")
	if len(first.Items) != 50 || first.Items[49].ID <= monthly || len(second.Items) == 0 || second.Items[0].ID != monthly {
		t.Fatalf("default pages missed boundary: monthly=%d totals=%d/%d", monthly, first.Total, second.Total)
	}
	filtered := read("?kind=monthly&page_size=1")
	if len(filtered.Items) != 1 || filtered.Items[0].ID != monthly || filtered.Total != first.Total-read("?kind=weekly").Total {
		t.Fatalf("monthly report hidden behind weekly reports: monthly=%d result=%+v", monthly, filtered)
	}
}
