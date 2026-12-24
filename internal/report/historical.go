package report

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lynolz163/lynol/db"
)

type HistoricalReportResult struct {
	From                     string   `json:"from"`
	To                       string   `json:"to"`
	Status                   string   `json:"status"`
	ReportID                 int64    `json:"report_id,omitempty"`
	SnapshotSource           string   `json:"snapshot_source,omitempty"`
	MissingDays              []string `json:"missing_days,omitempty"`
	MissingPreviousDays      []string `json:"missing_previous_days,omitempty"`
	UnknownStockDays         []string `json:"unknown_stock_days,omitempty"`
	UnknownPreviousStockDays []string `json:"unknown_previous_stock_days,omitempty"`
}

// RecoverHistoricalReports uses an operator-selected period and scope. The old
// schedule row was overwritten on edit; its current values cannot establish a
// past obligation to generate or send a particular report.
func (s *Store) RecoverHistoricalReports(ctx context.Context, kind, from, to string, filter db.FindingMetricsFilter, actor string, apply bool) ([]HistoricalReportResult, error) {
	if kind != "weekly" && kind != "monthly" {
		return nil, fmt.Errorf("请选择 weekly 或 monthly")
	}
	actor = strings.TrimSpace(actor)
	if apply && actor == "" {
		return nil, fmt.Errorf("请指定补录操作人")
	}
	if err := ValidateFilter(filter); err != nil {
		return nil, err
	}
	start, err := time.ParseInLocation(time.DateOnly, from, db.FindingMetricsLocation)
	if err != nil {
		return nil, fmt.Errorf("起始日期需为 YYYY-MM-DD")
	}
	end, err := time.ParseInLocation(time.DateOnly, to, db.FindingMetricsLocation)
	if err != nil || end.Before(start) || !end.Before(date(time.Now())) {
		return nil, fmt.Errorf("请选择已结束的历史日期范围")
	}
	if kind == "weekly" && (start.Weekday() != time.Monday || end.Weekday() != time.Sunday) ||
		kind == "monthly" && (start.Day() != 1 || end.AddDate(0, 0, 1).Day() != 1) {
		return nil, fmt.Errorf("周报起止日期需为周一至周日，月报需为月初至月末")
	}
	var valid bool
	if err = s.DB.QueryRowContext(ctx, `SELECT (COALESCE($1::bigint,0)=0 OR EXISTS(SELECT 1 FROM org.department WHERE id=$1))
	AND (COALESCE($2::bigint,0)=0 OR EXISTS(SELECT 1 FROM org.business_line WHERE id=$2))
	AND (COALESCE($3::bigint,0)=0 OR EXISTS(SELECT 1 FROM org.app_user WHERE id=$3))`, filter.DepartmentID, filter.BusinessLineID, filter.OwnerID).Scan(&valid); err != nil {
		return nil, err
	}
	if !valid {
		return nil, fmt.Errorf("指定的部门、业务线或负责人编号不存在")
	}

	filter.AttributionVersion = 0
	filterJSON := jsonValue(filter)
	out := []HistoricalReportResult{}
	for day := start; !day.After(end); {
		next := day.AddDate(0, 0, 7)
		if kind == "monthly" {
			next = day.AddDate(0, 1, 0)
		}
		begin, finish, prevFrom, prevTo := db.FindingReportPeriod(kind, next)
		item := HistoricalReportResult{From: begin.Format(time.DateOnly), To: finish.Format(time.DateOnly)}
		// Old and current report encoders can omit the attribution version or
		// unused fields. Compare the actual scope, including 0 versus absent.
		existing := func() (int64, error) {
			var id int64
			err := s.DB.QueryRowContext(ctx, `SELECT id FROM finding_reports WHERE kind=$1 AND period_start=$2::date AND
			(('{"severity":"","business_line":"","assignee":""}'::jsonb || jsonb_strip_nulls(filter)) - 'attribution_version' - 'report_source')=$3::jsonb ORDER BY id LIMIT 1`, kind, item.From, filterJSON).Scan(&id)
			return id, err
		}
		id, err := existing()
		if err == nil {
			item.Status = "existing"
			item.ReportID = id
			out = append(out, item)
			day = next
			continue
		}
		if err != sql.ErrNoRows {
			return out, err
		}
		current, err := s.snapshotMetrics(ctx, item.From, item.To, filter, true)
		if err != nil {
			return out, err
		}
		item.MissingDays, item.UnknownStockDays = reportCoverage(begin, finish, current)
		item.SnapshotSource = "report.daily_snapshot"
		var previous db.FindingMetricsReport
		var hashes map[string]string
		version := 1
		basis := "event_snapshot_v1"
		if len(item.MissingDays) > 0 && filter.DepartmentID == nil && filter.BusinessLineID == nil && filter.OwnerID == nil {
			// Legacy snapshots have named lines/owners and no department ID.
			// They can establish global figures, never a department's figures.
			legacy, legacyHashes, err := s.legacyReportMetrics(ctx, begin, finish, filter)
			if err != nil {
				return out, err
			}
			if gaps, unknown := reportCoverage(begin, finish, legacy); len(gaps) < len(item.MissingDays) {
				current, hashes, item.MissingDays, item.UnknownStockDays = legacy, legacyHashes, gaps, unknown
				item.SnapshotSource = "daily_vuln_stats"
				version, basis = 0, "legacy"
			}
		}
		if len(item.MissingDays) > 0 {
			item.Status = "missing_snapshots"
			out = append(out, item)
			day = next
			continue
		}
		if version == 0 {
			var priorHashes map[string]string
			previous, priorHashes, err = s.legacyReportMetrics(ctx, prevFrom, prevTo, filter)
			for day, h := range priorHashes {
				hashes[day] = h
			}
		} else {
			previous, err = s.snapshotMetrics(ctx, prevFrom.Format(time.DateOnly), prevTo.Format(time.DateOnly), filter, true)
		}
		if err != nil {
			return out, err
		}
		item.MissingPreviousDays, item.UnknownPreviousStockDays = reportCoverage(prevFrom, prevTo, previous)
		item.Status = "eligible"
		if apply {
			ids := append([]int64{}, current.SnapshotIDs...)
			prior := "null"
			message := fmt.Sprintf("历史补录（%s）· 按指定范围从日快照生成，仅供查阅", actor)
			if len(item.UnknownStockDays) > 0 {
				message += fmt.Sprintf(" · 本期 %d 天存量未知，新增及关闭仅计已登记事件", len(item.UnknownStockDays))
			}
			if len(item.MissingPreviousDays) == 0 && len(item.UnknownPreviousStockDays) == 0 && len(item.UnknownStockDays) == 0 {
				prior = jsonValue(previous)
				ids = append(ids, previous.SnapshotIDs...)
			} else {
				message += fmt.Sprintf(" · 上期缺快照 %d 天、存量未知 %d 天，省略期间对比", len(item.MissingPreviousDays), len(item.UnknownPreviousStockDays))
			}
			metadata := map[string]any{"state": "historical_recovery", "source": "operator_selected", "actor": actor, "snapshot_source": item.SnapshotSource, "message": message, "missing_previous_days": item.MissingPreviousDays, "unknown_stock_days": item.UnknownStockDays, "unknown_previous_stock_days": item.UnknownPreviousStockDays}
			if len(hashes) > 0 {
				metadata["snapshot_sha256"] = hashes
			}
			// A separate identity keeps this archival copy out of future
			// scheduled delivery, even when a schedule has not reached it yet.
			err = s.DB.QueryRowContext(ctx, `INSERT INTO finding_reports(kind,period_start,period_end,filter,current_payload,previous_payload,attribution_version,department_id,business_line_id,owner_id,attribution_basis,source_snapshot_ids,delivery_context)
			VALUES($1,$2,$3,$4::jsonb || '{"report_source":"historical_recovery"}'::jsonb,$5,$6,$7,NULLIF($8::bigint,0),NULLIF($9::bigint,0),NULLIF($10::bigint,0),$11,$12,$13)
			ON CONFLICT(kind,period_start,filter) DO NOTHING RETURNING id`, kind, item.From, item.To, filterJSON, jsonValue(current), prior, version, filter.DepartmentID, filter.BusinessLineID, filter.OwnerID, basis, ids, jsonValue(metadata)).Scan(&item.ReportID)
			item.Status = "created"
			if err == sql.ErrNoRows {
				item.ReportID, err = existing()
				item.Status = "existing"
			}
			if err != nil {
				return out, err
			}
		}
		out = append(out, item)
		day = next
	}
	return out, nil
}

