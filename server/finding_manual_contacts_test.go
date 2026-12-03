package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestFindingManualContactAPIValidationAndPersistence(t *testing.T) {
	if os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("manual contact integration requires explicit ARTEX_PG_DSN")
	}
	s, finding, request := trafficEvidenceServer(t)
	path := fmt.Sprintf("/api/exploration/findings/%d/manual-contact", finding.FindingID)
	response := request("GET", path, "")
	var got db.FindingManualContact
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || response.Code != 200 || got.UpdatedAt != nil {
		t.Fatalf("empty GET %d %s %v", response.Code, response.Body.String(), err)
	}
	for _, value := range []map[string]string{
		{"name": "", "email": "qa@example.invalid"},
		{"name": "测试人", "email": "broken-email"},
		{"name": "测试人", "email": "QA <qa@example.invalid>"},
		{"name": "测试人", "email": "one@example.invalid,two@example.invalid"},
		{"name": "测试人", "email": strings.Repeat("a", 245) + "@example.invalid"},
		{"name": strings.Repeat("人", 101), "email": ""},
	} {
		body, _ := json.Marshal(value)
		if result := request("PUT", path, string(body)); result.Code != 400 {
			t.Fatalf("invalid input accepted %d: %s", result.Code, result.Body.String())
		}
	}
	if result := request("PUT", path, `{`); result.Code != 400 {
		t.Fatal("malformed JSON accepted", result.Code)
	}
	if result := request("PUT", path, `{"name":"`+strings.Repeat("x", 65536)+`"}`); result.Code != 413 {
		t.Fatal("unbounded body accepted", result.Code)
	}
	var count int
	if err := s.m.pg.QueryRow(`SELECT count(*) FROM finding_history WHERE finding_id=$1 AND kind='manual_contact_changed'`, finding.FindingID).Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid request wrote audit", count, err)
	}
	response = request("PUT", path, `{"name":"  张三  ","email":"  Zhang@example.invalid  "}`)
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || response.Code != 200 || got.Name != "张三" || got.Email != "Zhang@example.invalid" || got.UpdatedAt == nil {
		t.Fatalf("save %d %s %v", response.Code, response.Body.String(), err)
	}
	response = request("GET", path, "")
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || response.Code != 200 || got.Name != "张三" || got.Email != "Zhang@example.invalid" {
		t.Fatalf("reload %d %s %v", response.Code, response.Body.String(), err)
	}
	if result := request("PUT", path, `{"name":"张三","email":""}`); result.Code != 200 {
		t.Fatal("optional email rejected", result.Code, result.Body.String())
	}
	if result := request("PUT", path, `{"name":"","email":""}`); result.Code != 200 {
		t.Fatal("clear rejected", result.Code, result.Body.String())
	}
	for _, method := range []string{"GET", "PUT"} {
		if result := request(method, "/api/exploration/findings/9223372036854775807/manual-contact", `{}`); result.Code != 404 {
			t.Fatal("missing finding accepted", method, result.Code)
		}
	}
}

func TestFindingManualContactRequiresAdministratorSession(t *testing.T) {
	handler := (&Server{}).Handler()
	for _, method := range []string{"GET", "PUT"} {
		r := httptest.NewRequest(method, "/api/exploration/findings/1/manual-contact", strings.NewReader(`{}`))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s returned %d", method, w.Code)
		}
	}
}

func TestFindingManualContactArchiveConflict(t *testing.T) {
	if os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("manual contact integration requires explicit ARTEX_PG_DSN")
	}
	s, finding, request := trafficEvidenceServer(t)
	path := fmt.Sprintf("/api/exploration/findings/%d/manual-contact", finding.FindingID)
	if result := request("PUT", path, `{"name":"原负责人","email":"old@example.invalid"}`); result.Code != 200 {
		t.Fatal(result.Code, result.Body.String())
	}
	if _, err := s.m.pg.Exec(`INSERT INTO task_archives(task_id,state) SELECT task_id,'archiving' FROM findings WHERE id=$1`, finding.FindingID); err != nil {
		t.Fatal(err)
	}
	result := request("PUT", path, `{"name":"不应保存","email":"lost@example.invalid"}`)
	if result.Code != 409 || !strings.Contains(result.Body.String(), "归档") {
		t.Fatalf("archive conflict %d %s", result.Code, result.Body.String())
	}
	result = request("GET", path, "")
	var got db.FindingManualContact
	if err := json.Unmarshal(result.Body.Bytes(), &got); err != nil || result.Code != 200 || got.Name != "原负责人" {
		t.Fatalf("archive changed readable contact: %d %s %v", result.Code, result.Body.String(), err)
	}
}
