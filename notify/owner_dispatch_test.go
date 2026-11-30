package notify

import (
	"encoding/base64"
	"io"
	"mime"
	"net/mail"
	"strings"
	"testing"
)

func TestOwnerDispatchEmailContainsEverySelectedFinding(t *testing.T) {
	content := &OwnerDispatchContent{RecipientName: "陈晨 <负责人>", RecipientEmail: "chen@example.invalid", Items: []OwnerDispatchItem{
		{FindingID: 11, TaskID: 2, TaskName: "移动端任务", Name: "访问控制", Severity: "high", Summary: "需限制访问", Status: "pending"},
		{FindingID: 12, TaskID: 3, TaskName: "接口任务 <internal>", Name: "输入校验 <script>", Severity: "medium", Summary: "<img src=\"outside\">", Status: "in_progress"},
	}}
	items := []Item{}
	for _, it := range content.Items {
		items = append(items, Item{FindingID: it.FindingID, Name: it.Name, Severity: it.Severity, Summary: it.Summary,
			DetailURL: "https://artex.example.invalid/function/findings/detail?id=" + itoa(int(it.FindingID))})
	}
	raw, err := buildEmailMessage("artex@example.invalid", []string{content.RecipientEmail}, nil,
		Message{OwnerDispatch: content, Items: items, Batch: true, HomeURL: "https://artex.example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || !strings.Contains(subject, "漏洞下发") || !strings.Contains(subject, "2 个待处置漏洞") || strings.Contains(subject, "新增") {
		t.Fatalf("wrong dispatch subject %q: %v", subject, err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, message.Body))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"陈晨 &lt;负责人&gt;", "本次下发 2 个漏洞", "漏洞 #11", "漏洞 #12", "任务 #2 移动端任务", "任务 #3 接口任务 &lt;internal&gt;",
		"输入校验 &lt;script&gt;", "&lt;img", "detail?id=11", "detail?id=12", "处理中"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("email omitted %q: %s", want, body)
		}
	}
	if strings.Contains(string(body), "<script>") || strings.Contains(string(body), "<img") {
		t.Fatalf("finding HTML executed instead of escaped: %s", body)
	}
	if message.Header.Get("To") != content.RecipientEmail || message.Header.Get("Cc") != "" {
		t.Fatalf("unexpected recipients: %#v", message.Header)
	}
}
