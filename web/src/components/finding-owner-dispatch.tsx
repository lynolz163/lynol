"use client";

import { useCallback, useEffect, useId, useRef, useState } from "react";

import Link from "next/link";

import { ArrowLeftIcon, ChevronDownIcon, ChevronRightIcon, MailIcon, RefreshCwIcon, SendIcon } from "lucide-react";
import { toast } from "sonner";

import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { clientRequestID } from "@/lib/client-request-id";
import {
  OWNER_DISPATCH_BATCH_LIMIT,
  type OwnerDispatchBatch,
  type OwnerDispatchOptions,
  type OwnerDispatchPreview,
  type OwnerDispatchScope,
  ownerDispatchAPI,
} from "@/lib/finding-owner-dispatch";
import type { Task } from "@/lib/types";
import { cn, radixOverlayWasOpenAtPointerDown } from "@/lib/utils";

const DELIVERY_LABELS = {
  pending: "排队中",
  sending: "发送中",
  sent: "邮件服务器已接收",
  failed: "发送失败",
  skipped: "已跳过",
};

export function FindingOwnerDispatch({
  task,
  initialFindingIds = [],
  onUpdated,
}: {
  task?: Pick<Task, "id" | "name" | "status">;
  initialFindingIds?: string[];
  onUpdated?: () => void;
}) {
  const id = useId();
  const taskID = task ? Number(task.id) : undefined;
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState("new");
  const [options, setOptions] = useState<OwnerDispatchOptions>();
  const [optionsLoading, setOptionsLoading] = useState(false);
  const [optionsError, setOptionsError] = useState("");
  const [scope, setScope] = useState<OwnerDispatchScope["scope"]>(task ? "tasks" : "all_open");
  const [taskIDs, setTaskIDs] = useState<Set<number>>(() => new Set(taskID ? [taskID] : []));
  const [channelID, setChannelID] = useState(0);
  const [taskSearch, setTaskSearch] = useState("");
  const [preview, setPreview] = useState<OwnerDispatchPreview>();
  const [previewLoading, setPreviewLoading] = useState(false);
  const [selected, setSelected] = useState<Set<number>>(() => new Set());
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const [recipientSearch, setRecipientSearch] = useState("");
  const [batchPage, setBatchPage] = useState(0);
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);
  const [confirmation, setConfirmation] = useState<"send" | "retry" | null>(null);
  const [history, setHistory] = useState<OwnerDispatchBatch[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState("");
  const [batch, setBatch] = useState<OwnerDispatchBatch>();
  const [watch, setWatch] = useState<{ id: number }>();
  const [polling, setPolling] = useState(false);
  const requestKey = useRef("");
  const optionsRef = useRef<HTMLButtonElement>(null);
  const cancelConfirmation = useRef<HTMLButtonElement>(null);
  const onUpdatedRef = useRef(onUpdated);
  onUpdatedRef.current = onUpdated;

  const loadOptions = useCallback(async () => {
    setOptionsLoading(true);
    setOptionsError("");
    try {
      const result = await ownerDispatchAPI.options();
      setOptions(result);
      setChannelID((current) =>
        result.channels.some((channel) => channel.id === current) ? current : (result.channels[0]?.id ?? 0),
      );
      setTaskIDs((current) => new Set([...current].filter((value) => result.tasks.some((item) => item.id === value))));
    } catch (cause) {
      setOptionsError((cause as Error).message);
    } finally {
      setOptionsLoading(false);
    }
  }, []);

  const loadHistory = useCallback(async () => {
    setHistoryLoading(true);
    setHistoryError("");
    try {
      const result = await ownerDispatchAPI.list(taskID);
      setHistory(result.items);
      setBatch((current) => (current ? (result.items.find((item) => item.id === current.id) ?? current) : undefined));
    } catch (cause) {
      setHistoryError((cause as Error).message);
    } finally {
      setHistoryLoading(false);
    }
  }, [taskID]);

  useEffect(() => {
    if (open) void loadOptions();
  }, [open, loadOptions]);

  useEffect(() => {
    if (open && tab === "history") void loadHistory();
  }, [open, tab, loadHistory]);

  useEffect(() => {
    if (!open || tab !== "history" || !watch) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const expires = Date.now() + 120_000;
    setPolling(true);
    const check = async () => {
      try {
        const current = await ownerDispatchAPI.get(watch.id);
        if (!active) return;
        setBatch(current);
        setHistory((items) => [current, ...items.filter((item) => item.id !== current.id)]);
        onUpdatedRef.current?.();
        if (
          current.recipients.some((recipient) => recipient.state === "pending" || recipient.state === "sending") &&
          Date.now() < expires
        ) {
          timer = setTimeout(() => void check(), 5000);
        } else {
          setPolling(false);
        }
      } catch (cause) {
        if (active) {
          setHistoryError((cause as Error).message);
          setPolling(false);
        }
      }
    };
    timer = setTimeout(() => void check(), 1500);
    return () => {
      active = false;
      clearTimeout(timer);
      setPolling(false);
    };
  }, [open, tab, watch]);

  async function makePreview() {
    setError("");
    setPreviewLoading(true);
    try {
      const result = await ownerDispatchAPI.preview({
        scope,
        task_ids: scope === "tasks" ? [...taskIDs] : [],
        channel_id: channelID,
      });
      const initial = new Set(initialFindingIds.map(Number));
      setPreview(result);
      setSelected(
        new Set(
          result.groups
            .flatMap((group) => group.findings.map((finding) => finding.id))
            .filter((findingID) => !initial.size || initial.has(findingID))
            .slice(0, result.max_findings_per_batch ?? OWNER_DISPATCH_BATCH_LIMIT),
        ),
      );
      setExpanded(new Set());
      setRecipientSearch("");
      setBatchPage(0);
      requestKey.current = clientRequestID();
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setPreviewLoading(false);
    }
  }

  function selectFindings(ids: number[], checked: boolean) {
    const next = new Set(selected);
    for (const findingID of ids) {
      if (checked) next.add(findingID);
      else next.delete(findingID);
    }
    if (next.size > batchLimit) {
      toast.error(`每批最多 ${batchLimit} 个漏洞，请用“选择本批”分批下发。`);
      return;
    }
    setSelected(next);
  }

  const chosenGroups =
    preview?.groups.filter((group) => group.findings.some((finding) => selected.has(finding.id))) ?? [];
  const visibleGroups =
    preview?.groups.filter((group) =>
      `${group.name} ${group.email}`.toLowerCase().includes(recipientSearch.trim().toLowerCase()),
    ) ?? [];
  const batchLimit = preview?.max_findings_per_batch ?? OWNER_DISPATCH_BATCH_LIMIT;
  const visibleFindingIDs = visibleGroups.flatMap((group) => group.findings.map((finding) => finding.id));
  const batchCount = Math.max(1, Math.ceil(visibleFindingIDs.length / batchLimit));
  let selectionLabel = recipientSearch.trim() ? "仅选搜索结果" : "全选";
  if (batchCount > 1) selectionLabel = "选择本批";
  function chooseBatch(page: number) {
    setBatchPage(page);
    setSelected(new Set(visibleFindingIDs.slice(page * batchLimit, (page + 1) * batchLimit)));
  }
  const failedRecipients = batch?.recipients.filter((recipient) => recipient.state === "failed") ?? [];
  const confirmRecipients = confirmation === "retry" ? failedRecipients : chosenGroups;

  async function submit() {
    setError("");
    setSending(true);
    try {
      let result: OwnerDispatchBatch;
      if (confirmation === "retry" && batch) result = await ownerDispatchAPI.retry(batch.id);
      else if (preview) {
        result = await ownerDispatchAPI.send({
          scope: preview.scope,
          task_ids: preview.task_ids,
          channel_id: preview.channel_id,
          fingerprint: preview.fingerprint,
          request_key: requestKey.current,
          selected_finding_ids: [...selected],
        });
      } else return;
      setConfirmation(null);
      setPreview(undefined);
      setBatch(result);
      setHistory((items) => [result, ...items.filter((item) => item.id !== result.id)]);
      setTab("history");
      setWatch({ id: result.id });
      toast.success("邮件下发已加入队列", { description: "可在发送历史查看每位收件人的结果。" });
      onUpdatedRef.current?.();
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setSending(false);
    }
  }

  return (
    <>
      <Sheet
        open={open}
        onOpenChange={(value) => {
          if (!sending && !confirmation) setOpen(value);
        }}
      >
        <SheetTrigger asChild>
          <Button size="sm" variant="outline">
            <MailIcon />
            按负责人邮件下发
          </Button>
        </SheetTrigger>
        <SheetContent
          className="data-[side=right]:w-full data-[side=right]:sm:max-w-3xl"
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            optionsRef.current?.focus();
          }}
          onInteractOutside={(event) => {
            const target = event.detail.originalEvent.target as Element | null;
            if (
              sending ||
              confirmation ||
              !target?.closest?.("[data-slot='sheet-overlay']") ||
              radixOverlayWasOpenAtPointerDown()
            )
              event.preventDefault();
          }}
          onEscapeKeyDown={(event) => {
            if (sending || confirmation) event.preventDefault();
          }}
        >
          <SheetHeader className="border-b pb-3">
            <SheetTitle>按负责人邮件下发</SheetTitle>
            <SheetDescription>按漏洞中人工记录的邮箱合并，每位负责人收到一封包含所选漏洞的邮件。</SheetDescription>
            <Tabs
              value={tab}
              onValueChange={(value) => {
                setTab(value);
                setError("");
              }}
              className="mt-3"
            >
              <TabsList>
                <TabsTrigger ref={optionsRef} value="new">
                  新建下发
                </TabsTrigger>
                <TabsTrigger value="history">发送历史</TabsTrigger>
              </TabsList>
            </Tabs>
          </SheetHeader>
          <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
            {tab === "new" && (
              <div className="space-y-4">
                {optionsError && (
                  <p role="alert" className="text-destructive text-sm">
                    {optionsError}
                    <Button size="sm" variant="link" onClick={() => void loadOptions()}>
                      重试
                    </Button>
                  </p>
                )}
                {optionsLoading && !options && (
                  <div className="space-y-3">
                    <Skeleton className="h-10 w-full" />
                    <Skeleton className="h-24 w-full" />
                  </div>
                )}
                {options && !preview && (
                  <>
                    <div className="space-y-2">
                      <Label htmlFor={`${id}-scope`}>下发范围</Label>
                      <Select
                        value={scope}
                        onValueChange={(value) => setScope(value as OwnerDispatchScope["scope"])}
                        disabled={previewLoading}
                      >
                        <SelectTrigger id={`${id}-scope`} className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="tasks">指定已完成任务</SelectItem>
                          <SelectItem value="all_open">全部待处置漏洞（跨任务）</SelectItem>
                        </SelectContent>
                      </Select>
                      {!task && <p className="text-muted-foreground text-xs">此处单独选择下发范围，不沿用列表筛选。</p>}
                    </div>
                    {scope === "tasks" && (
                      <div className="space-y-2">
                        <Input
                          aria-label="搜索要下发的任务"
                          placeholder="搜索任务名称或编号"
                          value={taskSearch}
                          onChange={(event) => setTaskSearch(event.target.value)}
                          disabled={previewLoading}
                        />
                        <div className="max-h-48 overflow-y-auto rounded-md border">
                          {options.tasks
                            .filter((item) =>
                              `${item.id} ${item.name}`.toLowerCase().includes(taskSearch.trim().toLowerCase()),
                            )
                            .map((item) => (
                              <label
                                key={item.id}
                                htmlFor={`${id}-task-${item.id}`}
                                className="flex cursor-pointer items-center gap-3 border-b px-3 py-2.5 last:border-0 hover:bg-muted/50"
                              >
                                <Checkbox
                                  id={`${id}-task-${item.id}`}
                                  checked={taskIDs.has(item.id)}
                                  disabled={previewLoading}
                                  onCheckedChange={(checked) => {
                                    if (checked === true && taskIDs.size >= OWNER_DISPATCH_BATCH_LIMIT) {
                                      toast.error(`每次最多选择 ${OWNER_DISPATCH_BATCH_LIMIT} 个任务，请缩小范围。`);
                                      return;
                                    }
                                    setTaskIDs((current) => {
                                      const next = new Set(current);
                                      if (checked === true) next.add(item.id);
                                      else next.delete(item.id);
                                      return next;
                                    });
                                  }}
                                />
                                <span className="min-w-0 flex-1 truncate">{item.name || `任务 #${item.id}`}</span>
                                <span className="text-muted-foreground text-xs">#{item.id}</span>
                              </label>
                            ))}
                          {!options.tasks.length && (
                            <p className="p-3 text-muted-foreground text-sm">暂无可下发的已完成任务。</p>
                          )}
                        </div>
                        <p className="text-muted-foreground text-xs">
                          已选 {taskIDs.size} 个任务，只包含各任务自身的漏洞。
                        </p>
                        {task && task.status !== "done" && (
                          <p className="text-amber-700 text-xs">当前任务尚未完成，请完成任务后下发，或另选范围。</p>
                        )}
                      </div>
                    )}
                    <div className="space-y-2">
                      <Label htmlFor={`${id}-channel`}>发件渠道</Label>
                      <Select
                        value={channelID ? String(channelID) : ""}
                        onValueChange={(value) => setChannelID(Number(value))}
                        disabled={previewLoading || !options.channels.length}
                      >
                        <SelectTrigger id={`${id}-channel`} className="w-full">
                          <SelectValue placeholder="选择已启用的 SMTP 邮件渠道" />
                        </SelectTrigger>
                        <SelectContent>
                          {options.channels.map((channel) => (
                            <SelectItem key={channel.id} value={String(channel.id)}>
                              {channel.name}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      {!options.channels.length && (
                        <p className="text-amber-700 text-sm">
                          请先在
                          <Link href="/system/notify" className="underline" target="_blank">
                            通知设置
                          </Link>
                          配置并启用邮件渠道。
                        </p>
                      )}
                      <p className="text-muted-foreground text-xs">
                        收件人取自人工记录的邮箱；本次下发不使用渠道默认收件人和抄送人。
                      </p>
                    </div>
                    {!options.notify_enabled && (
                      <p className="rounded-md border border-amber-200 bg-amber-50 p-3 text-amber-800 text-sm dark:border-amber-900 dark:bg-amber-950 dark:text-amber-300">
                        通知总开关已关闭。请在
                        <Link href="/system/notify" target="_blank" className="underline">
                          通知设置
                        </Link>
                        启用后发送；仍可预览收件人。
                      </p>
                    )}
                    {initialFindingIds.length > 0 && (
                      <p className="text-muted-foreground text-sm">
                        预览后优先勾选列表中已选的 {initialFindingIds.length} 个漏洞，可继续调整。
                      </p>
                    )}
                    <p className="text-muted-foreground text-xs">
                      每批最多 {OWNER_DISPATCH_BATCH_LIMIT} 个漏洞。可按任务缩小范围，或在预览中按收件人分批选择。
                    </p>
                  </>
                )}
                {preview && (
                  <>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setPreview(undefined);
                        setError("");
                      }}
                    >
                      <ArrowLeftIcon />
                      重新选择范围
                    </Button>
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/20 p-3">
                      <div>
                        <p className="font-semibold text-lg">
                          {chosenGroups.length} 位收件人 · {selected.size} 个漏洞
                        </p>
                        <p className="mt-1 text-muted-foreground text-xs">
                          {preview.scope === "all_open" ? "全部待处置漏洞" : `${preview.task_ids.length} 个已完成任务`}{" "}
                          · {options?.channels.find((channel) => channel.id === preview.channel_id)?.name}
                        </p>
                      </div>
                      <Badge variant="outline">每批每人一封</Badge>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <Input
                        aria-label="搜索收件人"
                        placeholder="搜索负责人或邮箱"
                        value={recipientSearch}
                        className="min-w-48 flex-1"
                        onChange={(event) => {
                          setRecipientSearch(event.target.value);
                          setBatchPage(0);
                        }}
                      />
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={!visibleFindingIDs.length}
                        onClick={() => chooseBatch(batchPage)}
                      >
                        {selectionLabel}
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())}>
                        清空
                      </Button>
                    </div>
                    {recipientSearch && (
                      <p className="text-muted-foreground text-xs">
                        搜索只改变展示。点击“{selectionLabel}”，即可只发送给搜索到的负责人。
                      </p>
                    )}
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                      <p className="text-muted-foreground">
                        每批最多 {batchLimit} 个漏洞
                        {visibleFindingIDs.length > batchLimit &&
                          ` · 当前范围共 ${visibleFindingIDs.length} 个，分 ${batchCount} 批选择`}
                      </p>
                      {batchCount > 1 && (
                        <div className="flex items-center gap-2">
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={batchPage === 0}
                            onClick={() => chooseBatch(batchPage - 1)}
                          >
                            上一批
                          </Button>
                          <span>
                            第 {batchPage + 1} / {batchCount} 批
                          </span>
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={batchPage + 1 === batchCount}
                            onClick={() => chooseBatch(batchPage + 1)}
                          >
                            下一批
                          </Button>
                        </div>
                      )}
                    </div>
                    {batchCount > 1 && (
                      <p className="text-muted-foreground text-xs">
                        每批单独确认发送；本批加入队列后，可重新预览并选择下一批。
                      </p>
                    )}
                    <div className="max-h-[50vh] overflow-y-auto rounded-lg border">
                      {visibleGroups.map((group) => {
                        const count = group.findings.filter((finding) => selected.has(finding.id)).length;
                        const allSelected = count === group.findings.length;
                        const expandedGroup = expanded.has(group.email);
                        return (
                          <div key={group.email} className="border-b last:border-b-0">
                            <div className="flex items-start gap-3 p-3 hover:bg-muted/30">
                              <Checkbox
                                className="mt-1"
                                aria-label={`选择 ${group.name} ${group.email} 的全部 ${group.findings.length} 个漏洞`}
                                checked={count > 0 && !allSelected ? "indeterminate" : allSelected}
                                onCheckedChange={(checked) =>
                                  selectFindings(
                                    group.findings.map((finding) => finding.id),
                                    checked === true,
                                  )
                                }
                              />
                              <button
                                type="button"
                                className="flex min-w-0 flex-1 items-start justify-between gap-2 text-left"
                                aria-expanded={expandedGroup}
                                onClick={() =>
                                  setExpanded((current) => {
                                    const next = new Set(current);
                                    if (next.has(group.email)) next.delete(group.email);
                                    else next.add(group.email);
                                    return next;
                                  })
                                }
                              >
                                <span className="min-w-0">
                                  <span className="block font-medium">{group.name}</span>
                                  <span className="block break-all text-muted-foreground text-xs">{group.email}</span>
                                  <span className="mt-1.5 flex flex-wrap gap-1.5">
                                    {Object.entries(group.severity_counts)
                                      .filter(([, count]) => count > 0)
                                      .map(([severity, count]) => (
                                        <span key={severity} className="inline-flex items-center gap-1">
                                          <StatusBadge domain="severity" value={severity} />
                                          <span className="text-muted-foreground text-xs">{count}</span>
                                        </span>
                                      ))}
                                  </span>
                                </span>
                                <span className="flex shrink-0 items-center gap-1 text-muted-foreground text-xs">
                                  已选 {count}/{group.findings.length}
                                  {expandedGroup ? (
                                    <ChevronDownIcon className="size-4" />
                                  ) : (
                                    <ChevronRightIcon className="size-4" />
                                  )}
                                </span>
                              </button>
                            </div>
                            {expandedGroup && (
                              <div className="max-h-72 space-y-1 overflow-y-auto border-t bg-muted/10 p-3">
                                {group.findings.map((finding) => (
                                  <div
                                    key={finding.id}
                                    className="flex items-start gap-3 rounded p-2 hover:bg-muted/40"
                                  >
                                    <Checkbox
                                      className="mt-0.5"
                                      checked={selected.has(finding.id)}
                                      aria-label={`选择漏洞 #${finding.id} ${finding.name}`}
                                      onCheckedChange={(checked) => selectFindings([finding.id], checked === true)}
                                    />
                                    <div className="min-w-0 flex-1">
                                      <Link
                                        href={`/function/findings/detail?id=${finding.id}${finding.task_id > 0 ? `&from_task=${finding.task_id}&from_tab=findings` : ""}`}
                                        target="_blank"
                                        className="font-medium hover:underline"
                                      >
                                        #{finding.id} {finding.name || finding.vulnclass}
                                      </Link>
                                      <p className="mt-1 text-muted-foreground text-xs">
                                        {finding.task_name || `任务 #${finding.task_id}`} ·{" "}
                                        {finding.assets.join("、") || "未关联资产"}
                                      </p>
                                      {finding.dispatched_at && (
                                        <p className="mt-1 text-muted-foreground text-xs">
                                          同一轮保留首次下发时间。复测仍可复现或漏洞重开后，邮件可记录新一轮下发时间。
                                        </p>
                                      )}
                                    </div>
                                    <StatusBadge domain="severity" value={finding.severity} />
                                  </div>
                                ))}
                              </div>
                            )}
                          </div>
                        );
                      })}
                      {!visibleGroups.length && (
                        <p className="px-3 py-8 text-center text-muted-foreground">
                          {preview.groups.length ? "没有匹配的收件人" : "此范围没有可发送的负责人邮箱"}
                        </p>
                      )}
                    </div>
                    {preview.missing_email.length > 0 && (
                      <details className="rounded-lg border border-amber-200 bg-amber-50/50 dark:border-amber-900 dark:bg-amber-950/30">
                        <summary className="cursor-pointer p-3 text-amber-800 text-sm dark:text-amber-300">
                          待补充邮箱 {preview.missing_email.length} 个漏洞 · 本次跳过
                        </summary>
                        <div className="max-h-48 overflow-y-auto border-t px-3">
                          {preview.missing_email.map((finding) => (
                            <div
                              key={finding.id}
                              className="flex items-start justify-between gap-2 border-b py-2 last:border-0"
                            >
                              <div className="min-w-0">
                                <p className="truncate text-sm">
                                  #{finding.id} {finding.name}
                                </p>
                                <p className="text-muted-foreground text-xs">
                                  {finding.contact_name || "未记录负责人"} · {finding.reason}
                                </p>
                              </div>
                              <Link
                                href={`/function/findings/detail?id=${finding.id}${finding.task_id > 0 ? `&from_task=${finding.task_id}&from_tab=findings` : ""}`}
                                target="_blank"
                                className="shrink-0 text-sm underline"
                              >
                                补充邮箱
                              </Link>
                            </div>
                          ))}
                        </div>
                        <p className="px-3 py-2 text-muted-foreground text-xs">
                          补充后重新预览；不会自动改用组织负责人邮箱。
                        </p>
                      </details>
                    )}
                    {preview.excluded > 0 && (
                      <p className="text-muted-foreground text-xs">
                        已排除 {preview.excluded} 个已关闭、误报、重复、忽略等无需处置的漏洞。
                      </p>
                    )}
                  </>
                )}
                {error && !confirmation && (
                  <p role="alert" className="text-destructive text-sm">
                    {error}
                  </p>
                )}
              </div>
            )}
            {tab === "history" && (
              <div className="space-y-4">
                <div className="flex items-center justify-between gap-2">
                  <p className="text-muted-foreground text-xs">
                    {task ? "当前任务相关的下发记录" : "所有负责人邮件下发记录"}
                  </p>
                  <Button size="sm" variant="ghost" disabled={historyLoading} onClick={() => void loadHistory()}>
                    <RefreshCwIcon className={cn("size-3.5", historyLoading && "animate-spin")} />
                    刷新
                  </Button>
                </div>
                {historyError && (
                  <p role="alert" className="text-destructive text-sm">
                    {historyError}
                  </p>
                )}
                {historyLoading && !history.length && (
                  <div className="space-y-3">
                    <Skeleton className="h-16 w-full" />
                    <Skeleton className="h-16 w-full" />
                  </div>
                )}
                {!batch && (
                  <div className="overflow-hidden rounded-lg border">
                    {history.map((item) => (
                      <button
                        key={item.id}
                        type="button"
                        className="flex w-full flex-wrap items-center justify-between gap-2 border-b p-3 text-left last:border-0 hover:bg-muted/30"
                        onClick={() => {
                          setBatch(item);
                          setWatch({ id: item.id });
                        }}
                      >
                        <span>
                          <span className="block font-medium">
                            #{item.id} · {item.recipient_count} 封邮件 · {item.total} 个漏洞
                          </span>
                          <span className="text-muted-foreground text-xs">
                            {new Date(item.created_at).toLocaleString("zh-CN")} · {item.channel_name}
                          </span>
                        </span>
                        <span className="flex items-center gap-2 text-xs">
                          <span>已接收 {item.recipients.filter((recipient) => recipient.state === "sent").length}</span>
                          {item.recipients.some((recipient) => recipient.state === "failed") && (
                            <span className="text-destructive">
                              失败 {item.recipients.filter((recipient) => recipient.state === "failed").length}
                            </span>
                          )}
                          <ChevronRightIcon className="size-4" />
                        </span>
                      </button>
                    ))}
                    {!history.length && !historyLoading && (
                      <p className="p-8 text-center text-muted-foreground">暂无邮件下发记录。</p>
                    )}
                  </div>
                )}
                {batch && (
                  <>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setBatch(undefined);
                        setWatch(undefined);
                      }}
                    >
                      <ArrowLeftIcon />
                      返回发送历史
                    </Button>
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div>
                        <h3 className="font-semibold">
                          下发 #{batch.id} · {batch.recipient_count} 封邮件
                        </h3>
                        <p className="mt-1 text-muted-foreground text-xs">
                          {new Date(batch.created_at).toLocaleString("zh-CN")} · {batch.channel_name}
                        </p>
                      </div>
                      {failedRecipients.length > 0 && (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => {
                            setError("");
                            setConfirmation("retry");
                          }}
                        >
                          重试失败（{failedRecipients.length}）
                        </Button>
                      )}
                    </div>
                    <div className="space-y-2">
                      {batch.recipients.map((recipient) => (
                        <details key={recipient.id} className="rounded-lg border">
                          <summary className="flex cursor-pointer list-none flex-wrap items-center justify-between gap-3 p-3">
                            <span className="min-w-0">
                              <span className="block font-medium">
                                {recipient.name} · {recipient.findings.length} 个漏洞
                              </span>
                              <span className="block break-all text-muted-foreground text-xs">{recipient.email}</span>
                            </span>
                            <Badge
                              variant="outline"
                              className={cn(
                                recipient.state === "sent" &&
                                  "border-emerald-200 text-emerald-700 dark:text-emerald-400",
                                recipient.state === "failed" && "border-red-200 text-destructive",
                              )}
                            >
                              {DELIVERY_LABELS[recipient.state]}
                            </Badge>
                          </summary>
                          <div className="space-y-2 border-t p-3">
                            <p className="text-muted-foreground text-xs">
                              已尝试 {recipient.attempts} 次
                              {recipient.sent_at
                                ? ` · 接收时间 ${new Date(recipient.sent_at).toLocaleString("zh-CN")}`
                                : ""}
                            </p>
                            {recipient.last_error && (
                              <p className="break-words text-destructive text-sm">{recipient.last_error}</p>
                            )}
                            <div className="max-h-60 space-y-2 overflow-y-auto">
                              {recipient.findings.map((finding) => (
                                <div key={finding.id} className="flex items-start gap-2 text-sm">
                                  <StatusBadge domain="severity" value={finding.severity} />
                                  <span className="min-w-0">
                                    <span className="block">
                                      #{finding.id} {finding.name || finding.vulnclass}
                                    </span>
                                    <span className="text-muted-foreground text-xs">
                                      {finding.task_name || `任务 #${finding.task_id}`}
                                    </span>
                                  </span>
                                </div>
                              ))}
                            </div>
                          </div>
                        </details>
                      ))}
                    </div>
                    <p className="text-muted-foreground text-xs">
                      保留确认时的收件人和漏洞内容。“邮件服务器已接收”不代表对方已阅读。
                    </p>
                    {polling && (
                      <p className="text-muted-foreground text-xs" aria-live="polite">
                        正在更新发送结果，最多跟踪 2 分钟；离开页面不影响已排队邮件。
                      </p>
                    )}
                  </>
                )}
              </div>
            )}
          </div>
          {tab === "new" && (
            <SheetFooter className="border-t bg-background">
              {preview ? (
                <>
                  <p className="text-muted-foreground text-xs">
                    邮件服务器接收后，按本轮首次下发时间补记，保留同一轮已有记录。
                  </p>
                  {options?.notify_enabled === false && (
                    <p className="text-amber-700 text-xs">
                      通知总开关已关闭，请在
                      <Link href="/system/notify" target="_blank" className="underline">
                        通知设置
                      </Link>
                      启用后重新打开本面板。
                    </p>
                  )}
                  <Button
                    disabled={!selected.size || options?.notify_enabled !== true || sending}
                    onClick={() => {
                      setError("");
                      setConfirmation("send");
                    }}
                  >
                    <SendIcon />
                    确认下发 {chosenGroups.length} 封邮件
                  </Button>
                </>
              ) : (
                <Button
                  disabled={
                    !options ||
                    optionsLoading ||
                    previewLoading ||
                    !channelID ||
                    (scope === "tasks" &&
                      ![...taskIDs].some((value) => options.tasks.some((item) => item.id === value)))
                  }
                  onClick={() => void makePreview()}
                >
                  {previewLoading ? "正在汇总负责人…" : "预览收件人与漏洞"}
                </Button>
              )}
            </SheetFooter>
          )}
        </SheetContent>
      </Sheet>
      <Dialog
        open={confirmation !== null}
        onOpenChange={(value) => {
          if (!value && !sending) setConfirmation(null);
        }}
      >
        <DialogContent
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            cancelConfirmation.current?.focus();
          }}
          onEscapeKeyDown={(event) => {
            if (sending) event.preventDefault();
          }}
          onInteractOutside={(event) => {
            if (sending) event.preventDefault();
          }}
        >
          <DialogHeader>
            <DialogTitle>
              {confirmation === "retry"
                ? `重试 ${failedRecipients.length} 封失败邮件？`
                : `发送 ${chosenGroups.length} 封负责人邮件？`}
            </DialogTitle>
            <DialogDescription>
              {confirmation === "retry"
                ? "将按原收件人与内容重试，仅重试失败项，已接收邮件不会重发。"
                : "每位收件人只会收到本次勾选且归其负责的漏洞。确认后进入发送队列。"}
            </DialogDescription>
          </DialogHeader>
          <div className="max-h-64 space-y-2 overflow-y-auto rounded-md border p-3">
            {confirmRecipients.map((recipient) => (
              <div key={recipient.email} className="flex items-start justify-between gap-3 text-sm">
                <span className="min-w-0">
                  <span className="block font-medium">{recipient.name}</span>
                  <span className="block break-all text-muted-foreground text-xs">{recipient.email}</span>
                </span>
                <span className="shrink-0">
                  {confirmation === "retry"
                    ? recipient.findings.length
                    : recipient.findings.filter((finding) => selected.has(finding.id)).length}{" "}
                  个漏洞
                </span>
              </div>
            ))}
          </div>
          {error && (
            <p role="alert" className="text-destructive text-sm">
              {error}
            </p>
          )}
          <DialogFooter>
            <Button ref={cancelConfirmation} variant="outline" disabled={sending} onClick={() => setConfirmation(null)}>
              返回核对
            </Button>
            <Button disabled={sending} onClick={() => void submit()}>
              {sending ? "正在提交…" : `确认发送 ${confirmRecipients.length} 封邮件`}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
