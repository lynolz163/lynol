package report

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lynolz163/lynol/db"
	"github.com/lynolz163/lynol/notify"
)

func TestHistoricalReportsDepartmentUsesOnlySealedEvidence(t *testing.T) {
	s, ctx := testStore(t)
	dep := testDepartment(t, s, ctx)
	filter := db.FindingMetricsFilter{DepartmentID: &dep}
	const first, last = "2020-01-06", "2020-01-19"
	_, err := s.DB.ExecContext(ctx, `WITH snaps AS (INSERT INTO report.daily_snapshot(day,generation,source_history_watermark,source_config_revision,stock_known,quality_known)
	SELECT day,1,1,1,day NOT IN ('2020-01-10'::date,'2020-01-12'::date),true FROM generate_series('2020-01-06'::date,'2020-01-19'::date,'1 day') day RETURNING id,day)
	INSERT INTO report.daily_snapshot_head(day,snapshot_id,sealed_at) SELECT day,id,CASE WHEN day <> '2020-01-15'::date THEN now() END FROM snaps`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO report.daily_vuln_stat(snapshot_id,department_id,severity,new_count)
	SELECT snapshot_id,$1,'high',3 FROM report.daily_snapshot_head WHERE day BETWEEN '2020-01-06' AND '2020-01-19'`, dep)
	if err != nil {
		t.Fatal(err)
	}
	var initialOutbox int
	var initialCursor time.Time
	if err = s.DB.QueryRowContext(ctx, `SELECT count(*), (SELECT pending_period FROM finding_report_schedules WHERE kind='weekly') FROM notification_events`).Scan(&initialOutbox, &initialCursor); err != nil {
		t.Fatal(err)
	}
	run := func(apply bool) []HistoricalReportResult {
		t.Helper()
		res, err := s.RecoverHistoricalReports(ctx, "weekly", first, last, filter, map[bool]string{true: "operating admin"}[apply], apply)
		if err != nil || len(res) != 2 {
			t.Fatalf("result %+v err %v", res, err)
		}
		return res
	}
	res := run(false)
	if res[0].Status != "eligible" || res[0].ReportID != 0 || len(res[0].MissingPreviousDays) != 7 || len(res[0].UnknownStockDays) != 2 || res[1].Status != "missing_snapshots" || len(res[1].MissingDays) != 1 || res[1].MissingDays[0] != "2020-01-15" {
		t.Fatalf("bad preview %+v", res)
	}
	if res = run(true); res[0].Status != "created" || res[1].ReportID != 0 {
		t.Fatalf("bad apply %+v", res)
	}
	id := res[0].ReportID
	pg := &db.DB{DB: s.DB}
	r, err := pg.GetFindingReport(ctx, id)
	if err != nil || r == nil || r.Current.Summary.New != 21 || r.Current.StockKnown || r.Previous != nil || len(r.SourceSnapshotIDs) != 7 || r.DeliveryState != "historical_recovery" {
		t.Fatalf("bad report %+v err=%v", r, err)
	}
	if res = run(true); res[0].ReportID != id || res[0].Status != "existing" {
		t.Fatalf("second apply %+v", res)
	}
	zero := int64(0)
	unassigned, err := s.RecoverHistoricalReports(ctx, "weekly", first, "2020-01-12", db.FindingMetricsFilter{DepartmentID: &zero}, "admin", true)
	if err != nil || len(unassigned) != 1 || unassigned[0].ReportID == id || unassigned[0].ReportID == 0 {
		t.Fatalf("unassigned did not retain its own report: %+v %v", unassigned, err)
	}
	withoutDep, err := pg.GetFindingReport(ctx, unassigned[0].ReportID)
	if err != nil || withoutDep.DepartmentID != nil || withoutDep.Filter.DepartmentID == nil || *withoutDep.Filter.DepartmentID != 0 {
		t.Fatalf("unassigned became global: %+v %v", withoutDep, err)
	}
	at, _ := time.ParseInLocation(time.DateOnly, "2020-01-13", db.FindingMetricsLocation)
	if scheduled, _, err := s.ExistingReport(ctx, "weekly", at, filter); err != nil || scheduled != 0 {
		t.Fatalf("archival copy took scheduled slot: %d %v", scheduled, err)
	}
	if _, err := s.QueueReport(ctx, id, notify.ReportContent{}); err == nil {
		t.Fatal("historical department report allowed delivery")
	}
	if err := pg.QueueFindingReport(ctx, id, 1, notify.ReportContent{}); err == nil {
		t.Fatal("historical report allowed legacy delivery")
	}
	var unchanged bool
	if err = s.DB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM notification_events)=$1 AND (SELECT pending_period FROM finding_report_schedules WHERE kind='weekly')=$2`, initialOutbox, initialCursor).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("queue or cursor changed %v", err)
	}
}

