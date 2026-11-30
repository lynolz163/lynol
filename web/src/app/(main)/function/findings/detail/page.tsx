"use client";

import * as React from "react";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import { ArrowLeftIcon, ArrowUpRightIcon, ShieldAlertIcon } from "lucide-react";
import { toast } from "sonner";

import { CopyButton } from "@/components/copy-button";
import { FindingAttributionCard } from "@/components/finding-attribution-card";
import { FindingDepartmentField } from "@/components/finding-department-field";
import { FindingHistoryPanel } from "@/components/finding-history-panel";
import { FindingManualContactField } from "@/components/finding-manual-contact-field";
import { FindingMilestoneDialog } from "@/components/finding-milestone-dialog";
import { FindingOwnerField } from "@/components/finding-owner-field";
import { FindingRetestPanel } from "@/components/finding-retest-panel";
import { FindingTrafficPanel } from "@/components/finding-traffic-panel";
import { Markdown } from "@/components/markdown";
import { StatusBadge } from "@/components/status-badge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import type { FindingHistoryEvent } from "@/lib/finding-metrics";
import { statusMeta } from "@/lib/status";
import type { Finding, FindingMilestone, FindingStatus, Severity } from "@/lib/types";

import { FindingLineageView } from "./lineage";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low"];
const FINDING_STATUSES: FindingStatus[] = [
  "pending",
  "in_progress",
  "confirmed",
  "resolved",
  "fixed",
  "false_positive",
  "ignored",
  "duplicate",
  "risk_accepted",
];
const MANUAL_MILESTONES = [
  { action: "dispatched", field: "dispatched_at", label: "漏洞下发时间", button: "记录已下发" },
  { action: "developer_fixed", field: "developer_fixed_at", label: "开发反馈修复时间", button: "记录开发反馈" },
] as const;

function fmtTime(ts: string) {
  return new Date(ts).toLocaleString("zh-CN");
}

// FieldRow is one label/value line in the right-hand status panel.
function FieldRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 py-2.5">
      <span className="shrink-0 pt-0.5 text-xs text-muted-foreground">{label}</span>
      <div className="flex min-w-0 flex-col items-end gap-1 text-right text-sm">{children}</div>
    </div>
  );
}

