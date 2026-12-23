// 登录页。基于 openilink 登录页布局（六边形背景 + 居中卡片）。
// 普通账号只能由管理员在后台开通；登录页不提供自助注册入口。
import { useState } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { HexagonBackground } from "@/components/ui/hexagon-background";
import { useInfo, useLogin } from "@/hooks/use-auth";
import { SourceLink } from "@/components/source-link";

export function LoginPage() {
  const navigate = useNavigate();
  const { data: info, isError: infoError } = useInfo();
  const login = useLogin();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");

  // 单用户模式没有登录页：直接进主界面（放在所有 hooks 之后，避免条件 hooks）
  if (!infoError && info !== undefined && !info.multiUser) {
    return <Navigate to="/" replace />;
  }

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    if (username.trim().length < 3) return setError("用户名至少 3 位");
    if (password.length < 6) return setError("密码至少 6 位");
    login
      .mutateAsync({ username: username.trim(), password })
      .then(() => navigate("/", { replace: true }))
      .catch((err: Error) => setError(err.message || "操作失败，请重试"));
  };

  return (
    <div className="bg-canvas text-foreground relative flex min-h-screen items-center justify-center p-4">
      <HexagonBackground />

      <Card className="shadow-l3 z-10 w-full max-w-sm">
        <CardHeader className="text-center">
          <div className="bg-primary text-primary-foreground mx-auto mb-3 flex size-12 items-center justify-center rounded-2xl text-xl font-bold">
            青
          </div>
          <CardTitle className="text-xl tracking-tight">青禾</CardTitle>
          <CardDescription>今日校园查寝助手 · 自部署</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="space-y-4">
            <Field>
              <FieldLabel>用户名</FieldLabel>
              <Input
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="至少 3 位"
                autoComplete="username"
              />
            </Field>
            <Field>
              <FieldLabel>密码</FieldLabel>
              <Input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="请输入管理员设置的密码"
                autoComplete="current-password"
              />
            </Field>
            {error && <p className="text-destructive text-sm">{error}</p>}
            <Button type="submit" variant="default" className="w-full" disabled={login.isPending}>
              {login.isPending ? "处理中…" : "登录"}
            </Button>
          </form>
          <p className="text-muted-foreground mt-4 text-center text-xs leading-relaxed">
            账号由管理员在后台开通，不开放自助注册。
          </p>
          <div className="mt-3 flex justify-center">
            <SourceLink />
          </div>
        </CardContent>
      </Card>

      <p className="text-muted-foreground absolute bottom-6 text-center text-xs leading-relaxed">
        仅供学习研究，请使用本人账号并遵守学校规定。
        <br />
        所有数据仅保存在你自己的服务器上。
      </p>
    </div>
  );
}