func reportCoverage(from, to time.Time, metrics db.FindingMetricsReport) (missing, unknown []string) {
	known := map[string]bool{}
	for _, point := range metrics.Trend {
		known[point.Day] = point.Open != nil
	}
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		if stockKnown, exists := known[key]; !exists {
			missing = append(missing, key)
		} else if !stockKnown {
			unknown = append(unknown, key)
		}
	}
	return missing, unknown
}

func (s *Store) legacyReportMetrics(ctx context.Context, from, to time.Time, f db.FindingMetricsFilter) (db.FindingMetricsReport, map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT day::text,payload FROM daily_vuln_stats WHERE day BETWEEN $1::date AND $2::date AND attribution_version=0 ORDER BY day`, from.Format(time.DateOnly), to.Format(time.DateOnly))
	if err != nil {
		return db.FindingMetricsReport{}, nil, err
	}
	defer rows.Close()
	var days []db.FindingDailySnapshot
	hashes := map[string]string{}
	for rows.Next() {
		var day string
		var raw []byte
		var snap db.FindingDailySnapshot
		if err := rows.Scan(&day, &raw); err != nil {
			return db.FindingMetricsReport{}, nil, err
		}
		if err := json.Unmarshal(raw, &snap); err != nil {
			return db.FindingMetricsReport{}, nil, err
		}
		if snap.Day != day {
			return db.FindingMetricsReport{}, nil, fmt.Errorf("%s 的旧快照日期与载荷不一致", day)
		}
		days = append(days, snap)
		hashes[day] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	if err := rows.Err(); err != nil {
		return db.FindingMetricsReport{}, nil, err
	}
	result := db.SummarizeFindingMetrics(days, f)
	missing, unknown := reportCoverage(from, to, result)
	result.DataQuality.MissingSnapshotDays = len(missing) + len(unknown)
	return result, hashes, nil
}
