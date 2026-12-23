// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

import { Code2 } from "lucide-react";
import { SOURCE_REPO_URL } from "@/lib/links";
import { cn } from "@/lib/utils";

/** 醒目的“获取源码”入口：登录页、页脚和关于页共用同一个公开地址。 */
export function SourceLink({ className, compact = false }: { className?: string; compact?: boolean }) {
  return (
    <a
      href={SOURCE_REPO_URL}
      target="_blank"
      rel="noopener noreferrer"
      className={cn(
        "inline-flex items-center justify-center gap-1.5 rounded-lg border border-primary/40 bg-primary/10 font-semibold text-primary transition-colors hover:bg-primary/15",
        compact ? "px-2 py-1 text-[11px]" : "px-3 py-1.5 text-xs",
        className,
      )}
    >
      <Code2 className={compact ? "size-3" : "size-3.5"} />
      获取源码
      <span className="font-mono font-normal opacity-75">AGPL-3.0</span>
    </a>
  );
}
