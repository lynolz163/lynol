package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"sort"
	"strings"
	"time"
)

var (
	ErrOwnerDispatchDisabled  = errors.New("通知总开关已关闭，请启用后重新确认发送")
	ErrOwnerDispatchChanged   = errors.New("预览后漏洞或收件人信息已变化，请重新预览")
	ErrOwnerDispatchChannel   = errors.New("请选择已启用的 SMTP 邮件渠道")
	ErrOwnerDispatchScope     = errors.New("请选择至少一个已完成且未归档的任务")
	ErrOwnerDispatchSelection = errors.New("请选择预览中可发送的漏洞")
	ErrOwnerDispatchNotFound  = errors.New("邮件下发批次不存在")
	ErrOwnerDispatchKey       = errors.New("此请求编号已用于其他下发内容，请重新预览")
)

type OwnerDispatchScope struct {
	Scope     string  `json:"scope"`
	TaskIDs   []int64 `json:"task_ids"`
	ChannelID int64   `json:"channel_id"`
}

type OwnerDispatchFinding struct {
	DispatchedAt *time.Time `json:"dispatched_at"`
	ID           int64      `json:"id"`
	TaskID       int64      `json:"task_id"`
	TaskName     string     `json:"task_name"`
	Name         string     `json:"name"`
	VulnClass    string     `json:"vulnclass"`
	Severity     string     `json:"severity"`
	Summary      string     `json:"summary"`
	Status       string     `json:"status"`
	Assets       []string   `json:"assets"`
	ContactName  string     `json:"contact_name"`
}

type OwnerDispatchMissing struct {
	OwnerDispatchFinding
	Reason string `json:"reason"`
}

type OwnerDispatchGroup struct {
	Name           string                 `json:"name"`
	Email          string                 `json:"email"`
	Findings       []OwnerDispatchFinding `json:"findings"`
	SeverityCounts map[string]int         `json:"severity_counts"`
}

type OwnerDispatchPreview struct {
	OwnerDispatchScope
	Fingerprint  string                 `json:"fingerprint"`
	Total        int                    `json:"total"`
	Eligible     int                    `json:"eligible"`
	Excluded     int                    `json:"excluded"`
	MissingEmail []OwnerDispatchMissing `json:"missing_email"`
	Groups       []OwnerDispatchGroup   `json:"groups"`
}

type OwnerDispatchConfirm struct {
	OwnerDispatchScope
	Fingerprint        string  `json:"fingerprint"`
	RequestKey         string  `json:"request_key"`
	SelectedFindingIDs []int64 `json:"selected_finding_ids"`
}

type OwnerDispatchRecipient struct {
	ID        int64                  `json:"id"`
	Name      string                 `json:"name"`
	Email     string                 `json:"email"`
	Findings  []OwnerDispatchFinding `json:"findings"`
	State     string                 `json:"state"`
	Attempts  int                    `json:"attempts"`
	LastError string                 `json:"last_error"`
	SentAt    *time.Time             `json:"sent_at"`
}

type OwnerDispatchBatch struct {
	ID             int64                    `json:"id"`
	Scope          string                   `json:"scope"`
	TaskIDs        []int64                  `json:"task_ids"`
	ChannelID      *int64                   `json:"channel_id"`
	ChannelName    string                   `json:"channel_name"`
	CreatedAt      time.Time                `json:"created_at"`
	Recipients     []OwnerDispatchRecipient `json:"recipients"`
	Total          int                      `json:"total"`
	RecipientCount int                      `json:"recipient_count"`
}

type OwnerDispatchOptions struct {
	Channels      []OwnerDispatchChannel `json:"channels"`
	Tasks         []OwnerDispatchTask    `json:"tasks"`
	NotifyEnabled bool                   `json:"notify_enabled"`
}

