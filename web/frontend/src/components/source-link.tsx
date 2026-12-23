// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

import { SOURCE_REPO_URL } from "@/lib/links";
import { cn } from "@/lib/utils";

/** 登录后的小号浅灰 Source 链接；登录页不显示。 */
export function SourceLink({ className }: { className?: string }) {
  return (
    <a
      href={SOURCE_REPO_URL}
      target="_blank"
      rel="noopener noreferrer"
      title="获取源码 · AGPL-3.0"
      aria-label="Source：获取青禾完整源码（AGPL-3.0）"
      className={cn(
        "inline-block text-[10px] font-normal leading-none tracking-wide text-gray-500 underline decoration-gray-400/70 underline-offset-2 transition-colors hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200",
        className,
      )}
    >
      Source
    </a>
  );
}
