// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { RefreshCw } from "lucide-react";
import { api } from "@/api";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useUser } from "@/hooks/use-auth";
import type { UsageRecord } from "@/lib/types";

const KIND_LABEL: Record<string, string> = {
  consume: "执行预扣",
  refund: "失败退回",
  admin_add: "管理员增加",
  admin_subtract: "管理员减少",
  admin_set: "管理员重置",
};

function fmtTime(value: string): string {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString("zh-CN", { hour12: false });
}

/** 普通用户只能通过 /api/usage 查看自己的剩余次数与次数流水。 */
export function MyUsagePanel() {
  const { data: user } = useUser();
  const [records, setRecords] = useState<UsageRecord[] | null>(null);
  const [error, setError] = useState("");

  const load = async () => {
    try {
      const res = await api.myUsage(100, 0);
      setRecords(res.records);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "次数记录加载失败");
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const exhausted = user !== undefined && !user.unlimited && user.remainingUses <= 0;
  return (
    <div className="space-y-5">
      <Card className="border-border/50">
        <CardHeader>
          <CardTitle className="text-base">我的次数</CardTitle>
          <CardDescription>每成功执行一次查寝或签到扣 1 次；失败或待核对会自动退回。</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div>
              <p className="text-muted-foreground text-xs">剩余次数</p>
              <p className="tracking-headline text-3xl font-bold tabular-nums">
                {user?.unlimited ? "不限" : user ? user.remainingUses : "—"}
              </p>
            </div>
            <Button variant="outline" size="sm" asChild>
              <Link to="/audit">查看执行记录</Link>
            </Button>
          </div>
          {exhausted && (
            <p className="rounded-lg border border-warning-border bg-warning-soft px-3 py-2 text-sm text-warning-text">
              剩余次数为 0，核心执行功能已停用。你仍可登录查看记录；请联系管理员增加次数，到账后自动恢复。
            </p>
          )}
          {user?.status === "banned" && (
            <p className="rounded-lg border border-danger-border bg-danger-soft px-3 py-2 text-sm text-danger-text">
              账号已被管理员封禁，暂时不能使用本站功能。
            </p>
          )}
        </CardContent>
      </Card>

      <Card className="border-border/50">
        <CardHeader>
          <div className="flex items-center justify-between gap-2">
            <div>
              <CardTitle className="text-base">我的次数记录</CardTitle>
              <CardDescription>只显示当前账号自己的扣次、退回和管理员调整记录。</CardDescription>
            </div>
            <Button variant="outline" size="sm" onClick={() => void load()}>
              <RefreshCw className="size-3.5" />刷新
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {error && <p className="text-danger text-sm">{error}</p>}
          {!records && !error && <p className="text-muted-foreground text-xs">正在加载次数记录…</p>}
          {records && records.length === 0 && <p className="text-muted-foreground text-sm">暂无次数记录</p>}
          {records && records.length > 0 && (
            <div className="space-y-2">
              {records.map((r) => (
                <div key={r.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-border px-3 py-2 text-xs">
                  <span className="font-mono text-[11px] text-muted-foreground">{fmtTime(r.createdAt)}</span>
                  <span className="font-medium">{KIND_LABEL[r.kind] ?? r.kind}</span>
                  <span className={r.delta < 0 ? "font-mono text-warning-text" : "font-mono text-success-text"}>
                    {r.delta > 0 ? `+${r.delta}` : r.delta}
                  </span>
                  <span className="text-muted-foreground">余额 {r.balanceAfter}</span>
                  <span className="text-muted-foreground">{r.note || r.source}</span>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