function FindingDetailInner() {
  const searchParams = useSearchParams();
  const id = searchParams.get("id") ?? "";
  const contextTaskId = searchParams.get("context_task") ?? "";
  const returnTaskId = searchParams.get("from_task") || contextTaskId;
  const returnTab = searchParams.get("from_tab") === "retests" ? "retests" : "findings";
  const backHref = returnTaskId
    ? `/function/tasks/detail?${new URLSearchParams({ id: returnTaskId, tab: returnTab })}`
    : "/function/findings";
  const backLabel = returnTaskId ? `返回任务${returnTab === "retests" ? "复测" : "发现"}` : "返回发现列表";
  const [finding, setFinding] = React.useState<Finding | null>(null);
  const [loaded, setLoaded] = React.useState(false);
  const [tab, setTab] = React.useState("overview");
  const [savingMilestone, setSavingMilestone] = React.useState<FindingMilestone | null>(null);
  const [selectedMilestone, setSelectedMilestone] = React.useState<(typeof MANUAL_MILESTONES)[number] | null>(null);
  const [history, setHistory] = React.useState<FindingHistoryEvent[]>([]);

  const load = React.useCallback(() => {
    if (!id) {
      setLoaded(true);
      return;
    }
    api
      .getFinding(id, contextTaskId || undefined)
      .then((f) => setFinding(f))
      .catch(() => setFinding(null))
      .finally(() => setLoaded(true));
  }, [contextTaskId, id]);
  React.useEffect(() => {
    load();
  }, [load]);

  const changeSeverity = React.useCallback(
    async (next: Severity) => {
      if (!finding || finding.inherited || next === finding.severity) return;
      const prev = finding.severity;
      setFinding({ ...finding, severity: next });
      try {
        const updated = await api.setFindingSeverity(id, next);
        setFinding(updated);
        toast.success(`严重等级已改为「${statusMeta("severity", next).label}」`);
      } catch (e) {
        setFinding((cur) => (cur ? { ...cur, severity: prev } : cur));
        toast.error("更新失败：" + (e as Error).message);
      }
    },
    [finding, id],
  );

  const changeStatus = React.useCallback(
    async (next: FindingStatus) => {
      if (!finding || finding.inherited || next === finding.status) return;
      const prev = finding.status;
      setFinding({ ...finding, status: next });
      try {
        const updated = await api.setFindingStatus(id, next);
        setFinding(updated);
        toast.success(`处理状态已改为「${statusMeta("finding", next).label}」`);
      } catch (e) {
        setFinding((cur) => (cur ? { ...cur, status: prev } : cur));
        toast.error("更新失败：" + (e as Error).message);
      }
    },
    [finding, id],
  );

  if (!finding) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-10 text-center">
        <p className="text-muted-foreground">{loaded ? `未找到发现 ${id}` : "加载中…"}</p>
        {loaded && (
          <Button asChild variant="outline">
            <Link href={backHref} replace>
              <ArrowLeftIcon /> {backLabel}
            </Link>
          </Button>
        )}
      </div>
    );
  }

  const title = finding.name || finding.vulnclass || "未分类";

  async function recordMilestone(milestone: (typeof MANUAL_MILESTONES)[number], recordedAt?: string) {
    setSavingMilestone(milestone.action);
    try {
      const { recorded_at } = await api.recordFindingMilestone(
        id,
        milestone.action,
        contextTaskId || undefined,
        recordedAt,
      );
      setFinding((cur) => (cur?.id === id ? { ...cur, [milestone.field]: recorded_at } : cur));
      toast.success(`${milestone.label}已记录`);
    } finally {
      setSavingMilestone(null);
    }
  }

  return (
    <Tabs value={tab} onValueChange={setTab} className="flex flex-1 flex-col gap-0">
      {selectedMilestone && (
        <FindingMilestoneDialog
          open
          onOpenChange={(open) => {
            if (!open) setSelectedMilestone(null);
          }}
          title={`记录${selectedMilestone.label}`}
          description="填写实际发生时间，也可选择当前时间。本轮已有记录会保留。"
          onSave={(at) => recordMilestone(selectedMilestone, at)}
        />
      )}
      {/* Sticky header */}
      <header className="sticky top-0 z-10 flex flex-col gap-2 border-b bg-background/95 px-4 py-2.5 backdrop-blur lg:px-6">
        <div className="flex flex-wrap items-center gap-2">
          <SidebarTrigger className="-ml-1" />
          <Button asChild variant="ghost" size="icon" className="size-7">
            <Link href={backHref} replace aria-label={backLabel} title={backLabel}>
              <ArrowLeftIcon />
            </Link>
          </Button>
          <ShieldAlertIcon className="size-4 text-muted-foreground" />
          <h1 className="max-w-md truncate text-sm font-semibold" title={title}>
            {title}
          </h1>
          <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">#{finding.id}</code>
          <Separator orientation="vertical" className="mx-1 h-4" />
          <StatusBadge domain="severity" value={finding.severity} dot />
          <StatusBadge domain="finding" value={finding.status} dot />
          {finding.inherited && finding.source_task_id && (
            <Badge variant="outline">来源任务 #{finding.source_task_id} · 只读</Badge>
          )}
        </div>
        <TabsList>
          <TabsTrigger value="overview">概览</TabsTrigger>
          <TabsTrigger value="lineage">链路图</TabsTrigger>
        </TabsList>
      </header>

      {/* Tab content */}
      <div className="flex-1 p-4 lg:p-6">
        {/* 概览：左（摘要 + 证据）/ 右（状态区） */}
        <TabsContent value="overview" className="mt-0">
          <div className="grid gap-4 lg:grid-cols-3">
            {/* 左栏 */}
            <div className="flex flex-col gap-4 lg:col-span-2">
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">摘要</CardTitle>
                </CardHeader>
                <CardContent>
                  <p className="text-sm leading-relaxed whitespace-pre-wrap">{finding.summary || "（无摘要）"}</p>
                </CardContent>
              </Card>
              <FindingRetestPanel
                key={`retest:${id}`}
                findingId={id}
                readOnly={finding.inherited}
                onStarted={load}
                onCompleted={load}
              />
              <FindingAttributionCard finding={finding} onSaved={load} />
              <FindingHistoryPanel finding={finding} onHistory={setHistory} />
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">证据 / PoC</CardTitle>
                </CardHeader>
                <CardContent>
                  {finding.evidence ? (
                    <pre className="max-h-[46vh] overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-xs whitespace-pre-wrap">
                      {finding.evidence}
                    </pre>
                  ) : (
                    <p className="text-sm text-muted-foreground">（无证据）</p>
                  )}
                </CardContent>
              </Card>
              <FindingTrafficPanel
                key={`traffic:${id}`}
                findingId={id}
                contextTask={contextTaskId || undefined}
                readOnly={finding.inherited}
                onChanged={load}
              />
              {/* 证据下方：详细报告(Markdown 渲染) */}
              <Card>
                <CardHeader className="flex-row items-center justify-between">
                  <CardTitle className="text-sm">详细报告</CardTitle>
                  {finding.report && <CopyButton text={finding.report} successMessage="已复制详细报告" />}
                </CardHeader>
                <CardContent>
                  {finding.report_stale ? (
                    <Alert>
                      <AlertDescription>流量证据已变更，详细报告待更新。</AlertDescription>
                    </Alert>
                  ) : null}
                  {finding.report ? (
                    <Markdown text={finding.report} />
                  ) : (
                    <p className="text-sm text-muted-foreground">暂无详细报告。</p>
                  )}
                </CardContent>
              </Card>
            </div>

            {/* 右栏：状态区 */}
            <Card className="h-fit lg:sticky lg:top-24">
              <CardHeader>
                <CardTitle className="text-sm">状态</CardTitle>
              </CardHeader>
              <CardContent className="divide-y">
                {/* 漏洞 ID */}
                <FieldRow label="漏洞 ID">
                  <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
                    #{finding.id}
                  </code>
                </FieldRow>

                {/* 严重等级 */}
                <FieldRow label="严重等级">
                  {finding.inherited ? (
                    <StatusBadge domain="severity" value={finding.severity} dot />
                  ) : (
                    <Select value={finding.severity} onValueChange={(v) => changeSeverity(v as Severity)}>
                      <SelectTrigger size="sm" className="h-7 w-auto border-none px-1 shadow-none focus-visible:ring-0">
                        <StatusBadge domain="severity" value={finding.severity} dot />
                      </SelectTrigger>
                      <SelectContent position="popper" align="end">
                        <SelectGroup>
                          {SEVERITIES.map((sv) => (
                            <SelectItem key={sv} value={sv}>
                              {statusMeta("severity", sv).label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  )}
                </FieldRow>

                {/* 处理状态 */}
                <FieldRow label="处理状态">
                  {finding.inherited ? (
                    <StatusBadge domain="finding" value={finding.status} dot />
                  ) : (
                    <Select value={finding.status} onValueChange={(v) => changeStatus(v as FindingStatus)}>
                      <SelectTrigger size="sm" className="h-7 w-auto border-none px-1 shadow-none focus-visible:ring-0">
                        <StatusBadge domain="finding" value={finding.status} dot />
                      </SelectTrigger>
                      <SelectContent position="popper" align="end">
                        <SelectGroup>
                          {FINDING_STATUSES.map((st) => (
                            <SelectItem key={st} value={st}>
                              {statusMeta("finding", st).label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  )}
                </FieldRow>

                <FieldRow label="归属部门">
                  <FindingDepartmentField key={finding.id} finding={finding} onSaved={load} />
                </FieldRow>
                <FieldRow label="人工负责人">
                  <FindingManualContactField
                    key={finding.id}
                    findingId={finding.finding_id ?? finding.id}
                    readOnly={finding.inherited}
                    onSaved={load}
                  />
                </FieldRow>
                <FieldRow label="组织负责人">
                  <FindingOwnerField key={finding.id} finding={finding} onSaved={load} />
                </FieldRow>

                {/* 漏洞类型 */}
                <FieldRow label="漏洞类型">
                  {finding.vulnclass ? (
                    <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{finding.vulnclass}</code>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </FieldRow>

                {/* 涉及资产 */}
                <FieldRow label="涉及资产">
                  {finding.assets && finding.assets.length > 0 ? (
                    <div className="flex flex-wrap justify-end gap-1">
                      {finding.assets.map((a) => (
                        <code
                          key={a.id}
                          className="max-w-[16rem] truncate rounded bg-muted px-1.5 py-0.5 font-mono text-xs"
                          title={`${a.type} · ${a.label}`}
                        >
                          {a.label}
                        </code>
                      ))}
                    </div>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </FieldRow>

                {/* 所属任务 */}
                <FieldRow label="所属任务">
                  {finding.task_id ? (
                    <Link
                      href={`/function/tasks/detail?id=${finding.task_id}`}
                      className="inline-flex max-w-[16rem] items-center gap-1 text-primary hover:underline"
                      title={finding.task_description}
                    >
                      <span className="truncate">{finding.task_description || `#${finding.task_id}`}</span>
                      <ArrowUpRightIcon className="size-3 shrink-0" />
                    </Link>
                  ) : (
                    <span className="text-muted-foreground">—（任务已删除）</span>
                  )}
                </FieldRow>

                {/* 发现时间 */}
                <FieldRow label="发现时间">
                  <span className="tabular-nums">{fmtTime(finding.ts)}</span>
                </FieldRow>
                {MANUAL_MILESTONES.map((milestone) => {
                  const ts = finding[milestone.field];
                  const newAttempt = history.some(
                    (event) =>
                      ts &&
                      Date.parse(event.occurred_at) > Date.parse(ts) &&
                      ((event.kind === "retest_completed" &&
                        event.metadata.status === "completed" &&
                        event.metadata.verdict === "reproduced") ||
                        (event.kind === "status_changed" &&
                          ["fixed", "resolved"].includes(event.old_status) &&
                          !["fixed", "resolved"].includes(event.new_status))),
                  );
                  return (
                    <FieldRow key={milestone.action} label={milestone.label}>
                      {ts ? (
                        <time className="tabular-nums" dateTime={ts}>
                          {fmtTime(ts)}
                        </time>
                      ) : finding.inherited ? (
                        <span className="text-muted-foreground">—</span>
                      ) : (
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={savingMilestone !== null}
                          onClick={() => setSelectedMilestone(milestone)}
                        >
                          {savingMilestone === milestone.action ? "记录中…" : milestone.button}
                        </Button>
                      )}
                      {newAttempt && !finding.inherited && (
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={savingMilestone !== null}
                          onClick={() => setSelectedMilestone(milestone)}
                        >
                          记录本轮{milestone.action === "dispatched" ? "下发" : "开发反馈"}
                        </Button>
                      )}
                    </FieldRow>
                  );
                })}
                <FieldRow label="最近发起复测">
                  {finding.retest_requested_at ? (
                    <time className="tabular-nums" dateTime={finding.retest_requested_at}>
                      {fmtTime(finding.retest_requested_at)}
                    </time>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </FieldRow>
                <FieldRow label="验证确认修复时间">
                  {finding.verified_fixed_at ? (
                    <time className="tabular-nums" dateTime={finding.verified_fixed_at}>
                      {fmtTime(finding.verified_fixed_at)}
                    </time>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </FieldRow>
              </CardContent>
            </Card>
          </div>
        </TabsContent>

        {/* 链路图：从任务初始节点回溯到本漏洞节点的攻击链路 */}
        <TabsContent value="lineage" className="mt-0">
          <FindingLineageView findingId={finding.id} />
        </TabsContent>
      </div>
    </Tabs>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function FindingDetailPage() {
  return (
    <React.Suspense fallback={null}>
      <FindingDetailInner />
    </React.Suspense>
  );
}
