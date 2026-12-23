// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

import { useState } from "react";
import { KeyRound, Loader2, LogOut } from "lucide-react";
import { api } from "@/api";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { queryClient } from "@/lib/query-client";
import { queryKeys } from "@/lib/query-keys";
import { useAuthStore } from "@/stores/auth-store";
import type { User } from "@/lib/types";

/** 升级前就存在的管理员密码强度未知。在改为合规强密码前只允许改密和退出。 */
export function ForcePasswordChange({ user }: { user: User }) {
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const logout = useAuthStore((s) => s.logout);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    if (!oldPassword) return setError("请输入当前密码");
    if (newPassword.length < 12) return setError("管理员新密码至少 12 位");
    if (newPassword !== confirmPassword) return setError("两次输入的新密码不一致");
    setBusy(true);
    try {
      const res = await api.changePassword(oldPassword, newPassword);
      const updated: User = res.user ?? { ...user, mustChangePassword: false };
      useAuthStore.getState().setUser(updated);
      queryClient.setQueryData(queryKeys.user(), updated);
      void queryClient.invalidateQueries({ queryKey: queryKeys.user() });
      void queryClient.invalidateQueries({ queryKey: queryKeys.info() });
    } catch (err) {
      setError(err instanceof Error ? err.message : "修改失败，请重试");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="bg-canvas text-foreground flex min-h-screen items-center justify-center p-4">
      <Card className="shadow-l3 w-full max-w-md">
        <CardHeader className="text-center">
          <div className="bg-primary text-primary-foreground mx-auto mb-3 flex size-12 items-center justify-center rounded-2xl">
            <KeyRound className="size-5" />
          </div>
          <CardTitle className="text-xl tracking-tight">管理员需要设置强密码</CardTitle>
          <CardDescription className="leading-relaxed">
            {user.nickname || user.username}，升级前无法确认现有管理员密码强度。
            请先设置至少 12 位、包含大写字母、小写字母、数字、符号中至少三类的新密码，再继续使用管理后台。
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="space-y-4">
            <Field>
              <FieldLabel>当前密码</FieldLabel>
              <Input
                type="password"
                value={oldPassword}
                onChange={(e) => setOldPassword(e.target.value)}
                autoComplete="current-password"
              />
            </Field>
            <Field>
              <FieldLabel>新密码</FieldLabel>
              <Input
                type="password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="至少 12 位，至少三类字符"
                autoComplete="new-password"
              />
              <FieldDescription>不要使用旧密码或其他站点的相同密码。</FieldDescription>
            </Field>
            <Field>
              <FieldLabel>确认新密码</FieldLabel>
              <Input
                type="password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                autoComplete="new-password"
              />
            </Field>
            {error && <p className="text-danger text-sm font-medium">{error}</p>}
            <Button type="submit" className="w-full" disabled={busy}>
              {busy ? <Loader2 className="size-4 animate-spin" /> : "设置强密码并继续"}
            </Button>
            <Button
              type="button"
              variant="ghost"
              className="w-full"
              disabled={busy}
              onClick={() => void logout()}
            >
              <LogOut className="size-4" />
              退出登录
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
