// 普通账号只能由管理员在后台开通；登录页不提供自助注册入口。
import { useState } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { ArrowRight, Eye, EyeOff, LoaderCircle, LockKeyhole, ShieldCheck, UserRound } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useInfo, useLogin } from "@/hooks/use-auth";
import styles from "./login.module.css";

export function LoginPage() {
  const navigate = useNavigate();
  const { data: info, isError: infoError } = useInfo();
  const login = useLogin();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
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
    <main className={styles.page}>
      <section className={styles.panel} aria-labelledby="login-title">
        <header className="text-center">
          <h1 id="login-title" className="flex items-center justify-center gap-2.5 text-[32px] leading-tight font-bold tracking-wider">
            <svg viewBox="0 0 44 44" width="44" height="44" aria-hidden="true">
              <path fill="#76bf48" d="M20 24C8 24 3 16 3 6c11 0 19 5 17 18Z" />
              <path fill="#099668" d="M18 39C16 20 23 5 42 4c0 15-6 24-19 25 2-7 6-13 11-17-9 5-13 15-12 27Z" />
            </svg>
            青禾
          </h1>
          <p className={styles.subtitle}>今日校园签到与查寝助手 · 自部署</p>
        </header>

        <form onSubmit={submit} className="grid gap-5" aria-busy={login.isPending}>
          <div>
            <label htmlFor="login-username">用户名</label>
            <div className={styles.control}>
              <UserRound aria-hidden="true" />
              <Input
                id="login-username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="至少 3 位"
                autoComplete="username"
                autoCapitalize="none"
                spellCheck={false}
              />
            </div>
          </div>
          <div>
            <label htmlFor="login-password">密码</label>
            <div className={styles.control}>
              <LockKeyhole aria-hidden="true" />
              <Input
                id="login-password"
                type={showPassword ? "text" : "password"}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="请输入管理员设置的密码"
                autoComplete="current-password"
                className="pr-12"
              />
              <button
                type="button"
                className={styles.reveal}
                aria-label={showPassword ? "隐藏密码" : "显示密码"}
                aria-controls="login-password"
                onClick={() => setShowPassword((shown) => !shown)}
              >
                {showPassword ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
              </button>
            </div>
          </div>
          {error && <p role="alert" className="text-sm wrap-anywhere text-red-700 dark:text-red-300">{error}</p>}
          <Button type="submit" className={styles.submit} disabled={login.isPending}>
            {login.isPending ? (
              <><LoaderCircle className="motion-safe:animate-spin" aria-hidden="true" /> 处理中…</>
            ) : (
              <>登录 <ArrowRight aria-hidden="true" /></>
            )}
          </Button>
        </form>

        <p className={styles.note}>账号由管理员在后台开通，不开放自助注册。</p>
        <footer className={styles.footer}>
          <p>仅供学习研究，请使用本人账号并遵守学校规定。</p>
          <p className="flex items-center justify-center gap-1">
            <ShieldCheck size={14} aria-hidden="true" />
            所有数据仅保存在你自己的服务器上。
          </p>
        </footer>
      </section>
    </main>
  );
}
