package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestConversationTaskNavigationUsesRetestRelationship(t *testing.T) {
	if os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("conversation navigation test requires explicit ARTEX_PG_DSN")
	}
	s, findingID := newRetestServer(t)
	pg := s.m.pg
	task, err := pg.CreateTask("navigation fixture", "local fixture only", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.DeleteTask(task.ID) })
	if _, err := pg.Exec(`UPDATE findings SET task_id=$2 WHERE id=$1`, findingID, task.ID); err != nil {
		t.Fatal(err)
	}
	_, linked, _, err := pg.CreateFindingRetest(t.Context(), findingID, "navigation only; no agent run")
	if err != nil {
		t.Fatal(err)
	}
	title := "renamed conversation without a task number"
	if _, err := pg.UpdateConversation(linked.ID, db.ConversationPatch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	unlinked, err := pg.CreateConversation("reporter", fmt.Sprintf("task#%d · 复测 #%d", task.ID, findingID), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.DeleteConversation(unlinked.ID) })

	// Repeated reads model reloads: task context must survive a renamed title and
	// must never be inferred from an unrelated conversation's task-like title.
	for attempt := range 3 {
		if attempt == 2 {
			if err := pg.DeleteTask(task.ID); err != nil {
				t.Fatal(err)
			}
		}
		w := retestRequest(s.pgListConversations, http.MethodGet, 0, "")
		if w.Code != http.StatusOK {
			t.Fatalf("list status=%d body=%s", w.Code, w.Body)
		}
		var body struct {
			Conversations []struct {
				ID     int64  `json:"id"`
				TaskID *int64 `json:"task_id"`
			} `json:"conversations"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, item := range body.Conversations {
			switch item.ID {
			case linked.ID:
				found++
				if attempt < 2 && (item.TaskID == nil || *item.TaskID != task.ID) {
					t.Fatalf("linked conversation lost task context: %+v", item)
				}
				if attempt == 2 && item.TaskID != nil {
					t.Fatalf("deleted task still exposed in navigation: %+v", item)
				}
			case unlinked.ID:
				found++
				if item.TaskID != nil {
					t.Fatalf("unrelated conversation acquired task context: %+v", item)
				}
			}
		}
		if found != 2 {
			t.Fatalf("found %d of 2 test conversations", found)
		}
	}
}
