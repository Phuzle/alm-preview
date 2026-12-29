import { ExternalLink, RotateCw, ScrollText } from "lucide-react"
import { useState } from "react"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { Facts, IconButton, PageHeader, Pill, StatePill, type Fact } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { SharedButtons, SharedConfirm } from "@/components/app/shared-actions"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import type { SharedService, SharedUser } from "@/lib/api-types"
import { runPath } from "@/lib/hook-runs"
import { useApi } from "@/lib/query"
import { useSharedActions } from "@/lib/use-shared-actions"
import { andList, sharedServicePath, sharedState, whatElse } from "@/lib/shared"

function time(iso: string | undefined): string {
  if (!iso) return ""
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
}

/** The last on_attach: failed, attached at a time, or not attached. */
function HookPill({ u, provider }: { u: SharedUser; provider: string }) {
  const pill = u.hook_error ? (
    <Pill tone="bad" title={u.hook_error}>
      Hook failed
    </Pill>
  ) : u.state.startsWith("down") ? (
    <Pill tone="idle">Detached</Pill>
  ) : (
    <Pill tone="ok">{u.attached ? `Attached · ${time(u.attached)}` : "Attached"}</Pill>
  )
  if (!u.hook_run) return pill
  // The provider keeps the run: its output is on the provider's Hooks tab.
  return (
    <Link to={runPath(provider, u.hook_run)} aria-label={`on_attach run for ${u.id}`} className="rounded-full no-underline hover:brightness-110">
      {pill}
    </Link>
  )
}

