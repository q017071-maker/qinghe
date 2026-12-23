// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

import type { CapacitorConfig } from '@capacitor/cli';

// 服务器地址只在构建时由环境变量注入，不写入源码或提交到公开仓库。
const serverUrl = process.env.QINGHE_SERVER_URL?.trim();
if (!serverUrl || !serverUrl.startsWith('https://')) {
  throw new Error('QINGHE_SERVER_URL is required and must start with https:// (for example https://your-domain.example)');
}

const config: CapacitorConfig = {
  appId: 'com.qinghe.app',
  appName: '青禾',
  webDir: '../web/dist',
  server: { url: serverUrl, cleartext: false, androidScheme: 'https' },
  android: {
    backgroundColor: '#f7f8fa',
  },
};

export default config;
