// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

// 只缓存应用壳和同源静态资源；/api、/events 永不缓存，接口与鉴权保持在线。
const CACHE = "qinghe-pwa-v1";
const SHELL = [
  "/",
  "/index.html",
  "/manifest.webmanifest",
  "/favicon.svg",
  "/apple-touch-icon.png",
  "/icons/icon-192.png",
  "/icons/icon-512.png",
  "/icons/icon-maskable-512.png",
  "/scan-add.html",
  "/scan-login.html",
  "/device.html",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE)
      .then((cache) => cache.addAll(SHELL))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith("/api/") || url.pathname === "/sw.js") return;

  if (request.mode === "navigate") {
    // 页面优先走网络，确保版本与登录态最新；断网时退回对应壳页面。
    const fallback =
      url.pathname.startsWith("/scan-login") ? "/scan-login.html" :
      url.pathname.startsWith("/scan-add") ? "/scan-add.html" :
      url.pathname.startsWith("/device") ? "/device.html" : "/index.html";
    event.respondWith(
      fetch(request).catch(() => caches.match(fallback)),
    );
    return;
  }

  if (
    url.pathname.startsWith("/assets/") ||
    /\.(?:js|css|svg|png|ico|webmanifest|woff2?)$/.test(url.pathname)
  ) {
    event.respondWith(
      caches.match(request).then((cached) => {
        if (cached) return cached;
        return fetch(request).then((response) => {
          if (response.ok) {
            const copy = response.clone();
            void caches.open(CACHE).then((cache) => cache.put(request, copy));
          }
          return response;
        });
      }),
    );
  }
});
