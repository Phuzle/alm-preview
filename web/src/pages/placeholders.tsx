import { Link } from "@/components/app/router"
import type { Snapshot } from "@/lib/api-types"
import { pagePath } from "@/lib/api"
import { useApi } from "@/lib/query"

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
