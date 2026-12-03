"use client";

import { useEffect, useRef, useState } from "react";

import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { clientRequestID } from "@/lib/client-request-id";
import {
  type FindingPrimaryAsset,
  type OrgAssignmentPreview,
  type OrgDirectory,
  orgAPI,
  orgAssignmentAPI,
  orgFindingAssetAPI,
} from "@/lib/org";
import { refreshOrganizationStatistics } from "@/lib/org-statistics";
import type { Finding } from "@/lib/types";
import { radixOverlayWasOpenAtPointerDown } from "@/lib/utils";

export function FindingDepartmentField({ finding, onSaved }: { finding: Finding; onSaved: () => void }) {
  const attribution = finding.org_attribution;
  const [open, setOpen] = useState(false);
  const [discard, setDiscard] = useState(false);
  const [directory, setDirectory] = useState<OrgDirectory>();
  const [primary, setPrimary] = useState<FindingPrimaryAsset>();
  const [department, setDepartment] = useState("");
  const [line, setLine] = useState("none");
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [preview, setPreview] = useState<OrgAssignmentPreview>();
  const [overwrite, setOverwrite] = useState(false);
  const key = useRef("");
  const trigger = useRef<HTMLButtonElement>(null);
  const departmentTrigger = useRef<HTMLButtonElement>(null);
  const continueButton = useRef<HTMLButtonElement>(null);
  const initialDepartment = String(attribution?.department_id ?? "");
  const initialLine = String(attribution?.business_line_id ?? "none");
  const dirty = department !== initialDepartment || line !== initialLine;
  const canEdit = !!directory?.can_edit && !finding.inherited;
  const target = directory?.departments.find((item) => String(item.id) === department)?.name;
  const targetLine = directory?.business_lines.find((item) => String(item.id) === line)?.name;

  useEffect(() => {
    if (open && !loading) departmentTrigger.current?.focus();
  }, [open, loading]);

  async function openDrawer() {
    setOpen(true);
    setDepartment(initialDepartment);
    setLine(initialLine);
    setPreview(undefined);
    setOverwrite(false);
    setError("");
    setDirectory(undefined);
    setPrimary(undefined);
    setLoading(true);
    key.current = clientRequestID();
    try {
      const [nextDirectory, nextPrimary] = await Promise.all([
        orgAPI.directory(),
        orgFindingAssetAPI.get(finding.finding_id ?? finding.id),
      ]);
      setDirectory(nextDirectory);
      setPrimary(nextPrimary);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }

  function changeOpen(value: boolean) {
    if (value) void openDrawer();
    else if (!busy && !discard) {
      if (dirty) setDiscard(true);
      else setOpen(false);
    }
  }

  async function review() {
    if (!primary?.asset_id) return;
    setBusy(true);
    setError("");
    try {
      setPreview(
        await orgAssignmentAPI.preview({
          selection: { mode: "ids", ids: [primary.asset_id], expected_count: 1 },
          department_id: Number(department),
          business_line_id: line === "none" ? null : Number(line),
          scope: "all_open",
          backdate_first_assignment: false,
          generated_rules: [],
        }),
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function save() {
    if (!preview) return;
    setBusy(true);
    setError("");
    try {
      const result = await orgAssignmentAPI.confirm(preview.token, key.current, overwrite, false);
      setOpen(false);
      onSaved();
      refreshOrganizationStatistics();
      toast.success("归属部门已保存，统计将在重算完成后更新", {
        duration: 8000,
        action: {
          label: "撤销",
          onClick: async () => {
            try {
              await orgAssignmentAPI.undo(result.operation_id, clientRequestID());
              onSaved();
              refreshOrganizationStatistics();
              toast.success("已撤销归属调整");
            } catch (e) {
              toast.error((e as Error).message);
            }
          },
        },
      });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Sheet open={open} onOpenChange={changeOpen}>
        <SheetTrigger asChild>
          <Button
            ref={trigger}
            size="sm"
            variant="outline"
            className="h-auto min-h-7 max-w-full whitespace-normal text-right"
            disabled={finding.inherited}
            title={finding.inherited ? "继承的漏洞请在来源任务中编辑" : "修改归属部门"}
          >
            {attribution?.department_name ?? "设置归属部门"}
            {attribution?.department_active === false && "（已停用）"}
          </Button>
        </SheetTrigger>
        <SheetContent
          className="data-[side=right]:w-full sm:max-w-lg"
          onInteractOutside={(event) => {
            const target = event.detail.originalEvent.target as Element | null;
            if (!target?.closest?.("[data-slot='sheet-overlay']") || discard || radixOverlayWasOpenAtPointerDown())
              event.preventDefault();
          }}
          onEscapeKeyDown={(event) => {
            if (discard || busy) event.preventDefault();
          }}
        >
          <SheetHeader>
            <SheetTitle>漏洞归属部门</SheetTitle>
            <SheetDescription>沿用归属主资产的部门和业务线，修改从保存时生效，已有历史报表保持不变。</SheetDescription>
          </SheetHeader>
          <div className="flex-1 space-y-4 overflow-auto px-4">
            {loading && <Skeleton className="h-36 w-full" />}
            {!loading && directory && primary && (
              <>
                <p className="break-all text-sm">
                  主资产：
                  {primary.candidates.find((item) => item.asset_id === primary.asset_id)?.identifier || "待确认"}
                </p>
                {!primary.asset_id ? (
                  <div className="space-y-2 rounded-lg border p-3 text-sm">
                    <p>请先确认归属主资产，再设置部门。多个关联资产不会重复计算漏洞。</p>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setOpen(false);
                        document.getElementById("finding-primary-asset-edit")?.click();
                      }}
                    >
                      确认归属主资产
                    </Button>
                  </div>
                ) : (
                  <>
                    <div className="space-y-2">
                      <Label htmlFor="finding-department">所属部门</Label>
                      <Select
                        value={department}
                        disabled={!canEdit || busy || !!preview}
                        onValueChange={(value) => {
                          setDepartment(value);
                          setLine("none");
                        }}
                      >
                        <SelectTrigger ref={departmentTrigger} id="finding-department" className="w-full">
                          <SelectValue placeholder="请选择部门" />
                        </SelectTrigger>
                        <SelectContent>
                          {directory.departments
                            .filter((item) => item.active || String(item.id) === department)
                            .map((item) => (
                              <SelectItem key={item.id} value={String(item.id)} disabled={!item.active}>
                                {item.name}
                                {!item.active && "（已停用）"}
                              </SelectItem>
                            ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-2">
                      <Label htmlFor="finding-business-line">业务线（可选）</Label>
                      <Select
                        value={line}
                        disabled={!department || !canEdit || busy || !!preview}
                        onValueChange={setLine}
                      >
                        <SelectTrigger id="finding-business-line" className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="none">仅归属部门</SelectItem>
                          {directory.business_lines
                            .filter(
                              (item) =>
                                String(item.department_id) === department && (item.active || String(item.id) === line),
                            )
                            .map((item) => (
                              <SelectItem key={item.id} value={String(item.id)} disabled={!item.active}>
                                {item.name}
                                {!item.active && "（已停用）"}
                              </SelectItem>
                            ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <p className="text-muted-foreground text-xs">
                      同一主资产上的待处置漏洞会一起划归；负责人按所选业务线、部门和兜底设置解析。
                    </p>
                    {!canEdit && <p className="text-muted-foreground text-xs">需要管理员权限才能修改归属。</p>}
                  </>
                )}
                {preview && (
                  <div className="space-y-3 rounded-lg border p-3 text-sm" role="status">
                    <p className="font-medium">
                      将划归到 {target}
                      {targetLine ? ` / ${targetLine}` : ""}
                    </p>
                    <p>
                      影响 {preview.asset_count} 个资产、{preview.affected_open} 个待处置漏洞。
                    </p>
                    {preview.rule_conflicts > 0 && (
                      <p className="text-amber-700">此次手动划归与现有规则不同，后续规则不会覆盖本次归属。</p>
                    )}
                    {preview.already_assigned > 0 && (
                      <>
                        {preview.transfers.map((item) => (
                          <p key={`${item.department_id}:${item.business_line_id}`}>
                            {directory.departments.find((dep) => dep.id === item.department_id)?.name || "部门未归属"}
                            {item.business_line_id
                              ? ` / ${directory.business_lines.find((business) => business.id === item.business_line_id)?.name || `#${item.business_line_id}`}`
                              : ""}
                            {" → "}
                            {target}
                            {targetLine ? ` / ${targetLine}` : ""}
                          </p>
                        ))}
                        <label className="flex items-start gap-2">
                          <input
                            type="checkbox"
                            className="mt-1"
                            checked={overwrite}
                            disabled={busy}
                            onChange={(event) => setOverwrite(event.target.checked)}
                          />
                          <span>我已核对影响范围，同意调整已有归属</span>
                        </label>
                      </>
                    )}
                  </div>
                )}
              </>
            )}
            {error && (
              <p role="alert" className="text-destructive text-sm">
                {error}
              </p>
            )}
          </div>
          <SheetFooter className="border-t bg-background">
            {preview ? (
              <>
                <Button disabled={busy || (preview.already_assigned > 0 && !overwrite)} onClick={() => void save()}>
                  {busy ? "保存中…" : "保存归属"}
                </Button>
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    setPreview(undefined);
                    setOverwrite(false);
                    key.current = clientRequestID();
                    setError("");
                  }}
                >
                  返回修改
                </Button>
              </>
            ) : (
              <Button
                disabled={!canEdit || !primary?.asset_id || !dirty || !department || busy}
                onClick={() => void review()}
              >
                {busy ? "预览中…" : "预览影响范围"}
              </Button>
            )}
          </SheetFooter>
        </SheetContent>
      </Sheet>
      {attribution?.business_line_name && (
        <span className="text-muted-foreground text-xs">{attribution.business_line_name}</span>
      )}
      <Dialog open={discard} onOpenChange={setDiscard}>
        <DialogContent
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            continueButton.current?.focus();
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            if (open) departmentTrigger.current?.focus();
            else trigger.current?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>放弃修改？</DialogTitle>
            <DialogDescription>尚未保存的部门与业务线选择会丢失。</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button ref={continueButton} variant="outline" onClick={() => setDiscard(false)}>
              继续编辑
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                setDiscard(false);
                setOpen(false);
              }}
            >
              放弃
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
