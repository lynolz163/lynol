package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
)

var ownerDispatchRequestKey = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
var ownerDispatchFingerprint = regexp.MustCompile(`^[a-f0-9]{64}$`)

const maxOwnerDispatchBatch = 1000

func (s *Server) findingOwnerDispatchOptions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	result, err := pg.OwnerDispatchOptions(ctx)
	s.ownerDispatchResponse(w, result, err)
}

func (s *Server) findingOwnerDispatchPreview(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var in db.OwnerDispatchScope
	if !decodeConversationRequest(w, r, &in) || !validateOwnerDispatchScope(w, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	result, err := pg.PreviewOwnerDispatch(ctx, in)
	s.ownerDispatchResponse(w, struct {
		db.OwnerDispatchPreview
		MaxFindingsPerBatch int `json:"max_findings_per_batch"`
	}{result, maxOwnerDispatchBatch}, err)
}

func (s *Server) findingOwnerDispatch(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if r.Method == http.MethodGet {
		var taskID int64
		if raw := r.URL.Query().Get("task_id"); raw != "" {
			var err error
			taskID, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || taskID <= 0 {
				writeErr(w, 400, "任务编号应为正整数")
				return
			}
		}
		items, err := pg.ListOwnerDispatchBatches(ctx, taskID)
		s.ownerDispatchResponse(w, map[string]any{"items": items}, err)
		return
	}
	var in db.OwnerDispatchConfirm
	if !decodeConversationRequest(w, r, &in) || !validateOwnerDispatchScope(w, &in.OwnerDispatchScope) {
		return
	}
	in.RequestKey = strings.TrimSpace(in.RequestKey)
	if !ownerDispatchRequestKey.MatchString(in.RequestKey) {
		writeErr(w, 400, "下发请求编号无效，请关闭后重新预览")
		return
	}
	if !ownerDispatchFingerprint.MatchString(in.Fingerprint) {
		writeErr(w, 400, "请先预览收件人与漏洞清单")
		return
	}
	if len(in.SelectedFindingIDs) == 0 {
		writeErr(w, 400, "请至少选择一个可发送的漏洞")
		return
	}
	for _, id := range in.SelectedFindingIDs {
		if id <= 0 {
			writeErr(w, 400, "漏洞编号应为正整数")
			return
		}
	}
	slices.Sort(in.SelectedFindingIDs)
	in.SelectedFindingIDs = slices.Compact(in.SelectedFindingIDs)
	if len(in.SelectedFindingIDs) > maxOwnerDispatchBatch {
		writeErr(w, 400, fmt.Sprintf("每批最多下发 %d 个漏洞，请按任务或收件人拆批", maxOwnerDispatchBatch))
		return
	}
	result, err := pg.QueueOwnerDispatch(ctx, in)
	s.ownerDispatchResponse(w, result, err)
}

func (s *Server) findingOwnerDispatchDetail(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "下发批次编号应为正整数")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var result db.OwnerDispatchBatch
	if r.Method == http.MethodPost {
		result, err = pg.RetryOwnerDispatch(ctx, id)
	} else {
		result, err = pg.OwnerDispatchBatch(ctx, id)
	}
	s.ownerDispatchResponse(w, result, err)
}

func validateOwnerDispatchScope(w http.ResponseWriter, in *db.OwnerDispatchScope) bool {
	if in.ChannelID <= 0 {
		writeErr(w, 400, "请选择 SMTP 邮件渠道")
		return false
	}
	if in.Scope != "tasks" && in.Scope != "all_open" {
		writeErr(w, 400, "请选择按任务下发或全部待处置漏洞")
		return false
	}
	if in.Scope == "tasks" && len(in.TaskIDs) == 0 {
		writeErr(w, 400, "请选择至少一个已完成的任务")
		return false
	}
	if in.Scope == "all_open" && len(in.TaskIDs) > 0 {
		writeErr(w, 400, "全部待处置范围不能同时指定任务")
		return false
	}
	for _, id := range in.TaskIDs {
		if id <= 0 {
			writeErr(w, 400, "任务编号应为正整数")
			return false
		}
	}
	if in.TaskIDs == nil {
		in.TaskIDs = []int64{}
	}
	slices.Sort(in.TaskIDs)
	in.TaskIDs = slices.Compact(in.TaskIDs)
	if len(in.TaskIDs) > maxOwnerDispatchBatch {
		writeErr(w, 400, fmt.Sprintf("每次最多选择 %d 个任务，请缩小下发范围", maxOwnerDispatchBatch))
		return false
	}
	return true
}

func (s *Server) ownerDispatchResponse(w http.ResponseWriter, result any, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, result)
	case errors.Is(err, db.ErrOwnerDispatchNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, db.ErrOwnerDispatchChanged), errors.Is(err, db.ErrOwnerDispatchKey), errors.Is(err, db.ErrOwnerDispatchDisabled):
		writeErr(w, 409, err.Error())
	case errors.Is(err, db.ErrOwnerDispatchChannel), errors.Is(err, db.ErrOwnerDispatchScope), errors.Is(err, db.ErrOwnerDispatchSelection):
		writeErr(w, 400, err.Error())
	default:
		log.Printf("[finding-owner-dispatch] %v", err)
		writeErr(w, 500, "邮件下发操作未完成，请稍后重试")
	}
}
