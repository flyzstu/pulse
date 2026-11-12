import { Bot, GitBranch, Globe, Container, Database, Server, Package, BadgeCheck, type LucideIcon } from "lucide-react";
import { cn } from "@/utils";

/** Best-effort icon for a named source (list + detail views). */
export function sourceIcon(source: string): LucideIcon {
  const s = source.toLowerCase();
  if (s.includes("kubernetes") || s.includes("k8s")) return Container;
  if (s.includes("redis")) return Database;
  if (s.includes("github")) return GitBranch;
  if (s.includes("cert")) return BadgeCheck;
  if (s.includes("agent") || s.includes("智能体")) return Bot;
  if (s.includes("system") || s.includes("系统")) return Server;
  if (s.includes("ci") || s.includes("build") || s.includes("构建")) return Package;
  return Globe;
}

export function SourceAvatar({ source, className }: { source: string; className?: string }) {
  const Icon = sourceIcon(source);
  return (
    <span
      className={cn(
        "flex size-7 shrink-0 items-center justify-center rounded-md border border-line bg-surface-muted text-ink-secondary [&_svg]:size-3.5",
        className,
      )}
      aria-hidden
    >
      <Icon />
    </span>
  );
}
