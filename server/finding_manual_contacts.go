package server

import (
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
)

func (s *Server) findingManualContact(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := s.findingAccess(w, r, r.Method == http.MethodPut)
	if !ok {
		return
	}
	var out db.FindingManualContact
	var err error
	if r.Method == http.MethodGet {
		out, err = pg.GetFindingManualContact(r.Context(), id)
	} else {
		var body struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		}
		if !decodeConversationRequest(w, r, &body) {
			return
		}
		body.Name, body.Email = strings.TrimSpace(body.Name), strings.TrimSpace(body.Email)
		if utf8.RuneCountInString(body.Name) > 100 {
			writeErr(w, 400, "负责人姓名最多 100 个字符")
			return
		}
		if body.Email != "" {
			if body.Name == "" {
				writeErr(w, 400, "填写邮箱时，请同时填写负责人姓名")
				return
			}
			address, parseErr := mail.ParseAddress(body.Email)
			if len(body.Email) > 254 || parseErr != nil || address.Address != body.Email {
				writeErr(w, 400, "请填写有效邮箱，例如 name@example.com，不要包含姓名或尖括号")
				return
			}
		}
		out, err = pg.SetFindingManualContact(r.Context(), id, body.Name, body.Email)
	}
	switch {
	case errors.Is(err, db.ErrFindingNotFound):
		writeErr(w, 404, "漏洞不存在")
	case errors.Is(err, db.ErrTaskArchiveState):
		writeErr(w, 409, "任务正在归档或已经归档，请恢复任务后再修改负责人联系方式")
	case err != nil:
		log.Printf("[finding] manual contact finding=%d: %v", id, err)
		writeErr(w, 500, "读取或保存负责人联系方式失败，请稍后重试")
	default:
		writeJSON(w, 200, out)
	}
}
