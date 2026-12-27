import { Link } from "@/components/app/router"
import type { Snapshot } from "@/lib/api-types"
import { pagePath } from "@/lib/api"
import { useApi } from "@/lib/query"
import { useTheme, type Theme } from "@/lib/theme-context"
import { cn } from "@/lib/utils"

function Soon({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="flex max-w-2xl flex-col gap-3">
      <h1 className="text-xl font-semibold">{title}</h1>
      {children}
    </div>
  )
}

export function SharedPage() {
  const list = useApi<Snapshot>("/api/previews")
  const shared = (list.data?.hosts ?? []).filter((h) => h.shared)
  return (
    <Soon title="Shared services">
      <p className="text-sm text-muted-foreground">Who uses each shared service and what breaks if it sleeps comes here next. For now, the shared addresses:</p>
      {shared.length === 0 ? (
        <p className="text-sm text-muted-foreground">No preview takes a service from another.</p>
      ) : (
        <ul className="flex flex-col gap-1 text-sm">
          {shared.map((h) => (
            <li key={h.host}>
              <span className="font-mono">{h.host}</span>: {h.service} of{" "}
              <Link to={pagePath(h.id)} className="text-indigo-700 dark:text-indigo-300">
                {h.id}
              </Link>
            </li>
          ))}
        </ul>
      )}
      <p className="text-xs text-muted-foreground">
        In a terminal: <span className="font-mono">alm pv share ls</span>
      </p>
    </Soon>
  )
}

export function ActivityPage() {
  return (
    <Soon title="Activity">
      <p className="text-sm text-muted-foreground">
        Long actions (start, wake, remove) will run in the service and show their progress here. Nothing is running.
      </p>
    </Soon>
  )
}

export function SettingsPage() {
  const { theme, setTheme } = useTheme()
  const opts: [Theme, string][] = [
    ["light", "Light"],
    ["dark", "Dark"],
    ["system", "System"],
  ]
  return (
    <Soon title="Settings">
      <fieldset className="flex flex-col gap-2 rounded-xl border bg-card p-4">
        <legend className="px-1 text-sm font-medium">Theme</legend>
        <p className="text-xs text-muted-foreground">Kept by the API, so the extension's popup uses it too.</p>
        <div role="radiogroup" aria-label="Theme" className="flex gap-2">
          {opts.map(([t, label]) => (
            <button
              key={t}
              type="button"
              role="radio"
              aria-checked={theme === t}
              onClick={() => setTheme(t)}
              className={cn(
                "h-8 rounded-lg border px-3 text-sm text-muted-foreground hover:text-foreground",
                theme === t && "border-foreground bg-foreground text-background hover:text-background",
              )}
            >
              {label}
            </button>
          ))}
        </div>
      </fieldset>
      <p className="text-xs text-muted-foreground">The banner, autosleep default, shortcuts and paired browsers come here later.</p>
    </Soon>
  )
}

export function NotFoundPage() {
  return (
    <Soon title="No such page">
      <p className="text-sm text-muted-foreground">This address isn't a page of the dashboard.</p>
      <Link to="/" className="text-sm text-indigo-700 dark:text-indigo-300">
        All previews
      </Link>
    </Soon>
  )
}