export default function SharedServicePage({ provider, service }: { provider: string; service: string }) {
  const shared = useApi<SharedService[]>("/api/shared")
  const acts = useSharedActions()
  const [more, setMore] = useState(false)
  const s = shared.data?.find((x) => x.provider === provider && x.service === service)
  const crumbs = [
    { label: "Shared", to: "/shared" },
    { label: provider, to: pagePath(provider) },
  ]

  if (shared.isPending) return <Skeleton className="h-[300px] rounded-[18px]" aria-label="Loading" />
  if (shared.isError && !s)
    return (
      <>
        <PageHeader title={service} crumbs={crumbs} />
        <div role="alert" className="glass border-amber-400/30 p-5 text-sm">
          Not known: {shared.error.message}
        </div>
      </>
    )
  if (!s)
    return (
      <>
        <PageHeader title={service} crumbs={crumbs} />
        <p className="-mt-5 px-1 text-sm text-muted-foreground">
          {provider} doesn't share a service called {service} (any more).{" "}
          <Link to="/shared" className="link">
            All shared services
          </Link>
        </p>
      </>
    )

  const users = s.users ?? []
  const breaking = [...new Set(users.filter((u) => !u.state.startsWith("down")).map((u) => u.id))].sort()
  const everyone = whatElse(shared.data, provider)
  const also = (shared.data ?? []).filter((x) => x.provider === provider && x.service !== service).sort((a, b) => a.service.localeCompare(b.service))
  const failed = users.filter((u) => u.hook_error).length
  const facts: Fact[] = [
    {
      label: "Address",
      mono: true,
      value: s.url ? (
        <a href={s.url} target="_blank" rel="noreferrer noopener" className="link">
          {s.url.replace(/^https?:\/\//, "")}
        </a>
      ) : (
        <span className="font-sans text-muted-foreground">network only</span>
      ),
    },
    {
      label: "Provided by",
      value: (
        <Link to={pagePath(provider)} className="link">
          {provider}
        </Link>
      ),
    },
    { label: "Network name", mono: true, value: s.alias || "—" },
    {
      label: "on_attach",
      value:
        users.length === 0 ? "—" : failed ? `${failed} of ${users.length} failed` : `ran for ${users.length === 1 ? "1 preview" : `${users.length} previews`}`,
    },
  ]

  return (
    <>
      <PageHeader
        crumbs={crumbs}
        title={service}
        pill={<StatePill state={sharedState(s)} />}
        actions={
          <>
            {s.url && (
              <a href={s.url} target="_blank" rel="noreferrer noopener" className="btn btn-primary">
                <ExternalLink className="size-[15px]" aria-hidden="true" /> Open
              </a>
            )}
            <Link
              to={`${pagePath(provider, "logs")}?svc=${encodeURIComponent(service)}`}
              aria-label="Logs"
              title="Logs"
              className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground [&_svg]:size-4"
            >
              <ScrollText />
            </Link>
            <SharedButtons s={s} acts={acts} />
          </>
        }
      />
      <div className="-mt-3 px-1">
        <Facts facts={facts} />
      </div>

      <section className="flex flex-col gap-3.5">
        <h2 className="m-0 px-1 text-[13px] font-medium text-muted-foreground">Used by · {users.length}</h2>
        {users.length === 0 ? (
          <div className="glass p-6 text-sm text-muted-foreground">
            No preview uses it. Another preview takes it with{" "}
            <span className="font-mono text-[13px]">
              alm pv up --share {service}={provider}
            </span>
            .
          </div>
        ) : (
          <DataTable label="Used by" minWidth={640}>
            <thead>
              <tr>
                <Th width="40%">Used by</Th>
                <Th width="18%">State</Th>
                <Th width="30%">Hook</Th>
                <Th width="12%" align="right" />
              </tr>
            </thead>
            <tbody>
              {users.map((u) => (
                <Tr key={u.id + u.service} to={pagePath(u.id)}>
                  <RowHead>
                    <RowLink to={pagePath(u.id)}>{u.id}</RowLink>
                    {u.service !== service && <div className="mt-0.5 text-xs text-muted-foreground">as its {u.service}</div>}
                  </RowHead>
                  <Td>
                    <StatePill state={u.state === "not known" ? "" : u.state} />
                  </Td>
                  <Td>
                    <HookPill u={u} provider={provider} />
                  </Td>
                  <Td align="right">
                    <IconButton label="Run the hook again" disabledWhy="Running one preview's hook again isn't in the API yet; Restart runs them all">
                      <RotateCw />
                    </IconButton>
                  </Td>
                </Tr>
              ))}
            </tbody>
          </DataTable>
        )}
      </section>

      {(breaking.length > 0 || everyone.length > 0) && (
        <div className="glass -mt-3 flex flex-col gap-3 border-amber-400/25 px-5 py-4">
          <div className="flex flex-wrap items-center gap-3.5">
            <Pill tone="warn">If {provider} stops</Pill>
            <span className="text-sm">
              {breaking.length > 0 ? (
                <>
                  {breaking.map((id, i) => (
                    <span key={id}>
                      {i > 0 && (i === breaking.length - 1 ? " and " : ", ")}
                      <Link to={pagePath(id)} className="link">
                        {id}
                      </Link>
                    </span>
                  ))}{" "}
                  {breaking.length === 1 ? "loses" : "lose"} {service}
                </>
              ) : (
                <span className="text-muted-foreground">nothing loses {service}</span>
              )}
            </span>
            {(everyone.length > 0 || s.sleep_refused) && (
              <button type="button" className="link ml-auto text-[13px]" aria-expanded={more} onClick={() => setMore(!more)}>
                {more ? "Less" : "What else"}
              </button>
            )}
          </div>
          {more && (
            <ul className="m-0 flex list-none flex-col gap-1.5 p-0 text-sm" aria-label={`What each preview loses if ${provider} stops`}>
              {everyone.map((e) => (
                <li key={e.id}>
                  <Link to={pagePath(e.id)} className="link">
                    {e.id}
                  </Link>{" "}
                  <span className="text-muted-foreground">
                    {e.loses.length > 0 && `loses ${andList(e.loses)}`}
                    {e.loses.length > 0 && e.wired && "; "}
                    {e.wired && "its calls to it fail (wired)"}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {more && s.sleep_refused && <p className="m-0 text-xs text-muted-foreground">It can't sleep: {s.sleep_refused}.</p>}
        </div>
      )}

      {also.length > 0 && (
        <DataTable label={`Also from ${provider}`} size="sm" minWidth={640}>
          <thead>
            <tr>
              <Th width="40%">Also from {provider}</Th>
              <Th width="20%">State</Th>
              <Th width="40%">Address</Th>
            </tr>
          </thead>
          <tbody>
            {also.map((o) => {
              const to = sharedServicePath(o.provider, o.service)
              return (
                <Tr key={o.service} to={to} open={o.url || undefined}>
                  <RowHead>
                    <RowLink to={to} className="text-sm">
                      {o.service}
                    </RowLink>
                  </RowHead>
                  <Td>
                    <StatePill state={sharedState(o)} />
                  </Td>
                  <Td mono>
                    {o.url ? (
                      <a href={o.url} target="_blank" rel="noreferrer noopener" className="link block truncate">
                        {o.url.replace(/^https?:\/\//, "")}
                      </a>
                    ) : (
                      <span className="font-sans text-muted-foreground">network only</span>
                    )}
                  </Td>
                </Tr>
              )
            })}
          </tbody>
        </DataTable>
      )}
      <SharedConfirm acts={acts} />
    </>
  )
}
