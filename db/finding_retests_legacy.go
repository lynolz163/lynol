package db

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Versions 1–3 archived findings without their retest rows. Read surviving
// evidence in place: a historical projection must never become runnable.
const legacyRetestEventsFrom = `FROM finding_history h WHERE h.finding_id=$1::bigint
 AND h.kind IN ('retest_requested','retest_started','retest_completed')
 AND h.event_key='retest:' || (h.metadata->>'retest_id') || ':' || h.kind
 AND NOT EXISTS(SELECT 1 FROM finding_retests r WHERE r.finding_id=h.finding_id AND r.id::text=h.metadata->>'retest_id')`

// CreateFindingRetest creates the conversation and its first user activity in
// the same transaction, with a finding-specific summary. Titles are editable.
const legacyRetestSeedsFrom = `FROM conversation_activities a JOIN conversations c ON c.id=a.conversation_id
 WHERE a.kind='user' AND a.worker='retester' AND a.summary='请复测漏洞 #' || ($1::bigint)::text
 AND c.agent_key='retester' AND a.created_at=c.created_at
 AND a.id=(SELECT min(first.id) FROM conversation_activities first WHERE first.conversation_id=c.id)
 AND NOT EXISTS(SELECT 1 FROM finding_retests r WHERE r.conversation_id=c.id)`

