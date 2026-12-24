"use client";

import { useEffect, useState } from "react";

import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

import { PasswordField } from "../password-field";

export default function SetupPage() {
  const router = useRouter();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(true);
  // 查不到初始化状态时不能默认当成"未初始化"——那样会把初始化表单摆给一个
  // 其实已经设过密码的实例，用户照着填就会覆盖掉原密码。此时关闭入口。
  const [unavailable, setUnavailable] = useState(false);

  useEffect(() => {
    api
      .authStatus()
      .then(({ initialized }) => {
        if (initialized) router.replace("/login");
      })
      .catch((err) => {
        setError(err instanceof Error ? err.message : "无法连接到后端服务");
        setUnavailable(true);
      })
      .finally(() => setChecking(false));
  }, [router]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (password !== confirm) {
      setError("两次输入的密码不一致");
      return;
    }
    if (password.length < 8) {
      setError("密码长度至少 8 位");
      return;
    }
    setLoading(true);
    setError("");
    try {
      const { token } = await api.initPassword(password);
      auth.setToken(token);
      router.replace("/function/tasks");
    } catch (err) {
      setError(err instanceof Error ? err.message : "初始化失败");
    } finally {
      setLoading(false);
    }
  }

  if (checking) return <p role="status" className="py-20 text-center text-sm text-muted-foreground">正在检查初始化状态…</p>;

  return (
    <>
      <h1 className="text-3xl font-semibold tracking-tight">{unavailable ? "无法确认初始化状态" : "设置登录密码"}</h1>
      <p className="mt-2 mb-8 text-sm leading-relaxed text-muted-foreground">
        {unavailable
          ? "后端或数据库暂时不可用。为避免覆盖已有密码，初始化入口已临时关闭，请恢复服务后重试。"
          : "首次使用，请为账号 lynol 设置至少 8 位的密码。"}
      </p>
      {unavailable ? (
        <div className="flex flex-col gap-4">
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          <Button type="button" className="h-12 w-full" onClick={() => window.location.reload()}>重试</Button>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="flex flex-col gap-5">
          <div className="space-y-2.5">
            <Label htmlFor="password">新密码</Label>
            <PasswordField
              id="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="至少 8 位"
              autoFocus
              autoComplete="new-password"
            />
          </div>
          <div className="space-y-2.5">
            <Label htmlFor="confirm">确认密码</Label>
            <PasswordField
              id="confirm"
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              placeholder="再次输入密码"
              autoComplete="new-password"
            />
          </div>
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          <Button type="submit" className="mt-1 h-12 w-full cursor-pointer text-base disabled:opacity-70" disabled={loading || !password || !confirm}>
            {loading ? "保存中…" : "设置密码并登录"}
          </Button>
        </form>
      )}
    </>
  );
}
