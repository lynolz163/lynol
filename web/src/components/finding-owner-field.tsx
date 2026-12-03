"use client";

import { useEffect, useId, useRef, useState } from "react";

import { toast } from "sonner";

import { SearchChoice } from "@/app/(main)/settings/org/form";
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
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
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
import { type OrgCommand, type OrgDirectory, type OrgImpact, type OrgScope, orgAPI } from "@/lib/org";
import { refreshOrganizationStatistics } from "@/lib/org-statistics";
import type { Finding } from "@/lib/types";
import { radixOverlayWasOpenAtPointerDown } from "@/lib/utils";

// Owners continue to resolve through the asset's business line and department.
// Editing here uses the same temporal organization service as the settings page.
export function FindingOwnerField({ finding, onSaved }: { finding: Finding; onSaved: () => void }) {
  const fieldID = useId();
  const attribution = finding.org_attribution;
  const [directory, setDirectory] = useState<OrgDirectory>();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState<number | null>(null);
  const [scope, setScope] = useState<OrgScope>("future_findings");
  const [otherDepartments, setOtherDepartments] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [discard, setDiscard] = useState(false);
  const [confirmation, setConfirmation] = useState<{ command: OrgCommand; impact: OrgImpact }>();
  const requestKey = useRef("");
  const continueButton = useRef<HTMLButtonElement>(null);
  const errorRef = useRef<HTMLParagraphElement>(null);
  const line = directory?.business_lines.find((item) => item.id === attribution?.business_line_id);
  const department = directory?.departments.find((item) => item.id === attribution?.department_id);
  const target = attribution?.business_line_id ? line : department;
  const kind = attribution?.business_line_id ? "business_line" : "department";
  const targetLabel = kind === "business_line" ? "业务线主负责人" : "部门负责人";
  const initialOwner = line ? line.primary_id : (department?.head_id ?? null);
  const dirty = !!target && selected !== initialOwner;
  let disabledReason: string;
  if (finding.inherited) disabledReason = "继承的漏洞请在来源任务中编辑";
  else if (!attribution?.department_id) disabledReason = "请先设置漏洞归属部门";
  else if (directory && !directory.can_edit) disabledReason = "需要管理员权限才能配置负责人";
  else if (target?.active === false) disabledReason = "所属业务线或部门已停用，请先调整资产归属";
  else disabledReason = "";

  useEffect(() => {
    orgAPI.directory().then(setDirectory, () => undefined);
  }, []);

  useEffect(() => {
    if (open && !loading && target) document.getElementById(fieldID)?.focus();
  }, [open, loading, target, fieldID]);

  useEffect(() => {
    if (error && open) errorRef.current?.scrollIntoView({ block: "nearest" });
  }, [error, open]);

  async function openDrawer() {
    setOpen(true);
    setLoading(true);
    setDirectory(undefined);
    setError("");
    setConfirmation(undefined);
    setScope("future_findings");
    setOtherDepartments(false);
    requestKey.current = clientRequestID();
    try {
      const current = await orgAPI.directory();
      setDirectory(current);
      const currentLine = current.business_lines.find((item) => item.id === attribution?.business_line_id);
      const currentDepartment = current.departments.find((item) => item.id === attribution?.department_id);
      setSelected(currentLine ? currentLine.primary_id : (currentDepartment?.head_id ?? null));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }

  function changeOpen(value: boolean) {
    if (value) {
      void openDrawer();
      return;
    }
    if (saving || confirmation || discard) return;
    if (dirty && !loading) setDiscard(true);
    else setOpen(false);
  }

  async function preview() {
    if (!target || !dirty) return;
    setSaving(true);
    setError("");
    const command: OrgCommand = {
      kind,
      action: "save",
      id: target.id,
      revision: target.revision,
      data: { ...target, [kind === "business_line" ? "primary_id" : "head_id"]: selected },
      scope,
      idempotency_key: requestKey.current,
    };
    try {
      const impact = await orgAPI.impact(command);
      setConfirmation({ command, impact });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function save() {
    if (!confirmation) return;
    setSaving(true);
    setError("");
    try {
      const result = await orgAPI.change({ ...confirmation.command, confirm_impact: true });
      setConfirmation(undefined);
      setOpen(false);
      onSaved();
      refreshOrganizationStatistics();
      toast.success(
        scope === "future_findings"
          ? "负责人已保存，仅对新漏洞生效；当前漏洞保持原负责人"
          : "负责人已保存，历史记录保持不变",
        {
          duration: 8000,
          action: {
            label: "撤销",
            onClick: () => {
              void orgAPI.undo(result.operation_id).then(
                () => {
                  onSaved();
                  refreshOrganizationStatistics();
                  void orgAPI.directory().then(setDirectory, () => undefined);
                  toast.success("负责人变更已撤销，历史记录保留", { duration: 5000 });
                },
                (e) => toast.error(`撤销失败：${(e as Error).message}`),
              );
            },
          },
        },
      );
      void orgAPI.directory().then(setDirectory, () => undefined);
    } catch (e) {
      setConfirmation(undefined);
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  const selectedName = selected
    ? (directory?.people.find((person) => person.id === selected)?.name ?? `#${selected}`)
    : "暂不设置";

  return (
    <>
      <span>
        {attribution?.owner_name ? attribution.owner_name : "负责人未指派"}
        {attribution?.owner_active === false && "（已停用）"}
      </span>
      <Sheet open={open} onOpenChange={changeOpen}>
        <SheetTrigger asChild>
          <Button size="sm" variant="outline" disabled={!!disabledReason} title={disabledReason || undefined}>
            配置负责人
          </Button>
        </SheetTrigger>
        <SheetContent
          className="data-[side=right]:w-full sm:max-w-lg"
          onInteractOutside={(event) => {
            const targetElement = event.detail.originalEvent.target as Element | null;
            if (
              !targetElement?.closest?.("[data-slot='sheet-overlay']") ||
              discard ||
              confirmation ||
              radixOverlayWasOpenAtPointerDown()
            )
              event.preventDefault();
          }}
          onEscapeKeyDown={(event) => {
            if (discard || confirmation || saving) event.preventDefault();
          }}
        >
          <SheetHeader>
            <SheetTitle>配置漏洞负责人</SheetTitle>
            <SheetDescription>沿用所属业务线或部门的负责人设置，保存前确认影响范围。</SheetDescription>
          </SheetHeader>
          <div className="flex-1 space-y-5 overflow-auto px-4 text-sm">
            {loading && (
              <div className="space-y-3">
                <Skeleton className="h-5 w-40" />
                <Skeleton className="h-10 w-full" />
              </div>
            )}
            {!loading && target && (
              <>
                <p className="rounded-md bg-muted p-3">
                  当前{kind === "business_line" ? "业务线" : "部门"}：{target.name}。这里修改{targetLabel}，同属该
                  {kind === "business_line" ? "业务线" : "部门"}的其他漏洞也可能受影响。
                </p>
                <div className="space-y-2">
                  <Label htmlFor={fieldID}>{targetLabel}</Label>
                  <SearchChoice
                    id={fieldID}
                    label={targetLabel}
                    value={selected ? [selected] : []}
                    options={(directory?.people ?? [])
                      .filter(
                        (person) =>
                          person.active &&
                          person.id !== line?.backup_id &&
                          (otherDepartments || person.department_id === department?.id || person.id === selected),
                      )
                      .map((person) => ({ id: person.id, name: person.name, detail: person.email }))}
                    onChange={(ids) => {
                      setSelected(ids[0] ?? null);
                      requestKey.current = clientRequestID();
                      setError("");
                    }}
                    disabled={saving || !directory?.can_edit || !target.active}
                  />
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id={`${fieldID}-others`}
                      checked={otherDepartments}
                      onCheckedChange={(value) => setOtherDepartments(value === true)}
                      disabled={saving}
                    />
                    <Label htmlFor={`${fieldID}-others`} className="text-xs">
                      显示其他部门人员
                    </Label>
                  </div>
                  <p className="text-muted-foreground text-xs">
                    {line
                      ? "暂不设置时，依次使用业务线备选负责人、部门负责人、兜底处理人。"
                      : "暂不设置时，沿用兜底处理人；已配置业务线主负责人或备选负责人的漏洞不受影响。"}
                  </p>
                  {selected && !directory?.people.find((person) => person.id === selected)?.active && (
                    <p className="text-amber-700 text-xs">当前配置的人员已停用，请选择已启用人员，或选择暂不设置。</p>
                  )}
                </div>
                <fieldset className="space-y-3">
                  <legend className="font-medium">生效范围</legend>
                  <RadioGroup
                    value={scope}
                    onValueChange={(value: OrgScope) => {
                      setScope(value);
                      requestKey.current = clientRequestID();
                    }}
                    disabled={saving}
                  >
                    <div className="flex items-start gap-2">
                      <RadioGroupItem value="future_findings" id={`${fieldID}-future`} className="mt-0.5" />
                      <Label htmlFor={`${fieldID}-future`} className="block leading-5">
                        仅对新漏洞生效
                        <span className="block text-muted-foreground text-xs">当前这条漏洞保持原负责人。</span>
                      </Label>
                    </div>
                    <div className="flex items-start gap-2">
                      <RadioGroupItem value="all_open" id={`${fieldID}-all`} className="mt-0.5" />
                      <Label htmlFor={`${fieldID}-all`} className="block leading-5">
                        同时更新存量漏洞
                        <span className="block text-muted-foreground text-xs">
                          包括当前漏洞及同归属的其他漏洞，已记录的历史不变。
                        </span>
                      </Label>
                    </div>
                  </RadioGroup>
                </fieldset>
                {disabledReason && <p className="text-muted-foreground text-xs">{disabledReason}</p>}
              </>
            )}
            {!loading && !target && !error && (
              <p className="text-muted-foreground">请先设置漏洞归属部门，再配置负责人。</p>
            )}
            {error && (
              <p ref={errorRef} role="alert" className="text-destructive text-sm">
                {error}
              </p>
            )}
          </div>
          <SheetFooter className="border-t bg-background">
            <Button
              onClick={() => void preview()}
              disabled={loading || saving || !dirty || !directory?.can_edit || !target?.active}
            >
              {saving ? "保存中…" : "保存"}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
      <Dialog
        open={!!confirmation}
        onOpenChange={(value) => {
          if (!value && !saving) setConfirmation(undefined);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>确认负责人变更</DialogTitle>
            <DialogDescription>
              {target?.name}的{targetLabel}将改为“{selectedName}”。
              {kind === "business_line"
                ? `该业务线有 ${confirmation?.impact.open ?? 0} 个待处置漏洞。`
                : `部门内有 ${confirmation?.impact.open ?? 0} 个待处置漏洞，其中沿用部门负责人的漏洞会随之变更。`}
              {scope === "future_findings"
                ? "此次仅对新漏洞生效，当前漏洞不变。"
                : "此次同时更新存量漏洞的当前负责人。"}
              已记录的历史和已生成报告保持不变。
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirmation(undefined)} disabled={saving}>
              继续编辑
            </Button>
            <Button onClick={() => void save()} disabled={saving}>
              {saving && "保存中…"}
              {!saving && (scope === "future_findings" ? "保存，仅对新漏洞生效" : "保存并更新存量负责人")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={discard} onOpenChange={setDiscard}>
        <DialogContent
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            continueButton.current?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>放弃修改？</DialogTitle>
            <DialogDescription>尚未保存的负责人选择会丢失。</DialogDescription>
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