func TestHistoricalReportsLegacyGlobalAndExistingOriginal(t *testing.T) {
	s, ctx := testStore(t)
	const first, last = "2016-01-01", "2016-03-31"
	_, err := s.DB.ExecContext(ctx, `DELETE FROM finding_reports WHERE period_start BETWEEN '2016-01-01' AND '2016-03-31';
	DELETE FROM daily_vuln_stats WHERE day BETWEEN '2016-01-01' AND '2016-03-31';
	INSERT INTO finding_reports(kind,period_start,period_end,filter,current_payload,previous_payload) VALUES('monthly','2016-01-01','2016-01-31','{}','{"original":true}','{}');
	INSERT INTO daily_vuln_stats(day,generated_at,payload) SELECT day,now(),jsonb_build_object('day',day::date::text,'stock_known',true,'quality_known',true,'buckets',jsonb_build_array(jsonb_build_object('severity','high','new',2))) FROM generate_series('2016-01-01'::date,'2016-03-30'::date,'1 day') day`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.RecoverHistoricalReports(ctx, "monthly", first, last, db.FindingMetricsFilter{}, "admin", true)
	if err != nil || len(res) != 3 || res[0].Status != "existing" || res[1].Status != "created" || res[1].SnapshotSource != "daily_vuln_stats" || len(res[1].MissingPreviousDays) != 0 || res[2].Status != "missing_snapshots" || len(res[2].MissingDays) != 1 {
		t.Fatalf("legacy res %+v err %v", res, err)
	}
	r, err := (&db.DB{DB: s.DB}).GetFindingReport(ctx, res[1].ReportID)
	if err != nil || r == nil || r.Current.Summary.New != 58 || r.Previous.Summary.New != 62 || r.AttributionVersion != 0 || r.DepartmentID != nil {
		t.Fatalf("legacy report %+v err %v", r, err)
	}
	var meta struct {
		Actor  string
		Hashes map[string]string `json:"snapshot_sha256"`
	}
	if err = json.Unmarshal(r.DeliveryContext, &meta); err != nil || meta.Actor != "admin" || len(meta.Hashes) != 60 {
		t.Fatalf("legacy source %+v err %v", meta, err)
	}
	var kept bool
	if err = s.DB.QueryRowContext(ctx, `SELECT current_payload='{"original":true}'::jsonb FROM finding_reports WHERE id=$1`, res[0].ReportID).Scan(&kept); err != nil || !kept {
		t.Fatal("original report changed", err)
	}
	zero := int64(0)
	unassigned, err := s.RecoverHistoricalReports(ctx, "monthly", "2016-02-01", "2016-02-29", db.FindingMetricsFilter{DepartmentID: &zero}, "admin", true)
	if err != nil || len(unassigned) != 1 || len(unassigned[0].MissingDays) != 29 || unassigned[0].Status != "missing_snapshots" {
		t.Fatalf("legacy global attributed to unassigned: %+v err %v", unassigned, err)
	}
	if _, err = s.RecoverHistoricalReports(ctx, "weekly", "2016-02-02", "2016-02-07", db.FindingMetricsFilter{}, "admin", true); err == nil {
		t.Fatal("partial week accepted")
	}
}
