package db

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLegacyRetestArchiveRecovery(t *testing.T) {
	d := taskDispatchDB(t)
	task := taskDispatchTask(t, d)
	fid := taskDispatchFinding(t, d, task.ID, FindingPending, time.Now().Add(-time.Hour))
	if err := d.SetPaused(task.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := d.EnsureLLMRecordsTable(); err != nil {
		t.Fatal(err)
	}
	if err := d.EnsureLLMUsageTable(); err != nil {
		t.Fatal(err)
	}
	for _, verdict := range []string{"reproduced", "fixed"} {
		r, c, _, err := d.CreateFindingRetest(t.Context(), fid, "原始备注")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.DeleteConversation(c.ID) })
		if _, err = d.StartFindingRetest(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
		if err = d.RecordFindingRetestResult(t.Context(), c.ID, verdict, "原结论", "原证据"); err != nil {
			t.Fatal(err)
		}
		if err = d.FinishFindingRetest(r.ID, "completed", ""); err != nil {
			t.Fatal(err)
		}
		if verdict == "reproduced" {
			if err = d.DeleteConversation(c.ID); err != nil {
				t.Fatal(err)
			}
		} else {
			for _, a := range []Activity{
				{Kind: "tool_use", Tool: "record_finding_retest_result", ToolUseID: "wrong", Detail: `{"summary":"未成功","evidence":"未经确认","verdict":"fixed"}`},
				{Kind: "tool_result", Tool: "record_finding_retest_result", ToolUseID: "wrong", IsError: true, Detail: `{"saved":true,"verdict":"fixed"}`},
				{Kind: "tool_use", Tool: "record_finding_retest_result", ToolUseID: "saved", Detail: `{"summary":"原结论","evidence":"原证据","verdict":"fixed"}`},
				{Kind: "tool_result", Tool: "record_finding_retest_result", ToolUseID: "saved", Detail: `{"saved":true,"verdict":"fixed"}`},
			} {
				if _, err = d.AppendConvActivity(c.ID, a); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	before, err := d.GetFinding(fid)
	if err != nil || before.VerifiedFixedAt == nil {
		t.Fatal(before, err)
	}
	archive, err := d.QueueTaskArchive(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Exec(`DELETE FROM task_archives WHERE id=$1`, archive.ID) })
	if _, err = d.ClaimTaskArchiveJob(t.Context()); err != nil {
		t.Fatal(err)
	}
	s, err := d.SnapshotTaskArchive(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.CompleteTaskArchive(archive.ID, s, "fixture", "fixture", 10, 5); err != nil {
		t.Fatal(err)
	}
	// Simulate the actual v3 payload: the finding exists, its retests do not.
	s.FormatVersion = 3
	delete(s.Tables, "finding_retests")
	delete(s.DataCounts, "finding_retests")
	if _, err = d.Exec(`UPDATE task_archives SET format_version=3 WHERE id=$1`, archive.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = d.QueueTaskArchiveRestore(archive.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = d.ClaimTaskArchiveJob(t.Context()); err != nil {
		t.Fatal(err)
	}
	warnings, err := d.RestoreTaskArchive(archive.ID, s, 0)
	if err != nil || !strings.Contains(strings.Join(warnings, " "), "同库") {
		t.Fatal(warnings, err)
	}
	if err = d.CompleteTaskArchiveRestore(archive.ID); err != nil {
		t.Fatal(err)
	}
	list, err := d.ListFindingRetests(fid)
	if err != nil || len(list) != 2 {
		t.Fatalf("rounds %v %v", list, err)
	}
	last, first := list[0], list[1]
	if last.RecoverySource != "journal_conversation" || last.Verdict != "fixed" || last.Notes != "原始备注" || last.Evidence != "原证据" || last.Summary != "原结论" || last.ConversationID == nil {
		t.Fatalf("full projection: %+v", last)
	}
	if first.RecoverySource != "journal" || first.Verdict != "reproduced" || first.ConversationID != nil || first.Evidence != "" || first.StartedAt == nil {
		t.Fatalf("journal projection: %+v", first)
	}
	f, err := d.GetFinding(fid)
	if err != nil || f.VerifiedFixedAt == nil || !f.VerifiedFixedAt.Equal(*before.VerifiedFixedAt) || f.RetestRequestedAt == nil || !f.RetestRequestedAt.Equal(*before.RetestRequestedAt) {
		t.Fatal(f, err)
	}
	next, err := d.ListFindingRetests(fid)
	if err != nil || !reflect.DeepEqual(list, next) {
		t.Fatal("repeat projection differs", err)
	}
	var native int
	if err = d.QueryRow(`SELECT count(*) FROM finding_retests WHERE finding_id=$1`, fid).Scan(&native); err != nil || native != 0 {
		t.Fatal(native, err)
	}
	stats, err := d.LegacyRetestInventory(t.Context())
	if err != nil || stats.JournalOnly < 1 || stats.JournalAndConversation < 1 {
		t.Fatal(stats, err)
	}
	newRound, _, created, err := d.CreateFindingRetest(t.Context(), fid, "next")
	if err != nil || !created || newRound.Status != "pending" {
		t.Fatal(newRound, created, err)
	}
}

func TestLegacyRetestConversationOnlyAndUnknownState(t *testing.T) {
	d, fid := retestDB(t)
	r, c, _, err := d.CreateFindingRetest(t.Context(), fid, "保存的备注")
	if err != nil {
		t.Fatal(err)
	}
	defer d.DeleteConversation(c.ID)
	if _, err = d.StartFindingRetest(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	current, err := d.FindingRetestForConversation(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"retest": current})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []Activity{
		{Kind: "tool_result", Tool: "get_finding_retest_context", ToolUseID: "context", Detail: string(raw)},
		{Kind: "tool_use", Tool: "record_finding_retest_result", ToolUseID: "draft", Detail: `{"summary":"候选","evidence":"未封存","verdict":"fixed"}`},
		{Kind: "tool_result", Tool: "record_finding_retest_result", ToolUseID: "draft", Detail: `{"saved":true,"verdict":"fixed"}`},
	} {
		if _, err = d.AppendConvActivity(c.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = d.Exec(`DELETE FROM finding_retests WHERE finding_id=$1`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Exec(`DELETE FROM finding_history WHERE finding_id=$1 AND kind LIKE 'retest_%'`, fid); err != nil {
		t.Fatal(err)
	}
	rows, err := d.ListFindingRetests(fid)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	x := rows[0]
	if x.RecoverySource != "conversation" || x.Status != "historical" || x.ID != r.ID || x.Verdict != "" || x.FinishedAt != nil || x.StartedAt == nil || x.Notes != "保存的备注" || x.Evidence != "" {
		t.Fatal(x)
	}
	f, err := d.GetFinding(fid)
	if err != nil || f.VerifiedFixedAt != nil || f.RetestRequestedAt == nil || !f.RetestRequestedAt.Equal(*r.CreatedAt) {
		t.Fatal(f, err)
	}
	if err = d.DeleteConversation(c.ID); err != nil {
		t.Fatal(err)
	}
	rows, err = d.ListFindingRetests(fid)
	if err != nil || len(rows) != 0 {
		t.Fatal("lost all trace; no synthetic round permitted", rows, err)
	}
}
