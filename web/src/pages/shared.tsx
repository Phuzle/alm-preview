import { AlertTriangle } from "lucide-react"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { PageHeader, StatePill } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { SharedButtons, SharedConfirm } from "@/components/app/shared-actions"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import type { SharedService } from "@/lib/api-types"
import { useApi } from "@/lib/query"
import { useSharedActions } from "@/lib/use-shared-actions"
import { byProvider, sharedServicePath, sharedState, usersOnce } from "@/lib/shared"

export default function SharedPage() {
  const shared = useApi<SharedService[]>("/api/shared")
  const acts = useSharedActions()
  const groups = byProvider(shared.data)
  const n = shared.data?.length ?? 0
  return (
    <>
      <PageHeader
        title="Shared"
        meta={shared.data ? `${n === 1 ? "1 service" : `${n} services`} · ${groups.length === 1 ? "1 provider" : `${groups.length} providers`}` : undefined}
      />
      <p className="-mt-6 px-1 text-sm text-muted-foreground">
        Services one preview runs for others (<span className="font-mono text-[13px]">alm pv up --share</span>).
      </p>

      {shared.isPending && <Skeleton className="h-[236px] rounded-[18px]" aria-label="Loading" />}
      {shared.isError && (
        <div role="alert" className="glass flex items-start gap-3 border-amber-400/30 p-5 text-sm">
          <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-300" aria-hidden="true" />
          Not known: {shared.error.message}
        </div>
      )}
      {shared.data && n === 0 && (
        <div className="glass p-10 text-center text-sm text-muted-foreground">
          No preview shares a service. A manifest marks one <span className="font-mono">shareable</span>, and another preview takes it with{" "}
          <span className="font-mono">alm pv up --share SERVICE=PROJECT/SLUG</span>.
        </div>
      )}
      {(shared.data ?? []).some((s) => s.state === "not known") && (
        <p role="alert" className="-mt-5 px-1 text-sm text-amber-700 dark:text-amber-300">
          Docker doesn't answer, so states are not known.
        </p>
      )}

      {groups.map((g) => (
        <section key={g.provider} aria-labelledby={`p-${g.provider}`} className="flex flex-col gap-3.5">
          <div className="flex items-baseline gap-3 px-1">
            <h2 id={`p-${g.provider}`} className="m-0 text-[15px] font-medium">
              <Link to={pagePath(g.provider)} className="text-foreground no-underline hover:underline">
                {g.provider}
              </Link>
            </h2>
            <span className="text-sm text-muted-foreground">{g.services.length === 1 ? "1 service" : `${g.services.length} services`}</span>
          </div>
          <DataTable label={`Shared by ${g.provider}`}>
            <thead>
              <tr>
                <Th width="22%">Service</Th>
                <Th width="15%">State</Th>
                <Th width="30%">Address</Th>
                <Th width="23%">Used by</Th>
                <Th width="10%" align="right" />
              </tr>
            </thead>
            <tbody>
              {g.services.map((s) => {
                const to = sharedServicePath(s.provider, s.service)
                const users = usersOnce(s)
                return (
                  <Tr key={s.service} to={to} open={s.url || undefined}>
                    <RowHead>
                      <RowLink to={to}>{s.service}</RowLink>
                      {(s.users ?? []).some((u) => u.hook_error) && <div className="mt-0.5 text-xs text-red-700 dark:text-red-300">an on_attach failed</div>}
                    </RowHead>
                    <Td>
                      <StatePill state={sharedState(s)} />
                    </Td>
                    <Td mono>
                      {s.url ? (
                        <a href={s.url} target="_blank" rel="noreferrer noopener" className="link block truncate">
                          {s.url.replace(/^https?:\/\//, "")}
                        </a>
                      ) : (
                        <span className="font-sans text-muted-foreground">network only</span>
                      )}
                    </Td>
                    <Td>
                      {users.length ? (
                        <span className="flex flex-wrap gap-x-3 gap-y-0.5">
                          {users.map((u) => (
                            <Link key={u} to={pagePath(u)} className="link">
                              {u}
                            </Link>
                          ))}
                        </span>
                      ) : (
                        <span className="text-muted-foreground">nobody</span>
                      )}
                    </Td>
                    <Td align="right">
                      <span className="inline-flex justify-end">
                        <SharedButtons s={s} acts={acts} />
                      </span>
                    </Td>
                  </Tr>
                )
              })}
            </tbody>
          </DataTable>
        </section>
      ))}
      <SharedConfirm acts={acts} />
    </>
  )
}
