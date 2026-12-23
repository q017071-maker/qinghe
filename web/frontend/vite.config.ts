import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

// 构建产物输出到 web/dist，由 go:embed 打进二进制。
// 普通 `pnpm dev` 通过 proxy 访问本地 Go 后端；
// `pnpm dev:remote` 可以把本机前端代理到自己的测试/线上后端；
// 目标地址只从 QJRXY_DEV_API_TARGET 读取，仓库不内置真实服务器地址。
export default defineConfig(({ mode }) => {
  if (mode === "remote" && !process.env.QJRXY_DEV_API_TARGET) {
    throw new Error("remote 模式需要通过 QJRXY_DEV_API_TARGET 指定后端地址");
  }
  const apiTarget = process.env.QJRXY_DEV_API_TARGET || "http://localhost:8090";
  const targetUrl = new URL(apiTarget);
  return {
    plugins: [react(), tailwindcss()],
    resolve: {
      alias: {
        "@": fileURLToPath(new URL("./src", import.meta.url)),
      },
    },
    build: {
      outDir: '../dist',
      emptyOutDir: true,
    },
    server: {
      port: 5173,
      watch: {
        // 编辑器和补丁工具可能在 public/ 同目录短暂创建 `.xxx.tmpdir/`；
        // Vite 默认会监听这些临时目录，Windows 上偶尔 EBUSY 把开发服务器带崩。
        ignored: ["**/*.tmpdir/**", "**/.*.tmpdir/**"],
      },
      proxy: {
        '/api': {
          target: apiTarget,
          changeOrigin: true,
          configure(proxy) {
            proxy.on('proxyReq', (proxyReq) => {
              // 后端的扫码地址由这两个头拼出来；线上开发时必须是公网域名/HTTPS，
              // 否则手机打不开本机 localhost 上的二维码链接。
              proxyReq.setHeader('X-Forwarded-Host', targetUrl.host);
              proxyReq.setHeader('X-Forwarded-Proto', targetUrl.protocol.replace(':', ''));
            });
          },
        },
      },
    },
  };
});
