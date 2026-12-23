// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import { api } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { useToast } from "@/hooks/use-toast";
import type { AdminUser, RunLog, UsageRecord } from "@/lib/types";

const USAGE_KIND_LABEL: Record<string, string> = {
  consume: "执行预扣",
  refund: "失败退回",
  admin_add: "管理员增加",
  admin_subtract: "管理员减少",
  admin_set: "管理员重置",
};

const LOG_STATUS_LABEL: Record<string, string> = {
  success: "成功",
  failed: "失败",
  pending: "待核对",
  executing: "执行中",
};

function fmtTime(value: string): string {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString("zh-CN", { hour12: false });
}

function userState(u: AdminUser): { text: string; className: string } {
  if (u.unlimited) return { text: "最高管理员 · 不限次数", className: "border-primary/40 bg-primary/10 text-primary" };
  if (u.status === "banned") return { text: "已封禁", className: "border-danger-border bg-danger-soft text-danger-text" };
  if (u.remainingUses <= 0) return { text: "次数用尽 · 核心功能停用", className: "border-warning-border bg-warning-soft text-warning-text" };
  return { text: "正常", className: "border-success-border bg-success-soft text-success-text" };
}

function UsageList({ records, empty }: { records: UsageRecord[]; empty: string }) {
  if (records.length === 0) return <p className="text-muted-foreground py-4 text-xs">{empty}</p>;
  return (
    <div className="thin-scrollbar max-h-96 overflow-x-auto overflow-y-auto rounded-lg border border-border">
      <table className="w-full min-w-[720px] text-left text-xs">
        <thead className="bg-[color:var(--subtle)] text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">时间</th>
            <th className="px-3 py-2 font-medium">用户</th>
            <th className="px-3 py-2 font-medium">类型</th>
            <th className="px-3 py-2 text-right font-medium">变化</th>
            <th className="px-3 py-2 text-right font-medium">余额</th>
            <th className="px-3 py-2 font-medium">说明</th>
          </tr>
        </thead>
        <tbody>
          {records.map((r) => (
            <tr key={r.id} className="border-t border-border/70">
              <td className="px-3 py-2 font-mono text-[11px] text-muted-foreground">{fmtTime(r.createdAt)}</td>
              <td className="px-3 py-2">{r.username || `#${r.userId}`}</td>
              <td className="px-3 py-2">{USAGE_KIND_LABEL[r.kind] ?? r.kind}</td>
              <td className={`px-3 py-2 text-right font-mono ${r.delta < 0 ? "text-warning-text" : "text-success-text"}`}>
                {r.delta > 0 ? `+${r.delta}` : r.delta}
              </td>
              <td className="px-3 py-2 text-right font-mono">{r.balanceAfter}</td>
              <td className="px-3 py-2 text-muted-foreground">
                {r.accountAlias ? `账号 ${r.accountAlias} · ` : ""}
                {r.note || r.source || "—"}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function LogList({ logs, username }: { logs: RunLog[]; username: (id: number) => string }) {
  if (logs.length === 0) return <p className="text-muted-foreground py-4 text-xs">暂无执行记录</p>;
  return (
    <div className="thin-scrollbar max-h-96 overflow-x-auto overflow-y-auto rounded-lg border border-border">
      <table className="w-full min-w-[800px] text-left text-xs">
        <thead className="bg-[color:var(--subtle)] text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">时间</th>
            <th className="px-3 py-2 font-medium">用户</th>
            <th className="px-3 py-2 font-medium">任务</th>
            <th className="px-3 py-2 font-medium">结果</th>
            <th className="px-3 py-2 font-medium">方式</th>
            <th className="px-3 py-2 font-medium">说明</th>
          </tr>
        </thead>
        <tbody>
          {logs.map((l) => (
            <tr key={l.id} className="border-t border-border/70">
              <td className="px-3 py-2 font-mono text-[11px] text-muted-foreground">{fmtTime(l.createdAt)}</td>
              <td className="px-3 py-2">{username(l.userId)}</td>
              <td className="px-3 py-2">{l.taskName || "—"}</td>
              <td className="px-3 py-2">{LOG_STATUS_LABEL[l.status] ?? l.status}</td>
              <td className="px-3 py-2">{l.source === "auto" ? "自动计划" : l.source === "manual" ? "手动" : l.source}</td>
              <td className="text-muted-foreground max-w-80 px-3 py-2">{l.message || "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** 管理员后台：开通普通用户、调整剩余次数、封禁/解封，并查看全站记录。 */
export function AdminUsersPanel() {
  const { toast } = useToast();
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [busy, setBusy] = useState(false);
  const [username, setUsername] = useState("");
  const [nickname, setNickname] = useState("");
  const [password, setPassword] = useState("");
  const [initialUses, setInitialUses] = useState("0");
  const [filter, setFilter] = useState("0");
  const [usage, setUsage] = useState<UsageRecord[]>([]);
  const [logs, setLogs] = useState<RunLog[]>([]);
  const [recordsError, setRecordsError] = useState("");

  const loadRecords = async (userFilter: string) => {
    try {
      const userId = userFilter === "0" ? undefined : Number(userFilter);
      const [usageRes, logRes] = await Promise.all([
        api.adminUsage({ userId, limit: 100 }),
        api.adminLogs({ userId, limit: 100 }),
      ]);
      setUsage(usageRes.records);
      setLogs(logRes.logs);
      setRecordsError("");
    } catch (e) {
      setRecordsError(e instanceof Error ? e.message : "记录加载失败");
    }
  };

  const load = async () => {
    try {
      const res = await api.adminUsers();
      setUsers(res.users);
      setLoaded(true);
      setLoadError("");
    } catch (e) {
      setLoadError(e instanceof Error ? e.message : "用户加载失败");
    }
  };

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    void loadRecords(filter);
  }, [filter]);

  const refreshAfterChange = async () => {
    await Promise.all([load(), loadRecords(filter)]);
  };

  const displayUser = (id: number) => {
    const u = users.find((x) => x.id === id);
    return u ? `${u.nickname || u.username}（${u.username}）` : `#${id}`;
  };

  const createUser = async (e: React.FormEvent) => {
    e.preventDefault();
    const amount = Number(initialUses);
    if (username.trim().length < 3) return toast({ title: "用户名至少 3 位", variant: "destructive" });
    if (!Number.isInteger(amount) || amount < 0 || amount > 1000000) {
      return toast({ title: "初始次数需为非负整数", variant: "destructive" });
    }
    if (password.length < 8) return toast({ title: "初始密码至少 8 位", variant: "destructive" });
    setBusy(true);
    try {
      await api.adminCreateUser({
        username: username.trim(),
        nickname: nickname.trim() || undefined,
        password,
        initialUses: amount,
      });
      toast({ title: "用户已创建", description: `用户名：${username.trim()}，初始次数：${amount}` });
      setUsername("");
      setNickname("");
      setPassword("");
      setInitialUses("0");
      await refreshAfterChange();
    } catch (err) {
      toast({ title: "创建失败", description: err instanceof Error ? err.message : undefined, variant: "destructive" });
    } finally {
      setBusy(false);
    }
  };

  const adjust = async (u: AdminUser, action: "add" | "subtract" | "set") => {
    const actionLabel = action === "add" ? "增加" : action === "subtract" ? "减少" : "重置为";
    const raw = window.prompt(`给 ${u.username} ${actionLabel}多少次？（剩余 ${u.remainingUses}）`, action === "set" ? "10" : "1");
    if (raw === null) return;
    const amount = Number(raw);
    if (!Number.isInteger(amount) || amount < 0 || (action !== "set" && amount === 0)) {
      toast({ title: "请输入有效的非负整数", variant: "destructive" });
      return;
    }
    if (action === "subtract" && amount > u.remainingUses) {
      toast({ title: "不能把次数减成负数", variant: "destructive" });
      return;
    }
    setBusy(true);
    try {
      const res = await api.adminAdjustQuota(u.id, { action, amount, note: `后台${actionLabel}次数` });
      toast({ title: "次数已更新", description: `${u.username} 当前剩余 ${res.user.remainingUses} 次` });
      await refreshAfterChange();
    } catch (err) {
      toast({ title: "调整失败", description: err instanceof Error ? err.message : undefined, variant: "destructive" });
    } finally {
      setBusy(false);
    }
  };

  const setBanned = async (u: AdminUser, banned: boolean) => {
    if (!window.confirm(banned ? `封禁 ${u.username}？其登录会话会立即失效，自动计划也会停止。` : `解封 ${u.username}？`)) return;
    setBusy(true);
    try {
      const res = banned ? await api.adminBanUser(u.id) : await api.adminUnbanUser(u.id);
      toast({ title: res.message, description: u.username });
      await refreshAfterChange();
    } catch (err) {
      toast({ title: banned ? "封禁失败" : "解封失败", description: err instanceof Error ? err.message : undefined, variant: "destructive" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-5">
      <Card className="border-border/50">
        <CardHeader>
          <CardTitle className="text-base">用户与次数</CardTitle>
          <CardDescription>
            普通用户只能由你在这里开通，不开放自助注册。每成功执行一次查寝/签到扣 1 次，失败或待核对自动退回；
            0 次仍可登录查看，但核心执行会停用。
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <form onSubmit={createUser} className="grid gap-3 rounded-xl border border-border p-3 sm:grid-cols-2 lg:grid-cols-5">
            <Field>
              <FieldLabel>用户名</FieldLabel>
              <Input value={username} onChange={(e) => setUsername(e.target.value)} placeholder="至少 3 位" autoComplete="off" />
            </Field>
            <Field>
              <FieldLabel>昵称（可选）</FieldLabel>
              <Input value={nickname} onChange={(e) => setNickname(e.target.value)} autoComplete="off" />
            </Field>
            <Field>
              <FieldLabel>初始密码</FieldLabel>
              <Input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="至少 8 位"
                autoComplete="new-password"
              />
            </Field>
            <Field>
              <FieldLabel>初始次数</FieldLabel>
              <Input value={initialUses} onChange={(e) => setInitialUses(e.target.value)} inputMode="numeric" />
            </Field>
            <div className="flex items-end">
              <Button type="submit" className="w-full" disabled={busy}>
                创建普通用户
              </Button>
            </div>
          </form>
          <p className="text-muted-foreground text-xs">初始密码至少 8 位；创建后请通过安全方式告知用户，并提醒其自行修改。</p>

          {loadError && <p className="text-danger text-sm">{loadError}</p>}
          {!loaded && !loadError && <p className="text-muted-foreground text-xs">正在加载用户…</p>}
          <div className="space-y-2">
            {users.map((u) => {
              const state = userState(u);
              return (
                <div key={u.id} className="rounded-xl border border-border p-3">
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-sm font-semibold">{u.nickname || u.username}</span>
                        <span className="text-muted-foreground font-mono text-xs">@{u.username}</span>
                        <Badge variant="outline" className={`border ${state.className}`}>{state.text}</Badge>
                      </div>
                      <p className="text-muted-foreground mt-1 text-xs">
                        剩余 <strong className="text-foreground">{u.unlimited ? "不限" : `${u.remainingUses} 次`}</strong>
                        {" · "}累计成功 {u.usedCount} 次
                        {" · "}绑定账号 {u.accountCount} 个
                        {" · "}创建于 {fmtTime(u.createdAt)}
                      </p>
                    </div>
                    {!u.unlimited && (
                      <div className="flex flex-wrap gap-1.5">
                        <Button size="sm" variant="outline" disabled={busy} onClick={() => void adjust(u, "add")}>增加</Button>
                        <Button size="sm" variant="outline" disabled={busy} onClick={() => void adjust(u, "subtract")}>减少</Button>
                        <Button size="sm" variant="outline" disabled={busy} onClick={() => void adjust(u, "set")}>重置</Button>
                        <Button
                          size="sm"
                          variant={u.status === "banned" ? "default" : "destructive"}
                          disabled={busy}
                          onClick={() => void setBanned(u, u.status !== "banned")}
                        >
                          {u.status === "banned" ? "解封" : "封禁"}
                        </Button>
                      </div>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </CardContent>
      </Card>

      <Card className="border-border/50">
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="text-base">全体执行记录与次数流水</CardTitle>
              <CardDescription>仅管理员可见。可按用户筛选；普通用户只能在自己的页面看自己的记录。</CardDescription>
            </div>
            <div className="flex items-center gap-2">
              <select
                aria-label="筛选用户"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                className="border-input bg-background h-8 rounded-lg border px-2 text-xs"
              >
                <option value="0">全部用户</option>
                {users.filter((u) => !u.unlimited).map((u) => (
                  <option key={u.id} value={String(u.id)}>{u.nickname || u.username} (@{u.username})</option>
                ))}
              </select>
              <Button size="sm" variant="outline" onClick={() => void loadRecords(filter)}>
                <RefreshCw className="size-3.5" />刷新
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-5">
          {recordsError && <p className="text-danger text-xs">{recordsError}</p>}
          <div>
            <h3 className="mb-2 text-sm font-semibold">执行记录</h3>
            <LogList logs={logs} username={displayUser} />
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold">次数流水</h3>
            <UsageList records={usage} empty="暂无次数记录" />
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
