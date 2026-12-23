// 一次扫码添加账号：选学校后生成二维码，手机上同时完成「授权设备 + 登录账号」，
// 电脑端轮询命中后服务端自动读取学号并建档。本组件只做生成、轮询与结果展示。
import { useEffect, useRef, useState } from "react";

import { api } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import type { Account, School } from "@/lib/types";
import { CheckCircle2, Loader2, QrCode, RefreshCw } from "lucide-react";

interface Props {
  onClose: (created: boolean) => void;
  initialSchool?: string;
}

function mmss(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function ScanAddDialog({ onClose, initialSchool = "" }: Props) {
  const [school, setSchool] = useState(initialSchool);
  const [schools, setSchools] = useState<School[]>([]);
  const [showSchools, setShowSchools] = useState(false);
  const [phase, setPhase] = useState<"form" | "loading" | "waiting" | "done" | "error">("form");
  const [qr, setQr] = useState("");
  const [activeSchool, setActiveSchool] = useState("");
  const [expiresAt, setExpiresAt] = useState("");
  const [remaining, setRemaining] = useState(0);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<Account | null>(null);
  const pollSeq = useRef(0);

  // 学校自动匹配（防抖 320ms，与手动添加账号保持一致）
  useEffect(() => {
    if (phase !== "form") return;
    const kw = school.trim();
    if (kw.length < 2) {
      setSchools([]);
      setShowSchools(false);
      return;
    }
    const timer = setTimeout(async () => {
      try {
        const d = await api.schools(kw);
        setSchools(d.schools.slice(0, 20));
        setShowSchools(d.schools.length > 0);
      } catch {
        /* 查询失败可手动填写完整校名 */
      }
    }, 320);
    return () => clearTimeout(timer);
  }, [school, phase]);

  useEffect(() => {
    if (phase !== "waiting" || !expiresAt) return;
    const tick = () => {
      const sec = Math.max(0, Math.floor((new Date(expiresAt).getTime() - Date.now()) / 1000));
      setRemaining(sec);
    };
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [phase, expiresAt]);

  // 关闭弹窗后，仍在飞行中的轮询请求也不能再改状态。
  useEffect(() => () => { pollSeq.current += 1; }, []);

  async function poll(ticket: string, seq: number) {
    while (seq === pollSeq.current) {
      try {
        const d = await api.scanAddPoll(ticket);
        if (seq !== pollSeq.current) return;
        if (!d.pending && d.collected) {
          setCreated(d.account ?? null);
          setPhase("done");
          return;
        }
      } catch (e) {
        if (seq !== pollSeq.current) return;
        setError(e instanceof Error ? e.message : "扫码添加失败，请刷新二维码重试");
        setPhase("error");
        return;
      }
      await new Promise((r) => setTimeout(r, 1500));
    }
  }

  async function start() {
    if (!school.trim()) {
      setError("请先填写学校全称");
      return;
    }
    const seq = ++pollSeq.current;
    setError("");
    setPhase("loading");
    try {
      const res = await api.scanAddTicket(school.trim());
      if (seq !== pollSeq.current) return;
      setQr(res.qrcode);
      setActiveSchool(res.schoolName);
      setExpiresAt(res.expiresAt);
      setPhase("waiting");
      void poll(res.ticket, seq);
    } catch (e) {
      if (seq !== pollSeq.current) return;
      setError(e instanceof Error ? e.message : "生成二维码失败");
      setPhase("form");
    }
  }

  const close = (createdNow = false) => {
    pollSeq.current += 1;
    onClose(createdNow || phase === "done");
  };

  return (
    <Dialog open onOpenChange={(o) => !o && close()}>
      <DialogContent className="max-w-sm">
        <DialogTitle>扫码添加账号</DialogTitle>
        <DialogDescription>
          只扫一次：手机上先授权当前设备，再登录账号，学号会自动识别
        </DialogDescription>
        <DialogBody className="space-y-4">
          {phase === "form" && (
            <div className="space-y-4">
              <div className="relative">
                <Field>
                  <FieldLabel>学校全称</FieldLabel>
                  <Input
                    value={school}
                    onChange={(e) => {
                      setSchool(e.target.value);
                      setShowSchools(true);
                    }}
                    onFocus={() => schools.length > 0 && setShowSchools(true)}
                    placeholder="输入几个字自动匹配，例如：大连工业大学"
                    autoComplete="off"
                    autoFocus
                  />
                  {showSchools && (
                    <div className="bg-popover absolute inset-x-0 top-full z-50 mt-1 max-h-56 overflow-y-auto overscroll-contain rounded-lg border border-border shadow-md">
                      {schools.map((s) => (
                        <button
                          key={s.id}
                          type="button"
                          onClick={() => {
                            setSchool(s.name);
                            setShowSchools(false);
                          }}
                          className="block w-full px-3 py-2 text-left text-sm hover:bg-muted"
                        >
                          {s.name}
                        </button>
                      ))}
                    </div>
                  )}
                  <FieldDescription>
                    选好学校后生成二维码。扫码时手机上会显示「授权设备，再登录账号」两个步骤。
                  </FieldDescription>
                </Field>
              </div>
              {error && <p className="text-xs font-medium text-danger">{error}</p>}
              <Button className="w-full gap-1.5" onClick={() => void start()}>
                <QrCode className="size-4" />
                生成二维码
              </Button>
              <p className="text-xs leading-relaxed text-muted-foreground">
                不需要填写学号或密码。必须用已登录本人今日校园的手机扫码；二维码 15 分钟内有效，仅可使用一次。
              </p>
            </div>
          )}

          {phase === "loading" && (
            <div className="flex flex-col items-center gap-3 py-10 text-sm text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
              正在生成二维码…
            </div>
          )}

          {phase === "waiting" && (
            <div className="space-y-4 text-center">
              <div className="rounded-xl border border-border bg-[color:var(--subtle)]/70 px-3 py-2 text-left">
                <p className="text-[11px] text-muted-foreground">正在添加</p>
                <p className="mt-0.5 font-mono text-sm font-semibold">{activeSchool}</p>
              </div>
              {qr && (
                <img
                  src={qr}
                  alt="扫码添加账号"
                  className="mx-auto size-52 rounded-xl border border-border bg-white p-2"
                />
              )}
              <div className="text-left text-xs leading-relaxed text-muted-foreground">
                <p>1. 打开今日校园 App，扫一扫这张二维码。</p>
                <p>2. 在手机上先点「授权当前设备」，再点「登录账号」。</p>
                <p>3. 完成后无需填写学号或密码，这里会自动添加并登录。</p>
              </div>
              <p className="text-xs text-muted-foreground">
                二维码剩余时间：<span className="font-mono">{mmss(remaining)}</span>
                {remaining === 0 && "（已过期，请刷新）"}
              </p>
              <div className="flex items-center justify-center gap-2">
                <Button variant="ghost" onClick={() => close()}>
                  取消
                </Button>
                <Button
                  variant="outline"
                  className="gap-1.5"
                  onClick={() => {
                    setShowSchools(false);
                    void start();
                  }}
                >
                  <RefreshCw className="size-3.5" />
                  刷新二维码
                </Button>
              </div>
            </div>
          )}

          {phase === "error" && (
            <div className="space-y-3 text-center">
              <p className="text-sm font-medium text-danger">{error}</p>
              <div className="flex items-center justify-center gap-2">
                <Button variant="ghost" onClick={() => close()}>
                  关闭
                </Button>
                <Button variant="outline" className="gap-1.5" onClick={() => void start()}>
                  <RefreshCw className="size-3.5" />
                  重新生成二维码
                </Button>
              </div>
            </div>
          )}

          {phase === "done" && created && (
            <div className="space-y-3 text-center">
              <CheckCircle2 className="mx-auto size-9 text-success" />
              <p className="text-base font-semibold">账号已添加并登录</p>
              <div className="rounded-xl border border-border bg-[color:var(--subtle)]/70 p-3 text-left">
                <p className="font-mono text-sm font-semibold">{created.alias || created.username}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {created.schoolName} · {created.username}
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  设备：{created.deviceModel || "已保存"}
                  {created.deviceId ? "（已授权）" : ""}
                </p>
              </div>
              <Button className="w-full" onClick={() => close(true)}>
                完成
              </Button>
            </div>
          )}

          {phase === "done" && !created && (
            <div className="space-y-3 text-center">
              <CheckCircle2 className="mx-auto size-9 text-success" />
              <p className="text-sm font-semibold">账号已添加并登录</p>
              <Button className="w-full" onClick={() => close(true)}>
                完成
              </Button>
            </div>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
