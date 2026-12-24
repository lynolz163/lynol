"use client";

import { useState, type ComponentProps } from "react";

import { Eye, EyeOff, LockKeyhole } from "lucide-react";

import { Input } from "@/components/ui/input";

export function PasswordField(props: ComponentProps<typeof Input>) {
  const [visible, setVisible] = useState(false);
  const Icon = visible ? EyeOff : Eye;
  return (
    <div className="relative">
      <LockKeyhole aria-hidden className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input {...props} type={visible ? "text" : "password"} className="h-12 px-11 focus-visible:ring-primary/10" />
      <button
        type="button"
        aria-label={visible ? "隐藏密码" : "显示密码"}
        aria-controls={props.id}
        onClick={() => setVisible(!visible)}
        className="absolute inset-y-0 right-0 grid w-11 cursor-pointer place-items-center rounded-lg text-muted-foreground hover:text-foreground focus-visible:ring-2"
      >
        <Icon aria-hidden className="size-[18px]" />
      </button>
    </div>
  );
}
