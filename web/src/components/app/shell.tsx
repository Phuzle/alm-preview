// The app's frame (docs/ui-conventions.md, "Layout"): a floating glass top
// bar with the sections in one segmented control, ⌘K, New preview and a ⋯
// menu; under 640 px the sections move to a bottom tab bar. Content is
// centred, at most 1180 px wide, over a soft indigo halo.

import {
  Activity,
  Boxes,
  Database,
  Keyboard,
  LayoutDashboard,
  Monitor,
  Moon,
  MoreHorizontal,
  Plus,
  Search,
  Settings,
  Share2,
  Signpost,
  Stethoscope,
  Sun,
} from "lucide-react"
import { useEffect, useMemo, useState, type ReactNode } from "react"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Kbd } from "@/components/ui/kbd"
import type { Settings as SettingsT, SharedService, Snapshot } from "@/lib/api-types"
import type { DoctorReport } from "@/lib/doctor"
import { problemCount } from "@/lib/problems"
import { jumpItems, type JumpAction, type JumpItem } from "@/lib/jump"
import { useLive } from "@/lib/live-context"
import { queryClient, useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { useTheme, type Theme } from "@/lib/theme-context"
import { moveRow, openRow } from "@/lib/use-list-nav"
import { useShortcuts } from "@/lib/use-shortcuts"
import { cn } from "@/lib/utils"
import { ActivityPill } from "./activity-pill"
import { JumpDialog } from "./jump"
import { Link } from "./router"
import { NewPreviewDialog, ShortcutsDialog } from "./shortcuts"
import { Logo } from "./state"

interface SectionLink {
  key: string
  to: string
  label: string
  icon: ReactNode
}

const sections: SectionLink[] = [
  { key: "overview", to: "/overview", label: "Overview", icon: <LayoutDashboard /> },
  { key: "previews", to: "/", label: "Previews", icon: <Boxes /> },
  { key: "shared", to: "/shared", label: "Shared", icon: <Share2 /> },
  { key: "routing", to: "/routing", label: "Routing", icon: <Signpost /> },
  { key: "data", to: "/data", label: "Data", icon: <Database /> },
  { key: "doctor", to: "/doctor", label: "Doctor", icon: <Stethoscope /> },
]

/** Doctor's dot: it has something to say. */
function DoctorDot({ section }: { section: string }) {
  const r = useApi<DoctorReport>("/api/doctor")
  const list = useApi<Snapshot>("/api/previews")
  const n = problemCount(list.data, r.data)
  if (section !== "doctor" || n === 0) return null
  return <span aria-label={`${n} to look at`} className="ml-1.5 inline-block size-[7px] rounded-full bg-amber-500 align-middle dark:bg-amber-400" />
}

function sectionOf(pathname: string): string | null {
  if (pathname === "/" || pathname.startsWith("/p/")) return "previews"
  for (const s of sections) if (s.to !== "/" && pathname.startsWith(s.to)) return s.key
  return null
}

/** Docker's and the API's trouble, in words; nothing while all is well. */
export function StatusPill() {
  const live = useLive()
  const list = useApi<Snapshot>("/api/previews")
  let tone = ""
  let text = ""
  if (list.isError) {
    tone = "bg-red-100 text-red-800 dark:bg-red-400/13 dark:text-red-300"
    text = list.error.status === 0 ? "API doesn't answer" : "Docker doesn't answer"
  } else if (live === "lost") {
    tone = "bg-amber-100 text-amber-800 dark:bg-amber-400/12 dark:text-amber-300"
    text = "Live updates lost"
  }
  if (!text) return null
  return (
    <span
      role="status"
      title={list.isError ? list.error.message : "Retrying"}
      className={cn("inline-flex h-7 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium whitespace-nowrap", tone)}
    >
      <span aria-hidden="true" className="size-[7px] rounded-full bg-current" />
      {text}
    </span>
  )
}

const themes: [Theme, string, ReactNode][] = [
  ["light", "Light", <Sun key="l" />],
  ["dark", "Dark", <Moon key="d" />],
  ["system", "System", <Monitor key="s" />],
]

function MoreMenu({ onShortcuts }: { onShortcuts: () => void }) {
  const { navigate } = useRouter()
  const { theme, setTheme } = useTheme()
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label="Settings and theme"
          title="Settings and theme"
          className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none aria-expanded:bg-foreground/7"
        >
          <MoreHorizontal className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => navigate("/settings")}>
          <Settings /> Settings
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => navigate("/activity")}>
          <Activity /> Activity
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onShortcuts}>
          <Keyboard /> Keyboard shortcuts
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuLabel>Theme</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={theme} onValueChange={(t) => setTheme(t as Theme)}>
          {themes.map(([t, label, icon]) => (
            <DropdownMenuRadioItem key={t} value={t}>
              {icon} {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** Focuses the page's own filter, if it has one. */
function focusPageSearch(): boolean {
  const target = document.querySelector<HTMLInputElement>("[data-page-search]")
  if (!target) return false
  target.focus()
  target.select()
  return true
}

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform)

export function Shell({ children }: { children: ReactNode }) {
  const { pathname, navigate } = useRouter()
  const { setTheme } = useTheme()
  const list = useApi<Snapshot>("/api/previews")
  const settings = useApi<SettingsT>("/api/settings")
  const keys = settings.data?.shortcuts ?? true
  const [dialog, setDialog] = useState<"new" | "help" | "jump" | null>(null)
  // Shared services follow their previews: the event stream names
  // /api/previews when one changes, so read them again then.
  const shared = useApi<SharedService[]>("/api/shared")
  const listAt = list.dataUpdatedAt
  useEffect(() => {
    if (listAt) queryClient.invalidateQueries({ queryKey: ["/api/shared"] })
  }, [listAt])

  const actions: JumpAction[] = [
    { action: "new", label: "New preview", words: "create up start" },
    { action: "settings", label: "Settings", words: "preferences autosleep pairing" },
    { action: "activity", label: "Activity", words: "log history" },
    { action: "shortcuts", label: "Keyboard shortcuts", words: "keys help" },
    { action: "theme-light", label: "Light theme", words: "appearance" },
    { action: "theme-dark", label: "Dark theme", words: "appearance" },
    { action: "theme-system", label: "System theme", words: "appearance" },
  ]
  // eslint-disable-next-line react-hooks/exhaustive-deps -- actions are constant
  const items = useMemo(() => jumpItems(list.data, shared.data, actions), [list.data, shared.data])
  const pick = (it: JumpItem) => {
    if (it.to) navigate(it.to)
    else if (it.href) window.open(it.href, "_blank", "noopener")
    else if (it.action === "new") setDialog("new")
    else if (it.action === "shortcuts") setDialog("help")
    else if (it.action === "settings") navigate("/settings")
    else if (it.action === "activity") navigate("/activity")
    else if (it.action?.startsWith("theme-")) setTheme(it.action.slice(6) as Theme)
  }

  useShortcuts(keys, {
    jump: () => setDialog((d) => (d === "jump" ? null : "jump")),
    search: () => focusPageSearch() || (setDialog("jump"), true),
    new: () => setDialog("new"),
    help: () => setDialog("help"),
    down: () => moveRow(1),
    up: () => moveRow(-1),
    open: () => openRow(),
  })

  const section = sectionOf(pathname)
  return (
    <div className="relative min-h-svh overflow-x-clip">
      <div aria-hidden="true" className="halo pointer-events-none absolute inset-x-0 top-0 h-[720px]" />
      <div className="relative mx-auto flex max-w-[1180px] flex-col gap-9 px-4 pt-3 pb-24 sm:px-6 sm:pt-4 sm:pb-16">
        <header className="glass sticky top-3 z-40 flex items-center gap-2.5 py-[7px] pr-2 pl-3.5">
          <Link to="/" aria-label="alm-preview, Previews" className="mr-2 flex items-center gap-2.5 font-semibold text-foreground no-underline">
            <Logo className="size-[22px]" />
            <span className="hidden whitespace-nowrap min-[420px]:inline sm:hidden lg:inline">alm-preview</span>
          </Link>
          <nav aria-label="Sections" className="well hidden sm:flex">
            {sections.map((s) => (
              <Link key={s.key} to={s.to} aria-current={section === s.key ? "page" : undefined} className="seg">
                {s.label}
                <DoctorDot section={s.key} />
              </Link>
            ))}
          </nav>
          <div className="ml-auto flex min-w-0 items-center gap-2">
            <ActivityPill />
            <StatusPill />
            <button
              type="button"
              onClick={() => setDialog("jump")}
              aria-label="Jump to…"
              aria-keyshortcuts={isMac ? "Meta+K" : "Control+K"}
              className="btn hidden w-[220px] justify-start text-muted-foreground xl:inline-flex"
            >
              <Search aria-hidden="true" className="size-[15px]" />
              Jump to…
              <Kbd className="ml-auto">{isMac ? "⌘K" : "Ctrl K"}</Kbd>
            </button>
            <button
              type="button"
              onClick={() => setDialog("jump")}
              aria-label="Jump to…"
              className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground xl:hidden"
            >
              <Search className="size-4" />
            </button>
            <button type="button" onClick={() => setDialog("new")} aria-label="New preview" className="btn btn-primary px-2.5 lg:px-4">
              <Plus aria-hidden="true" className="size-[15px]" />
              <span className="hidden lg:inline">New preview</span>
            </button>
            <MoreMenu onShortcuts={() => setDialog("help")} />
          </div>
        </header>
        <main className="flex min-w-0 flex-col gap-9">{children}</main>
      </div>
      <nav aria-label="Sections" className="glass fixed inset-x-3 bottom-3 z-40 flex justify-around p-1.5 sm:hidden">
        {sections.map((s) => (
          <Link
            key={s.key}
            to={s.to}
            aria-current={section === s.key ? "page" : undefined}
            className="flex min-w-0 flex-1 flex-col items-center gap-1 rounded-xl px-1 py-1.5 text-[11px] text-muted-foreground no-underline aria-[current=page]:bg-foreground/8 aria-[current=page]:text-foreground [&>svg]:size-5"
          >
            {s.icon}
            <span>
              {s.label}
              <DoctorDot section={s.key} />
            </span>
          </Link>
        ))}
      </nav>
      <JumpDialog open={dialog === "jump"} onOpenChange={(o) => setDialog(o ? "jump" : null)} items={items} onPick={pick} />
      <NewPreviewDialog open={dialog === "new"} onOpenChange={(o) => setDialog(o ? "new" : null)} />
      <ShortcutsDialog open={dialog === "help"} onOpenChange={(o) => setDialog(o ? "help" : null)} enabled={keys} />
    </div>
  )
}
