// The dashboard's shared parts (docs/ui-conventions.md): page header, facts,
// sections, state and ref pills, icon buttons. Pages build from these.

import { Copy, Link2 } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { toast } from "sonner"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { middle } from "@/lib/text"
import { pillFor, type Tone } from "@/lib/pill"
import { cn } from "@/lib/utils"
import { Link } from "./router"

/** A breadcrumb step: a page of the app. */
export interface Crumb {
  label: string
  to: string
}

/** Breadcrumb, a large title with one state pill, actions on the right. */
export function PageHeader({
  title,
  crumbs,
  pill,
  meta,
  actions,
}: {
  title: ReactNode
  crumbs?: Crumb[]
  pill?: ReactNode
  meta?: ReactNode
  actions?: ReactNode
}) {
  return (
    <div className="flex flex-wrap items-end gap-4 pt-3">
      <div className="min-w-0 flex-[1_1_360px]">
        {crumbs && crumbs.length > 0 && (
          <nav aria-label="Breadcrumb" className="mb-2 text-sm text-muted-foreground">
            {crumbs.map((c, i) => (
              <span key={c.to}>
                {i > 0 && <span className="mx-1.5 opacity-50">/</span>}
                <Link to={c.to} className="link">
                  {c.label}
                </Link>
              </span>
            ))}
          </nav>
        )}
        <div className="flex flex-wrap items-center gap-3.5">
          <h1 className="m-0 min-w-0 truncate text-[26px] leading-tight font-medium tracking-[-0.02em]">{title}</h1>
          {pill}
          {meta && <span className="text-sm text-muted-foreground">{meta}</span>}
        </div>
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}

export interface Fact {
  label: string
  value: ReactNode
  mono?: boolean
}

/** Label/value pairs in a row with wide gaps, no box. */
export function Facts({ facts }: { facts: Fact[] }) {
  return (
    <dl className="m-0 flex flex-wrap gap-x-14 gap-y-5">
      {facts.map((f) => (
        <div key={f.label} className="min-w-0">
          <dt className="text-xs text-subtle">{f.label}</dt>
          <dd className={cn("mt-1.5 mb-0 ml-0 text-sm", f.mono && "font-mono text-[13px]")}>{f.value}</dd>
        </div>
      ))}
    </dl>
  )
}

/** A small muted heading over a glass panel. */
export function Section({
  title,
  count,
  actions,
  children,
  className,
}: {
  title: string
  count?: number
  actions?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={cn("flex flex-col gap-3.5", className)}>
      <div className="flex items-center gap-3 px-1">
        <h2 className="m-0 text-[13px] font-medium text-muted-foreground">
          {title}
          {count !== undefined && <span> · {count}</span>}
        </h2>
        {actions && <div className="ml-auto flex items-center gap-2">{actions}</div>}
      </div>
      {children}
    </section>
  )
}

/** A glass panel. */
export function Panel({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("glass", className)} {...props} />
}

const tones: Record<Tone | "ref", string> = {
  ok: "bg-green-100 text-green-800 dark:bg-green-400/12 dark:text-green-300",
  idle: "bg-zinc-200/70 text-zinc-700 dark:bg-white/7 dark:text-zinc-300",
  warn: "bg-amber-100 text-amber-800 dark:bg-amber-400/12 dark:text-amber-300",
  bad: "bg-red-100 text-red-800 dark:bg-red-400/13 dark:text-red-300",
  ref: "bg-indigo-50 text-indigo-700 dark:bg-indigo-400/13 dark:text-indigo-200",
}

const pillBase = "inline-flex h-6 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium whitespace-nowrap"

/** Dot and one word in a state's colour. */
export function Pill({ tone, children, title, className }: { tone: Tone; children: ReactNode; title?: string; className?: string }) {
  return (
    <span title={title} className={cn(pillBase, tones[tone], className)}>
      <span aria-hidden="true" className="size-[7px] rounded-full bg-current" />
      {children}
    </span>
  )
}

/** The pill for an API state word ("running", "partial (2/3 running)"…). */
export function StatePill({ state, suffix, className }: { state: string | undefined | null; suffix?: string; className?: string }) {
  const p = pillFor(state)
  return (
    <Pill tone={p.tone} title={p.detail || undefined} className={className}>
      {p.word}
      {suffix && ` · ${suffix}`}
    </Pill>
  )
}

/** A link to another object of the app, such as a provider preview. */
export function RefPill({ to, children, className }: { to: string; children: ReactNode; className?: string }) {
  return (
    <Link to={to} className={cn(pillBase, tones.ref, "no-underline hover:brightness-110", className)}>
      <Link2 aria-hidden="true" className="size-3" />
      {children}
    </Link>
  )
}

/** A small grey tag next to a name ("current", "public"). */
export function Tag({ children }: { children: ReactNode }) {
  return <span className={cn(pillBase, tones.idle, "h-5 px-2 text-[11px]")}>{children}</span>
}

/**
 * A 34 px icon button with its label as tooltip. When disabled, the tooltip
 * says why (`disabledWhy`).
 */
export function IconButton({
  label,
  disabledWhy,
  children,
  className,
  ...props
}: { label: string; disabledWhy?: string; children: ReactNode } & Omit<ComponentProps<"button">, "aria-label" | "children">) {
  const disabled = props.disabled || !!disabledWhy
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {/* A disabled button gets no pointer events: the span carries the tooltip. */}
        <span className="inline-flex" tabIndex={disabled ? 0 : undefined}>
          <button
            type="button"
            aria-label={label}
            {...props}
            disabled={disabled}
            className={cn(
              "inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground transition-colors hover:bg-foreground/7 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none disabled:pointer-events-none disabled:opacity-40 [&_svg]:size-4",
              className,
            )}
          >
            {children}
          </button>
        </span>
      </TooltipTrigger>
      <TooltipContent>{disabledWhy ?? label}</TooltipContent>
    </Tooltip>
  )
}

/** A long value cut in the middle, the whole of it on hover. */
export function Middle({ text, max = 32, className }: { text: string; max?: number; className?: string }) {
  const short = middle(text, max)
  return (
    <span title={short === text ? undefined : text} className={className}>
      {short}
    </span>
  )
}

/** A service's address as a link; one that doesn't speak HTTP has none:
 * "network only" and its name on Docker's network (db:5432). */
export function Address({ url, network, block }: { url?: string; network?: string; block?: boolean }) {
  if (url)
    return (
      <a href={url} target="_blank" rel="noreferrer noopener" className={cn("link truncate", block && "block")}>
        {url.replace(/^https?:\/\//, "")}
      </a>
    )
  return (
    <span className={cn("min-w-0 items-baseline gap-2", block ? "flex" : "inline-flex")}>
      <span className="font-sans whitespace-nowrap text-muted-foreground">network only</span>
      {network && (
        <span className="truncate font-mono text-[12.5px] text-muted-foreground/80" title="Its name on Docker's network">
          {network}
        </span>
      )}
    </span>
  )
}

/** A command to copy, in a chip with a Copy button. */
export function CopyCommand({ command }: { command: string }) {
  return (
    <span className="inline-flex max-w-full min-w-0 items-center gap-1 rounded-lg bg-foreground/5 py-0.5 pr-0.5 pl-2.5 font-mono text-[12.5px]">
      <span className="truncate">{command}</span>
      <IconButton
        label={`Copy ${command}`}
        className="size-7 shrink-0"
        onClick={() => {
          void navigator.clipboard?.writeText(command)
          toast.success("Copied")
        }}
      >
        <Copy />
      </IconButton>
    </span>
  )
}
