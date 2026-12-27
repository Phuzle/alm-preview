import { cn } from "@/lib/utils"
import type { Kind, StateLook } from "@/lib/states"

const dot: Record<Kind, string> = {
  running: "bg-green-500",
  starting: "bg-indigo-400 animate-pulse",
  failing: "bg-red-500",
  asleep: "bg-blue-500",
  stopped: "bg-zinc-500",
  down: "bg-zinc-600",
  unknown: "bg-transparent ring-1 ring-zinc-500 ring-inset",
}

const badge: Record<Kind, string> = {
  running: "text-green-700 bg-green-100 dark:text-green-300 dark:bg-green-900/40",
  starting: "text-indigo-700 bg-indigo-100 dark:text-indigo-200 dark:bg-indigo-900/50",
  failing: "text-red-700 bg-red-100 dark:text-red-300 dark:bg-red-900/40",
  asleep: "text-blue-700 bg-blue-100 dark:text-blue-300 dark:bg-blue-900/40",
  stopped: "text-zinc-700 bg-zinc-100 dark:text-zinc-300 dark:bg-zinc-700/40",
  down: "text-zinc-700 bg-zinc-100 dark:text-zinc-400 dark:bg-zinc-800/60",
  unknown: "text-zinc-700 bg-zinc-100 dark:text-zinc-300 dark:bg-zinc-800/60",
}

export function StateDot({ kind, className }: { kind: Kind; className?: string }) {
  return <span aria-hidden="true" className={cn("inline-block size-2.5 shrink-0 rounded-full", dot[kind], className)} />
}

/** A state's word (a coloured dot never stands alone). */
export function StateBadge({ look, className }: { look: StateLook; className?: string }) {
  return (
    <span
      title={look.detail || undefined}
      className={cn("inline-flex h-5 items-center rounded-full px-2 text-[11px] font-semibold whitespace-nowrap", badge[look.kind], className)}
    >
      {look.word}
    </span>
  )
}

export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 128 128" aria-hidden="true" className={className}>
      <rect x="44" y="14" width="70" height="56" rx="12" fill="#818CF8" opacity="0.35" />
      <rect x="30" y="32" width="70" height="56" rx="12" fill="#818CF8" opacity="0.65" />
      <rect x="16" y="50" width="70" height="56" rx="12" fill="#818CF8" />
    </svg>
  )
}