type OwnerDispatchChannel struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type OwnerDispatchTask struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (d *DB) OwnerDispatchOptions(ctx context.Context) (OwnerDispatchOptions, error) {
	out := OwnerDispatchOptions{Channels: []OwnerDispatchChannel{}, Tasks: []OwnerDispatchTask{}, NotifyEnabled: d.GetBool("notify_enabled", true)}
	rows, err := d.QueryContext(ctx, `SELECT id,name FROM notification_channels WHERE kind='email' AND enabled ORDER BY id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item OwnerDispatchChannel
		if err = rows.Scan(&item.ID, &item.Name); err != nil {
			rows.Close()
			return out, err
		}
		out.Channels = append(out.Channels, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = d.QueryContext(ctx, `SELECT id,COALESCE(NULLIF(name,''),description,''),status FROM tasks WHERE status='done' AND deleted_at IS NULL ORDER BY id DESC`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item OwnerDispatchTask
		if err = rows.Scan(&item.ID, &item.Name, &item.Status); err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, item)
	}
	return out, rows.Err()
}

func (d *DB) PreviewOwnerDispatch(ctx context.Context, scope OwnerDispatchScope) (OwnerDispatchPreview, error) {
	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return OwnerDispatchPreview{}, err
	}
	defer tx.Rollback()
	out, _, err := previewOwnerDispatchTx(ctx, tx, scope)
	return out, err
}

// This read-only preview is repeated at confirmation. The fingerprint covers
// recipients and contents, so confirmation cannot silently address a changed contact.
func previewOwnerDispatchTx(ctx context.Context, tx *sql.Tx, scope OwnerDispatchScope) (OwnerDispatchPreview, string, error) {
	out := OwnerDispatchPreview{OwnerDispatchScope: scope, Groups: []OwnerDispatchGroup{}, MissingEmail: []OwnerDispatchMissing{}}
	var channelName string
	var channelUpdated time.Time
	err := tx.QueryRowContext(ctx, `SELECT name,updated_at FROM notification_channels WHERE id=$1 AND kind='email' AND enabled`, scope.ChannelID).Scan(&channelName, &channelUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return out, "", ErrOwnerDispatchChannel
	}
	if err != nil {
		return out, "", err
	}
	if scope.Scope == "tasks" {
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE id=ANY($1::bigint[]) AND status='done' AND deleted_at IS NULL`, scope.TaskIDs).Scan(&count); err != nil {
			return out, "", err
		}
		if count != len(scope.TaskIDs) || count == 0 {
			return out, "", ErrOwnerDispatchScope
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.id,COALESCE(f.task_id,0),COALESCE(NULLIF(t.name,''),t.description,''),
 f.name,f.vulnclass,f.severity,f.summary,f.status,f.dispatched_at,COALESCE(c.name,''),COALESCE(c.email,''),
 COALESCE((SELECT jsonb_agg(COALESCE(NULLIF(a.url,''),NULLIF(a.domain,''),NULLIF(a.ip,''),NULLIF(a.app_name,''),NULLIF(a.bundle_id,''),a.id::text) ORDER BY a.id)
 FROM assets a WHERE f.asset_ids @> to_jsonb(a.id)), '[]'::jsonb)
 FROM findings f LEFT JOIN tasks t ON t.id=f.task_id
 LEFT JOIN finding_manual_contacts c ON c.finding_id=f.id
 WHERE (t.deleted_at IS NULL) AND ($1='all_open' OR f.task_id=ANY($2::bigint[]))
 ORDER BY f.id`, scope.Scope, scope.TaskIDs)
	if err != nil {
		return out, "", err
	}
	defer rows.Close()
	byEmail := map[string]int{}
	for rows.Next() {
		var f OwnerDispatchFinding
		var email string
		var assets []byte
		if err = rows.Scan(&f.ID, &f.TaskID, &f.TaskName, &f.Name, &f.VulnClass, &f.Severity, &f.Summary, &f.Status, &f.DispatchedAt, &f.ContactName, &email, &assets); err != nil {
			return out, "", err
		}
		if err = json.Unmarshal(assets, &f.Assets); err != nil {
			return out, "", err
		}
		out.Total++
		if f.Status != FindingPending && f.Status != FindingInProgress && f.Status != FindingConfirmed {
			out.Excluded++
			continue
		}
		email = strings.TrimSpace(email)
		reason := ""
		if email == "" {
			reason = "请补充人工负责人邮箱"
		} else if parsed, e := mail.ParseAddress(email); e != nil || parsed.Address != email || len(email) > 254 || strings.ContainsAny(email, "\r\n") {
			reason = "人工负责人邮箱格式错误，请重新填写"
		} else if strings.TrimSpace(f.ContactName) == "" {
			reason = "请补充人工负责人姓名"
		}
		if reason != "" {
			out.MissingEmail = append(out.MissingEmail, OwnerDispatchMissing{OwnerDispatchFinding: f, Reason: reason})
			continue
		}
		email = strings.ToLower(email)
		idx, ok := byEmail[email]
		if !ok {
			idx = len(out.Groups)
			byEmail[email] = idx
			out.Groups = append(out.Groups, OwnerDispatchGroup{Name: f.ContactName, Email: email, Findings: []OwnerDispatchFinding{}, SeverityCounts: map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0}})
		}
		g := &out.Groups[idx]
		g.Findings = append(g.Findings, f)
		g.SeverityCounts[f.Severity]++
		out.Eligible++
	}
	if err = rows.Err(); err != nil {
		return out, "", err
	}
	sort.Slice(out.Groups, func(i, j int) bool { return out.Groups[i].Email < out.Groups[j].Email })
	raw, err := json.Marshal(struct {
		Preview        OwnerDispatchPreview
		ChannelUpdated time.Time
	}{out, channelUpdated})
	if err != nil {
		return out, "", err
	}
	sum := sha256.Sum256(raw)
	out.Fingerprint = hex.EncodeToString(sum[:])
	return out, channelName, nil
}