func (d *DB) legacyRetestRounds(ctx context.Context, findingID int64) ([]*FindingRetest, error) {
	rows, err := d.QueryContext(ctx, `SELECT h.kind,h.occurred_at,h.metadata `+legacyRetestEventsFrom+` ORDER BY h.id`, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	journal := map[int64]*FindingRetest{}
	for rows.Next() {
		var kind string
		var at time.Time
		var raw []byte
		if err := rows.Scan(&kind, &at, &raw); err != nil {
			return nil, err
		}
		var e struct {
			ID              int64 `json:"retest_id"`
			Status, Verdict string
			RequestedAt     *time.Time `json:"requested_at"`
		}
		if json.Unmarshal(raw, &e) != nil || e.ID <= 0 {
			continue
		}
		r := journal[e.ID]
		if r == nil {
			r = &FindingRetest{ID: e.ID, FindingID: findingID, Status: "historical", RecoverySource: "journal"}
			journal[e.ID] = r
		}
		switch kind {
		case "retest_requested":
			r.CreatedAt = &at
		case "retest_started":
			r.StartedAt = &at
		case "retest_completed":
			r.FinishedAt = &at
			if r.CreatedAt == nil {
				r.CreatedAt = e.RequestedAt
			}
			if e.Status == "completed" || e.Status == "failed" || e.Status == "stopped" {
				r.Status = e.Status
				r.Verdict = e.Verdict
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	seeds, err := d.QueryContext(ctx, `SELECT c.id,c.created_at,a.detail `+legacyRetestSeedsFrom+` ORDER BY c.id`, findingID)
	if err != nil {
		return nil, err
	}
	defer seeds.Close()
	var sessions []*FindingRetest
	for seeds.Next() {
		var id int64
		var at time.Time
		var initial string
		if err := seeds.Scan(&id, &at, &initial); err != nil {
			return nil, err
		}
		r := &FindingRetest{FindingID: findingID, ConversationID: &id, CreatedAt: &at, Status: "historical", RecoverySource: "conversation"}
		prompt := r.InitialMessage()
		if initial != prompt {
			notes, ok := strings.CutPrefix(initial, prompt+"\n\n本次复测补充说明：\n")
			if !ok {
				continue
			}
			r.Notes = notes
		}
		sessions = append(sessions, r)
	}
	if err := seeds.Err(); err != nil {
		return nil, err
	}

	out := make([]*FindingRetest, 0, len(journal)+len(sessions))
	for _, j := range journal {
		out = append(out, j)
	}
	for _, r := range sessions {
		if err := d.readLegacyRetestTranscript(ctx, r); err != nil {
			return nil, err
		}
		j := journal[r.ID]
		if j == nil && r.ID == 0 {
			// Both original rows have the transaction's now(). Multiple
			// candidates at the same timestamp cannot be paired by time.
			for _, candidate := range journal {
				if candidate.CreatedAt != nil && candidate.CreatedAt.Equal(*r.CreatedAt) {
					if j != nil {
						j = nil
						break
					}
					j = candidate
				}
			}
			if j != nil {
				for _, other := range sessions {
					if other != r && other.CreatedAt.Equal(*r.CreatedAt) {
						j = nil
						break
					}
				}
			}
		}
		if j == nil {
			if r.Status == "historical" {
				r.Verdict, r.Summary, r.Evidence = "", "", ""
			}
			out = append(out, r)
			continue
		}
		if j.ConversationID != nil || (j.CreatedAt != nil && !j.CreatedAt.Equal(*r.CreatedAt)) {
			continue
		}
		j.RecoverySource = "journal_conversation"
		j.ConversationID, j.Notes = r.ConversationID, r.Notes
		if j.CreatedAt == nil {
			j.CreatedAt = r.CreatedAt
		}
		if j.StartedAt == nil {
			j.StartedAt = r.StartedAt
		}
		if j.FinishedAt == nil && r.FinishedAt != nil {
			j.FinishedAt, j.Status, j.Verdict = r.FinishedAt, r.Status, r.Verdict
		}
		if j.Status == r.Status && j.FinishedAt != nil && r.FinishedAt != nil && j.FinishedAt.Equal(*r.FinishedAt) {
			j.Error = r.Error
		}
		if j.Status == "completed" && j.Verdict == r.Verdict {
			j.Summary, j.Evidence = r.Summary, r.Evidence
		}
	}
	return out, nil
}

// Only the built-in context result binds a persisted retest ID. A submitted
// result alone never proves the conversation ended successfully.
func (d *DB) readLegacyRetestTranscript(ctx context.Context, r *FindingRetest) error {
	rows, err := d.QueryContext(ctx, `SELECT kind,tool,COALESCE(tool_use_id,''),COALESCE(detail,'') FROM conversation_activities
		WHERE conversation_id=$1 AND NOT is_error AND tool IN ('get_finding_retest_context','record_finding_retest_result')
		AND kind IN ('tool_result','tool_use') ORDER BY id`, *r.ConversationID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type submission struct{ Verdict, Summary, Evidence string }
	pending := map[string]submission{}
	var accepted submission
	for rows.Next() {
		var kind, tool, call, detail string
		if err := rows.Scan(&kind, &tool, &call, &detail); err != nil {
			return err
		}
		if tool == "get_finding_retest_context" && kind == "tool_result" {
			var body struct{ Retest FindingRetest }
			if json.Unmarshal([]byte(detail), &body) != nil {
				continue
			}
			x := body.Retest
			if x.ID <= 0 || x.FindingID != r.FindingID || x.ConversationID == nil || *x.ConversationID != *r.ConversationID || x.CreatedAt == nil || !x.CreatedAt.Equal(*r.CreatedAt) {
				continue
			}
			if r.ID != 0 && r.ID != x.ID {
				continue
			}
			r.ID = x.ID
			if x.StartedAt != nil {
				r.StartedAt = x.StartedAt
			}
			if x.FinishedAt != nil && (x.Status == "completed" || x.Status == "failed" || x.Status == "stopped") {
				r.FinishedAt, r.Status, r.Verdict, r.Summary, r.Evidence, r.Error = x.FinishedAt, x.Status, x.Verdict, x.Summary, x.Evidence, x.Error
			}
		}
		if tool != "record_finding_retest_result" || call == "" {
			continue
		}
		if kind == "tool_use" {
			var in submission
			if json.Unmarshal([]byte(detail), &in) == nil {
				pending[call] = in
			}
		} else if in, ok := pending[call]; ok {
			delete(pending, call)
			var result struct {
				Saved   bool
				Verdict string
			}
			if json.Unmarshal([]byte(detail), &result) == nil && result.Saved && result.Verdict == in.Verdict && in.Verdict != "" {
				accepted = in
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if accepted.Verdict != "" && (r.Verdict == "" || r.Verdict == accepted.Verdict) {
		r.Verdict, r.Summary, r.Evidence = accepted.Verdict, strings.TrimSpace(accepted.Summary), strings.TrimSpace(accepted.Evidence)
	}
	return nil
}

func orderRetestRounds(rounds []*FindingRetest) {
	stamp := func(r *FindingRetest) time.Time {
		for _, t := range []*time.Time{r.CreatedAt, r.StartedAt, r.FinishedAt} {
			if t != nil {
				return *t
			}
		}
		return time.Time{}
	}
	sort.SliceStable(rounds, func(i, j int) bool {
		a, b := stamp(rounds[i]), stamp(rounds[j])
		if a.Equal(b) {
			return rounds[i].ID > rounds[j].ID
		}
		return a.After(b)
	})
}

func recoveredRetestMilestones(rounds []*FindingRetest, status string) (requested, verified *time.Time) {
	// Iterate oldest to newest, preserving the first fix after each reproduction.
	for i := len(rounds) - 1; i >= 0; i-- {
		r := rounds[i]
		if r.CreatedAt != nil {
			requested = r.CreatedAt
		}
		if r.Status != "completed" || r.FinishedAt == nil {
			continue
		}
		switch r.Verdict {
		case "reproduced":
			verified = nil
		case "fixed":
			if verified == nil {
				verified = r.FinishedAt
			}
		}
	}
	if status != FindingFixed && status != FindingResolved {
		verified = nil
	}
	return
}

// RetestRecoveryInventory counts only traceable rounds of currently accessible
// findings. An old archive or a pre-journal database may have lost all sources.
type RetestRecoveryInventory struct {
	JournalOnly            int `json:"journal_only"`
	ConversationOnly       int `json:"conversation_only"`
	JournalAndConversation int `json:"journal_and_conversation"`
	WithoutConclusion      int `json:"without_conclusion"`
	WithoutEvidence        int `json:"without_evidence"`
	ColdLegacyPackages     int `json:"cold_legacy_packages"`
}

func (d *DB) LegacyRetestInventory(ctx context.Context) (RetestRecoveryInventory, error) {
	var stats RetestRecoveryInventory
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM task_archives WHERE format_version BETWEEN 1 AND 3 AND state IN ('ready','restore_queued','restoring','restore_failed')`).Scan(&stats.ColdLegacyPackages); err != nil {
		return stats, err
	}
	rows, err := d.QueryContext(ctx, `SELECT f.id FROM findings f WHERE EXISTS (SELECT 1 `+strings.ReplaceAll(legacyRetestEventsFrom, "$1::bigint", "f.id")+`) OR EXISTS (SELECT 1 `+strings.ReplaceAll(legacyRetestSeedsFrom, "$1::bigint", "f.id")+`) ORDER BY f.id`)
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return stats, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return stats, err
	}
	for _, id := range ids {
		rounds, err := d.legacyRetestRounds(ctx, id)
		if err != nil {
			return stats, err
		}
		for _, r := range rounds {
			switch r.RecoverySource {
			case "journal":
				stats.JournalOnly++
			case "conversation":
				stats.ConversationOnly++
			case "journal_conversation":
				stats.JournalAndConversation++
			}
			if r.Status != "completed" || r.Verdict == "" {
				stats.WithoutConclusion++
			}
			if r.Evidence == "" {
				stats.WithoutEvidence++
			}
		}
	}
	return stats, nil
}
