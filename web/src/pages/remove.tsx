import { Loader2, Trash2 } from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"
import { PageHeader, Panel, StatePill } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, apiSend, pagePath, previewPath } from "@/lib/api"
import type { Item, LongStarted, RemovePlan, Snapshot } from "@/lib/api-types"
import { queryClient, useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { buttonLabel, countData, formatBytes, groups, keptLine, sizeOf } from "@/lib/remove"
import { useLongAction } from "@/lib/use-long"
import { cn } from "@/lib/utils"

const kindWord: Record<string, string> = { container: "container", link: "address", rule: "rule", hook: "hook", volume: "volume", image: "image" }

function Row({ it, note, dim, danger }: { it: Item; note: string; dim?: boolean; danger?: boolean }) {
  return (
    <li className={cn("flex min-h-11 items-center gap-3 border-t border-border/70 px-5 py-2 text-[13px] first:border-t-0", dim && "opacity-55")}>
      <span className="w-[74px] shrink-0 text-muted-foreground">{kindWord[it.kind] ?? it.kind}</span>
      <span className="min-w-0 grow truncate font-mono text-xs" title={it.name}>
        {it.name}
      </span>
      <span className={cn("shrink-0 text-xs text-muted-foreground", danger && "text-red-700 dark:text-red-300")}>{note}</span>
    </li>
  )
}

export default function RemovePage({ project, slug }: { project: string; slug: string }) {
  const id = `${project}/${slug}`
  const base = `${previewPath(id)}/remove`
  const { navigate } = useRouter()
  const [data, setData] = useState(false)
  const [action, setAction] = useState<string | null>(null)
  const [refusal, setRefusal] = useState("")
  const keep = useApi<RemovePlan>(base)
  // With data: the sizes for the box's label and the kept rows, and the
  // plan when the box is ticked.
  const withData = useApi<RemovePlan>(`${base}?data=1`)
  const plan = data ? withData : keep
  const list = useApi<Snapshot>("/api/previews")
  const row = list.data?.previews?.find((r) => r.id === id)
  const long = useLongAction(action)

  useEffect(() => {
    const a = long.data
    if (!a || a.outcome === "running") return
    queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    if (a.outcome === "ok") {
      toast.success(a.message || `Removed ${id}`)
      navigate("/", { replace: true })
    } else {
      queryClient.invalidateQueries({ queryKey: [base] })
      queryClient.invalidateQueries({ queryKey: [`${base}?data=1`] })
    }
  }, [long.data, id, navigate, base])

  const failed = long.data?.outcome === "failed" ? long.data.error || "The removal failed." : ""
  const running = action !== null && !failed
  const why = refusal || failed
  // The API's sentences start lowercase (they also go to the CLI).
  const shownRefusal = why && why[0].toUpperCase() + why.slice(1)
  const submit = async () => {
    if (!plan.data) return
    setRefusal("")
    setAction(null)
    try {
      const r = await apiSend<LongStarted>("POST", base, { data, hash: plan.data.hash })
      setAction(r.action)
    } catch (e) {
      const err = e as ApiError
      setRefusal(err.message)
      if (err.status === 409) {
        queryClient.invalidateQueries({ queryKey: [base] })
        queryClient.invalidateQueries({ queryKey: [`${base}?data=1`] })
      }
    }
  }

  const dataItems = (withData.data?.items ?? []).filter((i) => i.kind === "volume" || i.kind === "image")
  const crumbs = [
    { label: "Previews", to: "/" },
    { label: project, to: `/?q=${encodeURIComponent(project)}` },
    { label: slug, to: pagePath(id) },
  ]

  if (keep.isError && keep.error.status === 404) {
    return (
      <>
        <PageHeader title={`No preview ${id}`} crumbs={[{ label: "Previews", to: "/" }]} />
        <p className="mt-2 px-1 text-sm text-muted-foreground">It may have been removed already. {keep.error.message}</p>
      </>
    )
  }

  return (
    <div className="flex max-w-[680px] flex-col gap-7">
      <PageHeader crumbs={crumbs} title="Remove this preview?" pill={row || list.isError ? <StatePill state={row?.state ?? ""} /> : undefined} />
      <p className="-mt-3 px-1 text-sm text-muted-foreground">Exactly what is listed goes. The worktree and its code stay.</p>
      <section aria-label="What goes" className="flex flex-col gap-4">
        <div>
          {plan.isPending && <Skeleton className="h-40 rounded-[14px]" />}
          {plan.isError && (
            <Panel role="alert" className="px-5 py-4 text-sm text-amber-800 dark:text-amber-200">
              What it would remove is not known: {plan.error.message}
            </Panel>
          )}
          {plan.data && (
            <div className="flex flex-col gap-3">
              {(plan.data.items ?? []).length === 0 && (
                <Panel className="px-5 py-4 text-sm text-muted-foreground">Nothing is left in Docker or alm for it; only its record goes.</Panel>
              )}
              {groups(plan.data.items).length > 0 && (
                <ul aria-label="What goes" className="glass m-0 list-none overflow-hidden p-0">
                  {groups(plan.data.items).flatMap((g) =>
                    g.items.map((it) => {
                      const isData = it.kind === "volume" || it.kind === "image"
                      return (
                        <Row
                          key={g.kind + it.name}
                          it={it}
                          danger={isData}
                          note={isData ? `deleted${sizeOf(it) ? ` · ${sizeOf(it)}` : ""}` : it.kind === "hook" ? "runs" : "removed"}
                        />
                      )
                    }),
                  )}
                  {!data &&
                    (plan.data.kept ?? []).map((it) => {
                      const sized = dataItems.find((d) => d.name === it.name)
                      return <Row key={"kept" + it.name} it={it} dim note={`kept${sizeOf(sized) ? ` · ${sizeOf(sized)}` : ""}`} />
                    })}
                </ul>
              )}
              {!data && <p className="m-0 px-1 text-xs text-muted-foreground">{keptLine(plan.data.kept)}</p>}
              {(plan.data.warnings ?? []).length > 0 && (
                <ul role="alert" className="glass m-0 flex list-none flex-col gap-1 px-5 py-3 text-xs text-amber-800 dark:text-amber-200">
                  {(plan.data.warnings ?? []).map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </div>

        <label
          className={cn(
            "glass flex cursor-pointer items-start gap-3 px-5 py-4 text-[13px]",
            data && "border-red-300! bg-red-50! dark:border-red-900! dark:bg-red-950/30!",
          )}
        >
          <Checkbox checked={data} onCheckedChange={(v) => setData(v === true)} disabled={running} className="mt-0.5" />
          <span className="flex flex-col gap-0.5">
            <span className="font-semibold">Also delete its data</span>
            <span className="text-muted-foreground">
              {withData.isPending
                ? "Its volumes and images (measuring…)."
                : dataItems.length === 0
                  ? "It has no volumes or images."
                  : `${countData(dataItems)}${withData.data && withData.data.bytes > 0 ? `, ${formatBytes(withData.data.bytes)}` : ""}.`}{" "}
              Off by default: you can't get these back.
            </span>
          </span>
        </label>

        {shownRefusal && (
          <p role="alert" className="m-0 px-1 text-sm text-red-700 dark:text-red-300">
            {shownRefusal}
          </p>
        )}

        <div className="flex flex-wrap items-center gap-3 pt-1">
          <span className="min-w-0 flex-1 px-1 text-xs text-muted-foreground" aria-live="polite">
            {running ? `Removing ${id}… it runs in the service, so you can leave this page.` : "Runs in the background; see Activity."}
          </span>
          <div className="flex flex-wrap justify-end gap-2.5 max-sm:w-full">
            <Button variant="outline" asChild>
              <Link to={pagePath(id)}>Cancel</Link>
            </Button>
            <Button
              className="bg-red-600 text-white hover:bg-red-700 dark:bg-red-600 dark:hover:bg-red-700"
              disabled={!plan.data || plan.isFetching || running}
              onClick={submit}
            >
              {running ? <Loader2 className="animate-spin" /> : <Trash2 />}
              {plan.data ? buttonLabel(plan.data) : "Remove"}
            </Button>
          </div>
        </div>
      </section>
    </div>
  )
}
