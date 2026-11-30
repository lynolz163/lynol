"use client";

import { type FormEvent, useEffect, useId, useRef, useState } from "react";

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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
import { api } from "@/lib/api";
import type { FindingManualContact } from "@/lib/types";
import { radixOverlayWasOpenAtPointerDown } from "@/lib/utils";

export function FindingManualContactField({
  findingId,
  readOnly = false,
  onSaved,
}: {
  findingId: string;
  readOnly?: boolean;
  onSaved: () => void;
}) {
  const id = useId();
  const [contact, setContact] = useState<FindingManualContact>();
  const [loadError, setLoadError] = useState("");
  const [open, setOpen] = useState(false);
  const [discard, setDiscard] = useState(false);
  const [clear, setClear] = useState(false);
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [fieldErrors, setFieldErrors] = useState({ name: "", email: "" });
  const trigger = useRef<HTMLButtonElement>(null);
  const nameInput = useRef<HTMLInputElement>(null);
  const emailInput = useRef<HTMLInputElement>(null);
  const continueButton = useRef<HTMLButtonElement>(null);
  const dirty = !!contact && (name.trim() !== contact.name || email.trim() !== contact.email);

  useEffect(() => {
    let active = true;
    setLoadError("");
    api.findingManualContact(findingId).then(
      (value) => {
        if (active) setContact(value);
      },
      (e: Error) => {
        if (active) setLoadError(e.message);
      },
    );
    return () => {
      active = false;
    };
  }, [findingId]);

  function changeOpen(value: boolean) {
    if (value && contact) {
      setName(contact.name);
      setEmail(contact.email);
      setError("");
      setFieldErrors({ name: "", email: "" });
      setOpen(true);
    } else if (!saving && !discard && !clear) {
      if (dirty) setDiscard(true);
      else setOpen(false);
    }
  }

  async function persist() {
    if (!contact) return;
    const previous = contact;
    setSaving(true);
    setError("");
    try {
      const saved = await api.saveFindingManualContact(findingId, { name: name.trim(), email: email.trim() });
      setContact(saved);
      setClear(false);
      setOpen(false);
      onSaved();
      toast.success(saved.name ? "人工负责人及邮箱已保存" : "人工负责人记录已清空", {
        duration: 8000,
        action: {
          label: "撤销",
          onClick: async () => {
            try {
              const restored = await api.saveFindingManualContact(findingId, {
                name: previous.name,
                email: previous.email,
              });
              setContact(restored);
              onSaved();
              toast.success("已撤销人工记录变更");
            } catch (e) {
              toast.error((e as Error).message);
            }
          },
        },
      });
    } catch (e) {
      setClear(false);
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    const errors = {
      name: email.trim() && !name.trim() ? "请填写此邮箱对应的负责人姓名" : "",
      email: emailInput.current?.validity.typeMismatch ? "请填写完整邮箱，例如 name@example.com" : "",
    };
    setFieldErrors(errors);
    if (errors.name) nameInput.current?.focus();
    else if (errors.email) emailInput.current?.focus();
    else if (!name.trim() && !email.trim()) setClear(true);
    else void persist();
  }

  return (
    <>
      {loadError && (
        <>
          <span role="alert" className="text-destructive text-xs">
            读取人工记录失败：{loadError}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setLoadError("");
              api.findingManualContact(findingId).then(setContact, (e: Error) => setLoadError(e.message));
            }}
          >
            重试
          </Button>
        </>
      )}
      {!loadError && contact && (
        <>
          <span>{contact.name || "未记录"}</span>
          {contact.email && <span className="break-all text-muted-foreground text-xs">{contact.email}</span>}
        </>
      )}
      {!loadError && !contact && <Skeleton className="h-7 w-24" />}
      <Sheet open={open} onOpenChange={changeOpen}>
        <SheetTrigger asChild>
          <Button
            ref={trigger}
            size="sm"
            variant="outline"
            disabled={readOnly === true || contact === undefined || loadError !== ""}
            title={readOnly ? "继承的漏洞请在来源任务中编辑" : undefined}
          >
            {contact?.name ? "编辑人工记录" : "记录负责人及邮箱"}
          </Button>
        </SheetTrigger>
        <SheetContent
          className="data-[side=right]:w-full sm:max-w-lg"
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            nameInput.current?.focus();
          }}
          onInteractOutside={(event) => {
            const target = event.detail.originalEvent.target as Element | null;
            if (
              !target?.closest?.("[data-slot='sheet-overlay']") ||
              discard ||
              clear ||
              radixOverlayWasOpenAtPointerDown()
            )
              event.preventDefault();
          }}
          onEscapeKeyDown={(event) => {
            if (saving || discard || clear) event.preventDefault();
          }}
        >
          <SheetHeader>
            <SheetTitle>人工记录负责人</SheetTitle>
            <SheetDescription>
              填写本条漏洞的负责人及联系邮箱，邮件下发时按此邮箱汇总。保存记录不会发送邮件，组织归属按原配置保留。
            </SheetDescription>
          </SheetHeader>
          <form id={id} noValidate onSubmit={submit} className="flex-1 space-y-4 overflow-auto px-4 text-left">
            <div className="space-y-2">
              <Label htmlFor={`${id}-name`}>负责人姓名</Label>
              <Input
                ref={nameInput}
                id={`${id}-name`}
                value={name}
                maxLength={100}
                disabled={saving}
                autoComplete="off"
                placeholder="填写负责人姓名"
                aria-invalid={!!fieldErrors.name}
                aria-describedby={fieldErrors.name ? `${id}-name-error` : undefined}
                onChange={(event) => setName(event.target.value)}
                onBlur={() =>
                  setFieldErrors((value) => ({
                    ...value,
                    name: email.trim() && !name.trim() ? "请填写此邮箱对应的负责人姓名" : "",
                  }))
                }
              />
              {fieldErrors.name && (
                <p id={`${id}-name-error`} className="text-destructive text-xs">
                  {fieldErrors.name}
                </p>
              )}
            </div>
            <div className="space-y-2">
              <Label htmlFor={`${id}-email`}>负责人邮箱（可选）</Label>
              <Input
                ref={emailInput}
                id={`${id}-email`}
                type="email"
                value={email}
                maxLength={254}
                disabled={saving}
                autoComplete="off"
                placeholder="name@example.com"
                aria-invalid={!!fieldErrors.email}
                aria-describedby={fieldErrors.email ? `${id}-email-error` : undefined}
                onChange={(event) => setEmail(event.target.value)}
                onBlur={(event) =>
                  setFieldErrors((value) => ({
                    ...value,
                    email: event.target.validity.typeMismatch ? "请填写完整邮箱，例如 name@example.com" : "",
                  }))
                }
              />
              {fieldErrors.email && (
                <p id={`${id}-email-error`} className="text-destructive text-xs">
                  {fieldErrors.email}
                </p>
              )}
            </div>
            {error && (
              <p role="alert" className="text-destructive text-sm">
                {error}
              </p>
            )}
            {contact?.name && (
              <Button
                type="button"
                variant="outline"
                disabled={saving}
                onClick={() => {
                  setName("");
                  setEmail("");
                  setFieldErrors({ name: "", email: "" });
                }}
              >
                清空填写内容
              </Button>
            )}
          </form>
          <SheetFooter className="border-t bg-background">
            <Button type="submit" form={id} disabled={!dirty || saving}>
              {saving ? "保存中…" : "保存人工记录"}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
      <Dialog
        open={discard || clear}
        onOpenChange={(value) => {
          if (!value && !saving) {
            setDiscard(false);
            setClear(false);
          }
        }}
      >
        <DialogContent
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            continueButton.current?.focus();
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            if (open) nameInput.current?.focus();
            else trigger.current?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>{clear ? "清空人工负责人记录？" : "放弃修改？"}</DialogTitle>
            <DialogDescription>
              {clear ? "将清空本条漏洞的人工负责人和邮箱，历史变更记录仍会保留。" : "尚未保存的姓名和邮箱会丢失。"}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              ref={continueButton}
              variant="outline"
              disabled={saving}
              onClick={() => {
                setDiscard(false);
                setClear(false);
              }}
            >
              继续编辑
            </Button>
            <Button
              variant="destructive"
              disabled={saving}
              onClick={() => {
                if (clear) void persist();
                else {
                  setDiscard(false);
                  setOpen(false);
                }
              }}
            >
              {clear ? "清空人工记录" : "放弃"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
