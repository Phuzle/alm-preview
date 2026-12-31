import { AlertTriangle, ArrowRight, Plus, Search, Trash2 } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { AddRuleDialog } from "@/components/app/add-rule-dialog"
import { DataTable, RowHead, Td, Th, Tr } from "@/components/app/data-table"
import { IconButton, PageHeader, Pill, StatePill } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, apiSend, pagePath } from "@/lib/api"
import type { Resolved, RuleRow, Snapshot } from "@/lib/api-types"
import { queryClient, useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { fixedHosts, headerProblem, resolvePath, whenText } from "@/lib/routing"

function Step({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="text-xs text-muted-foreground">{label}</span>
      {children}
    </div>
  )
}

const arrow = (
  <span className="pt-[18px] text-muted-foreground" aria-hidden="true">
    <ArrowRight className="size-4" />
  </span>
)

/** The lookup's answer, step by step: rule, preview, service, container. */
function Steps({ r }: { r: Resolved }) {
  const rule = r.rule
  return (
    <div className="glass -mt-4 flex flex-col gap-4 px-7 py-6" aria-live="polite" aria-label="Where it goes">
      <div className="flex flex-wrap gap-7">
        <Step label="Rule">
          <span className="font-mono text-sm">
            {rule ? (
              <>
                {rule.id ? (
                  <a href={`#rule-${rule.id}`} className="link">
                    {rule.id}
                  </a>
                ) : (
                  "outside alm-preview"
                )}{" "}
                · {whenText(rule)}
              </>
            ) : r.link ? (
              <span className="font-sans text-muted-foreground">none: the address's own link</span>
            ) : (
              <span className="font-sans text-muted-foreground">no link</span>
            )}
          </span>
        </Step>
        {r.preview && (
          <>
            {arrow}
            <Step label="Preview">
              <span className="font-mono text-sm">
                <Link to={pagePath(r.preview)} className="link">
                  {r.preview}
                </Link>
              </span>
              {r.wakes ? <Pill tone="idle">Asleep · wakes</Pill> : <StatePill state={r.state === "not known" ? "" : (r.state ?? "")} />}
            </Step>
            {arrow}
            <Step label="Service">
              <span className="font-mono text-sm">
                <Link to={`${pagePath(r.preview, "logs")}?svc=${encodeURIComponent(r.service ?? "")}`} className="link">
                  {r.service || "—"}
                </Link>
              </span>
            </Step>
            {arrow}
            <Step label="Container">
              <span className="font-mono text-sm">
                {r.container ? (
                  <>
                    {r.container}
                    {r.host_port && <span className="text-muted-foreground"> :{r.host_port.split(":").pop()}</span>}
                  </>
                ) : (
                  <span className="font-sans text-muted-foreground">
                    {r.state === "not known" ? "not known" : r.wakes ? "starts on visit" : "none running"}
                  </span>
                )}
              </span>
            </Step>
          </>
        )}
      </div>
      {r.redirect && (
        <p className="m-0 text-sm text-muted-foreground">
          http:// is sent to <span className="font-mono">{r.redirect}</span> first; the steps above are for that address.
        </p>
      )}
      {r.why && (
        <p className="m-0 flex items-start gap-2 text-sm text-amber-700 dark:text-amber-300">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" /> {r.why}
        </p>
      )}
      {(r.skipped ?? []).length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0 text-[13px] text-muted-foreground" aria-label="Rules that don't apply">
          {(r.skipped ?? []).map((s, i) => (
            <li key={s.id || i}>
              <span className="font-mono">{s.id || "a rule outside alm-preview"}</span> ({whenText(s)}): {s.note}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export default function RoutingPage() {
  const { search, setParams } = useRouter()
  const url = search.get("url") ?? ""
  const header = search.get("header") ?? ""
  const [draft, setDraft] = useState(url)
  const [hdr, setHdr] = useState(header)
  const field = useRef<HTMLInputElement>(null)
  const snap = useApi<Snapshot>("/api/previews")
  const bad = headerProblem(header)
  const lookup = useApi<Resolved>(bad ? null : resolvePath(url, header))
  // The rule asked about stays set while the dialog closes, so its words don't blank.
  const [remove, setRemove] = useState<RuleRow | null>(null)
  const [asking, setAsking] = useState(false)
  const [adding, setAdding] = useState(false)

  // Typing updates the page URL after a pause; the URL drives the lookup.
  useEffect(() => {
    if (draft === url && hdr === header) return
    const t = setTimeout(() => setParams({ url: draft.trim() || null, header: hdr.trim() || null }), 300)
    return () => clearTimeout(t)
  }, [draft, hdr, url, header, setParams])
  // "/" focuses the field, as on the logs.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (e.key === "/" && !e.metaKey && !e.ctrlKey && !(t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement)) {
        e.preventDefault()
        field.current?.focus()
      }
    }
    window.addEventListener("keydown", on)
    return () => window.removeEventListener("keydown", on)
  }, [])

  const rules = snap.data?.routes ?? []
  const fixed = fixedHosts(snap.data?.hosts)
  const matched = lookup.data?.rule?.id

  const doRemove = async (r: RuleRow) => {
    try {
      await apiSend("POST", "/api/routes/remove", { rules: [r.id] })
      toast.success(`Removed rule ${r.id}`)
    } catch (e) {
      toast.error((e as ApiError).message)
    }
    queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    queryClient.invalidateQueries({ queryKey: ["/api/routes"] })
  }

  return (
    <>
      <PageHeader title="Routing" />
      <form
        role="search"
        className="glass -mt-4 flex flex-wrap items-center gap-3 border-indigo-400/35 px-5 py-3 sm:h-[60px] sm:flex-nowrap sm:py-0"
        onSubmit={(e) => {
          e.preventDefault()
          setParams({ url: draft.trim() || null, header: hdr.trim() || null })
        }}
      >
        <Search className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <input
          ref={field}
          aria-label="Address to look up"
          placeholder="shop.localhost/api/pay"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          spellCheck={false}
          autoFocus
          className="min-w-0 flex-[1_1_240px] border-0 bg-transparent font-mono text-base outline-none placeholder:text-muted-foreground/60"
        />
        <input
          aria-label="With a header (optional)"
          placeholder="X-Preview: b"
          value={hdr}
          onChange={(e) => setHdr(e.target.value)}
          spellCheck={false}
          aria-invalid={!!bad || undefined}
          className="well h-9 w-full rounded-[9px] px-3 font-mono text-[13px] outline-none placeholder:text-muted-foreground/60 sm:w-[200px]"
        />
      </form>
      {bad && <p className="-mt-5 px-1 text-sm text-amber-700 dark:text-amber-300">Header: {bad}</p>}

      {url && lookup.isPending && !bad && <Skeleton className="-mt-4 h-[104px] rounded-[18px]" aria-label="Looking up" />}
      {url && lookup.isError && (
        <div role="alert" className="glass -mt-4 flex items-start gap-3 border-amber-400/30 p-5 text-sm">
          <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-300" aria-hidden="true" />
          {lookup.error.message}
        </div>
      )}
      {url && lookup.data && <Steps r={lookup.data} />}

      <section className="flex flex-col gap-3.5" aria-labelledby="rules">
        <div className="flex items-center justify-between gap-3 px-1">
          <h2 id="rules" className="m-0 text-[15px] font-medium">
            Rules
          </h2>
          <Button variant="outline" size="sm" onClick={() => setAdding(true)} disabled={!snap.data}>
            <Plus /> Add rule
          </Button>
        </div>
        {snap.isError ? (
          <div role="alert" className="glass flex items-start gap-3 border-amber-400/30 p-5 text-sm">
            <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-300" aria-hidden="true" />
            Rules not known: {snap.error.message}
          </div>
        ) : snap.isPending ? (
          <Skeleton className="h-[120px] rounded-[18px]" />
        ) : rules.length === 0 ? (
          <div className="glass p-6 text-sm text-muted-foreground">No rules. A rule sends some requests to an address to another preview.</div>
        ) : (
          <DataTable label="Rules" minWidth={760}>
            <thead>
              <tr>
                <Th width="10%">Rule</Th>
                <Th width="28%">Address</Th>
                <Th width="26%">When</Th>
                <Th width="28%">Goes to</Th>
                <Th width="8%" align="right" />
              </tr>
            </thead>
            <tbody>
              {rules.map((r) => (
                <Tr
                  key={r.id}
                  to={pagePath(r.target)}
                  className={matched === r.id ? "bg-indigo-500/8" : undefined}
                  aria-current={matched === r.id ? "true" : undefined}
                >
                  <RowHead>
                    <span id={`rule-${r.id}`} className={matched === r.id ? "font-mono font-semibold text-indigo-700 dark:text-indigo-300" : "font-mono"}>
                      {r.id}
                    </span>
                    {matched === r.id && <span className="sr-only"> (applies to the address looked up)</span>}
                  </RowHead>
                  <Td mono>{r.host}</Td>
                  <Td mono>
                    {whenText(r)}
                    {!r.live && (
                      <div className="mt-0.5 font-sans text-xs text-amber-700 dark:text-amber-300">not applied{r.waiting ? `: ${r.waiting}` : ""}</div>
                    )}
                  </Td>
                  <Td>
                    <Link to={pagePath(r.target)} data-nav-link className="link">
                      {r.target}
                      {r.target_service && r.target_service !== "web" ? ` · ${r.target_service}` : ""}
                    </Link>
                  </Td>
                  <Td align="right">
                    <IconButton
                      label={`Remove rule ${r.id}`}
                      onClick={() => {
                        setRemove(r)
                        setAsking(true)
                      }}
                    >
                      <Trash2 />
                    </IconButton>
                  </Td>
                </Tr>
              ))}
            </tbody>
          </DataTable>
        )}
      </section>

      {fixed.length > 0 && (
        <DataTable label="Fixed addresses" size="sm" minWidth={560}>
          <thead>
            <tr>
              <Th width="45%">Fixed address</Th>
              <Th width="30%">Held by</Th>
              <Th width="25%">Service</Th>
            </tr>
          </thead>
          <tbody>
            {fixed.map((h) => (
              <Tr key={h.host} to={pagePath(h.id)} open={`https://${h.host}`}>
                <RowHead>
                  <a href={`https://${h.host}`} target="_blank" rel="noreferrer noopener" className="link font-mono text-sm">
                    {h.host}
                  </a>
                </RowHead>
                <Td>
                  <Link to={pagePath(h.id)} data-nav-link className="link">
                    {h.id}
                  </Link>
                </Td>
                <Td mono muted>
                  {h.current ? "the project's address" : h.service}
                </Td>
              </Tr>
            ))}
          </tbody>
        </DataTable>
      )}

      <AddRuleDialog hosts={snap.data?.hosts} previews={snap.data?.previews} open={adding} onOpenChange={setAdding} />

      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove rule {remove?.id}?</AlertDialogTitle>
            <AlertDialogDescription>
              {remove &&
                `Requests to ${remove.host} (${whenText(remove)}) go to ${remove.host_of === "current" ? "the project's current preview" : "its own preview"} again, not ${remove.target}.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (remove) doRemove(remove)
                setAsking(false)
              }}
            >
              Remove
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
