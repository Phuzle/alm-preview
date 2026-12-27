import { Activity, Boxes, Monitor, Moon, Plus, Search, Settings, Share2, Sun } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import type { ActivityList, Settings as SettingsT, SharedService, Snapshot } from "@/lib/api-types"
import { useLive } from "@/lib/live-context"
import { queryClient, useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { useShortcuts } from "@/lib/use-shortcuts"
import { useTheme, type Theme } from "@/lib/theme-context"
import { cn } from "@/lib/utils"
import { ActivityPill } from "./activity-pill"
import { Link } from "./router"
import { NewPreviewDialog, ShortcutsDialog } from "./shortcuts"
import { Logo } from "./state"

function NavItem({ to, icon, label, count, active }: { to: string; icon: ReactNode; label: string; count?: string; active: boolean }) {
  return (
    <Link
      to={to}
      aria-current={active ? "page" : undefined}
      className={cn(
        "flex h-9 items-center gap-2.5 rounded-lg px-2.5 text-[13px] text-muted-foreground no-underline transition-colors hover:bg-accent hover:text-accent-foreground",
        active && "bg-accent text-accent-foreground",
      )}
    >
      <span className="[&>svg]:size-4">{icon}</span>
      <span className="grow">{label}</span>
      {count && <span className="text-[11px] text-muted-foreground/80 tabular-nums">{count}</span>}
    </Link>
  )
}

function ThemeSwitch() {
  const { theme, setTheme } = useTheme()
  const opts: [Theme, string, ReactNode][] = [
    ["light", "Light", <Sun key="l" />],
    ["dark", "Dark", <Moon key="d" />],
    ["system", "System", <Monitor key="s" />],
  ]
  return (
    <div role="radiogroup" aria-label="Theme" className="flex gap-1 rounded-lg border bg-card p-0.5">
      {opts.map(([t, label, icon]) => (
        <button
          key={t}
          type="button"
          role="radio"
          aria-checked={theme === t}
          title={label}
          onClick={() => setTheme(t)}
          className={cn(
            "flex h-7 grow items-center justify-center gap-1.5 rounded-md text-[11px] text-muted-foreground hover:text-foreground [&>svg]:size-3.5",
            theme === t && "bg-accent text-accent-foreground",
          )}
        >
          {icon}
          <span className="sr-only sm:not-sr-only">{label}</span>
        </button>
      ))}
    </div>
  )
}

function Meter({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex text-[11px] text-muted-foreground">
        <span className="grow">{label}</span>
        <span>{value}</span>
      </div>
      <div className="h-1 rounded-full bg-muted" />
    </div>
  )
}

/** Docker's and the API's state, in words. */
export function StatusPill() {
  const live = useLive()
  const list = useApi<Snapshot>("/api/previews")
  let tone = "text-green-700 dark:text-green-300"
  let dotc = "bg-green-500"
  let text = "Docker and API answer"
  if (list.isError) {
    tone = "text-red-700 dark:text-red-300"
    dotc = "bg-red-500"
    text = list.error.status === 0 ? "The API doesn't answer" : "Docker doesn't answer"
  } else if (live === "lost") {
    tone = "text-amber-700 dark:text-amber-300"
    dotc = "bg-amber-500"
    text = "Live updates lost, retrying"
  } else if (live === "connecting" || list.isPending) {
    tone = "text-muted-foreground"
    dotc = "bg-zinc-500"
    text = "Connecting…"
  }
  return (
    <span role="status" title={list.isError ? list.error.message : undefined} className={cn("inline-flex items-center gap-1.5 text-xs", tone)}>
      <span aria-hidden="true" className={cn("size-[7px] rounded-full", dotc)} />
      {text}
    </span>
  )
}

/** Focuses the page's own search (the log filter) or the top bar's. */
function focusSearch(input: HTMLInputElement | null): boolean {
  const target = document.querySelector<HTMLInputElement>("[data-page-search]") ?? input
  if (!target) return false
  target.focus()
  target.select()
  return true
}

export function Shell({ children }: { children: ReactNode }) {
  const { pathname, search, navigate } = useRouter()
  const list = useApi<Snapshot>("/api/previews")
  const activity = useApi<ActivityList>("/api/activity")
  const settings = useApi<SettingsT>("/api/settings")
  const keys = settings.data?.shortcuts ?? true
  const input = useRef<HTMLInputElement>(null)
  const [dialog, setDialog] = useState<"new" | "help" | null>(null)
  useShortcuts(keys, { search: () => focusSearch(input.current), new: () => setDialog("new"), help: () => setDialog("help") })
  const rows = list.data?.previews ?? []
  // Shared services (W1c) follow their previews: the event stream names
  // /api/previews when one changes, so read them again then.
  const sharedList = useApi<SharedService[]>("/api/shared")
  const shared = sharedList.data?.length ?? 0
  const listAt = list.dataUpdatedAt
  useEffect(() => {
    if (listAt) queryClient.invalidateQueries({ queryKey: ["/api/shared"] })
  }, [listAt])
  const section = pathname.startsWith("/shared")
    ? "shared"
    : pathname.startsWith("/activity")
      ? "activity"
      : pathname.startsWith("/settings")
        ? "settings"
        : "previews"
  const q = pathname === "/" ? (search.get("q") ?? "") : ""
  return (
    <div className="flex min-h-svh flex-col md:flex-row">
      <aside className="flex shrink-0 flex-col gap-1 border-b border-sidebar-border px-3 py-4 md:sticky md:top-0 md:h-svh md:w-60 md:border-r md:border-b-0">
        <Link to="/" className="flex items-center gap-2.5 px-2.5 pb-4 text-foreground no-underline">
          <Logo className="size-[22px]" />
          <strong className="text-sm">alm-preview</strong>
        </Link>
        <nav aria-label="Sections" className="flex flex-col gap-1">
          <NavItem to="/" icon={<Boxes />} label="Previews" count={list.data ? String(rows.length) : undefined} active={section === "previews"} />
          <NavItem to="/shared" icon={<Share2 />} label="Shared services" count={sharedList.data ? String(shared) : undefined} active={section === "shared"} />
          <NavItem
            to="/activity"
            icon={<Activity />}
            label="Activity"
            count={activity.data?.running ? `${activity.data.running} running` : undefined}
            active={section === "activity"}
          />
          <NavItem to="/settings" icon={<Settings />} label="Settings" active={section === "settings"} />
        </nav>
        <div className="hidden grow md:block" />
        <div className="mt-3 hidden flex-col gap-3 border-t border-sidebar-border px-1 pt-3 md:flex">
          <Meter label="Memory, previews" value="not measured" />
          <Meter label="Docker disk" value="not measured" />
          <ThemeSwitch />
        </div>
      </aside>
      <div className="flex min-w-0 grow flex-col">
        <header className="flex flex-wrap items-center gap-3 px-4 pt-4 md:px-7">
          <label className="flex h-9 max-w-md min-w-0 flex-[1_1_200px] items-center gap-2 rounded-lg border bg-card px-3 text-muted-foreground focus-within:ring-2 focus-within:ring-ring/50">
            <Search className="size-3.5" aria-hidden="true" />
            <input
              ref={input}
              aria-label="Search previews, branches, services"
              placeholder="Search previews, branches, services"
              value={q}
              onChange={(e) => {
                const v = e.target.value
                const qs = new URLSearchParams(pathname === "/" ? search : undefined)
                if (v) qs.set("q", v)
                else qs.delete("q")
                const s = qs.toString()
                navigate("/" + (s ? `?${s}` : ""), { replace: pathname === "/" })
              }}
              onKeyDown={(e) => {
                if (e.key === "Escape") (e.target as HTMLInputElement).blur()
              }}
              className="min-w-0 grow bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
            />
            {keys && <Kbd>/</Kbd>}
          </label>
          <span className="grow" />
          <ActivityPill />
          <StatusPill />
          <Button size="lg" aria-label="New preview" onClick={() => setDialog("new")} className="bg-indigo-600 text-white hover:bg-indigo-500">
            <Plus aria-hidden="true" />
            <span className="hidden xl:inline">New preview</span>
            {keys && <Kbd className="bg-white/20 text-white">N</Kbd>}
          </Button>
        </header>
        <NewPreviewDialog open={dialog === "new"} onOpenChange={(o) => setDialog(o ? "new" : null)} />
        <ShortcutsDialog open={dialog === "help"} onOpenChange={(o) => setDialog(o ? "help" : null)} enabled={keys} />
        <main className="flex min-w-0 grow flex-col gap-5 px-4 pt-5 pb-10 md:px-7">{children}</main>
      </div>
    </div>
  )
}
