import { useMutation } from "@tanstack/react-query"
import { Monitor, Moon, Sun } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { PageHeader, Panel } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { ApiError, apiSend } from "@/lib/api"
import type { Autosleep, PairCode, PairedBrowser, PairingInfo, Settings } from "@/lib/api-types"
import { ago, duration } from "@/lib/activity"
import { queryClient, useApi } from "@/lib/query"
import { choicesWith, ownSleep } from "@/lib/settings"
import { useTheme, type Theme } from "@/lib/theme-context"
import { useNow } from "@/lib/use-now"
import { cn, selectClass } from "@/lib/utils"

/** A settings group: a title and one muted line over a panel of rows. */
function Group({ title, line, actions, children }: { title: string; line: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby={`g-${title}`} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end gap-3 px-1">
        <div className="min-w-0 flex-1">
          <h2 id={`g-${title}`} className="m-0 text-[15px] font-medium">
            {title}
          </h2>
          <p className="m-0 mt-0.5 text-[13px] text-muted-foreground">{line}</p>
        </div>
        {actions}
      </div>
      <Panel className="flex flex-col divide-y divide-border/70">{children}</Panel>
    </section>
  )
}

/** One setting: its label on the left, its control on the right (under it on a phone). */
function Row({ label, id, children, hint }: { label: ReactNode; id?: string; children?: ReactNode; hint?: ReactNode }) {
  return (
    <div className="flex min-h-14 flex-col gap-2.5 px-5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
      <div className="min-w-0">
        <div id={id} className="text-sm font-medium">
          {label}
        </div>
        {hint && <div className="mt-0.5 truncate text-xs text-muted-foreground">{hint}</div>}
      </div>
      {children && <div className="flex shrink-0 items-center gap-2">{children}</div>}
    </div>
  )
}

function ThemeChoice() {
  const { theme, setTheme } = useTheme()
  const opts: [Theme, string, ReactNode][] = [
    ["light", "Light", <Sun key="l" />],
    ["dark", "Dark", <Moon key="d" />],
    ["system", "System", <Monitor key="s" />],
  ]
  return (
    <div role="radiogroup" aria-labelledby="set-theme" className="flex gap-1 rounded-[10px] bg-muted p-1">
      {opts.map(([t, label, icon]) => (
        <button
          key={t}
          type="button"
          role="radio"
          aria-checked={theme === t}
          onClick={() => setTheme(t)}
          className={cn(
            "flex h-9 items-center gap-2 rounded-[7px] px-3.5 text-[13px] font-medium text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none [&>svg]:size-[15px]",
            theme === t && "bg-background text-foreground shadow-sm dark:bg-accent",
          )}
        >
          {icon}
          {label}
        </button>
      ))}
    </div>
  )
}

/** Changes settings; the answer is the new settings. */
function useSaveSettings() {
  return useMutation<Settings, ApiError, Partial<Settings>>({
    mutationFn: (s) => apiSend<Settings>("PUT", "/api/settings", s),
    onMutate: (s) => {
      const old = queryClient.getQueryData<Settings>(["/api/settings"])
      if (old) queryClient.setQueryData(["/api/settings"], { ...old, ...s })
    },
    onSuccess: (s) => queryClient.setQueryData(["/api/settings"], s),
    onError: (e) => {
      toast.error(`Couldn't save: ${e.message}`)
      queryClient.invalidateQueries({ queryKey: ["/api/settings"] })
    },
  })
}

function Toggle({ label, checked, onChange, disabled }: { label: string; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return (
    <label className="flex items-center gap-2.5 text-[13px] font-medium">
      <span className="w-6 text-right text-muted-foreground">{checked ? "On" : "Off"}</span>
      <Switch aria-label={label} checked={checked} onCheckedChange={onChange} disabled={disabled} />
    </label>
  )
}

function browserKind(b: PairedBrowser): string {
  if (b.store) return "Chrome Web Store build"
  if (b.origin.startsWith("chrome-extension://")) return "unpacked or other build"
  return b.origin
}

function PairDialog({ open, onOpenChange, before }: { open: boolean; onOpenChange: (o: boolean) => void; before: number }) {
  const [code, setCode] = useState<PairCode | null>(null)
  const [error, setError] = useState<string | null>(null)
  const pairing = useApi<PairingInfo>("/api/pairing")
  const now = useNow(open && !!code)
  const count = pairing.data?.browsers?.length ?? 0
  const paired = open && code !== null && count > before
  useEffect(() => {
    if (!open) return
    let gone = false
    apiSend<PairCode>("POST", "/api/pairing/code").then(
      (c) => !gone && (setCode(c), setError(null)),
      (e: ApiError) => !gone && setError(e.message),
    )
    return () => {
      gone = true
      setCode(null)
      setError(null)
    }
  }, [open])
  const left = code ? Date.parse(code.expires) - now : 0
  const newest = paired ? pairing.data?.browsers?.at(-1) : undefined
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>Pair another browser</DialogTitle>
        <DialogDescription>Open the alm-preview extension's popup in that browser and type this code. It works once, for five minutes.</DialogDescription>
        {error ? (
          <p role="alert" className="text-sm text-red-700 dark:text-red-300">
            Couldn't make a code: {error}
          </p>
        ) : !code ? (
          <Skeleton className="h-16 rounded-lg" />
        ) : paired ? (
          <p
            role="status"
            className="rounded-lg border border-green-300 bg-green-50 px-4 py-3 text-sm text-green-800 dark:border-green-900 dark:bg-green-950/40 dark:text-green-200"
          >
            Paired{newest ? `: ${newest.name}` : ""}. You can close this.
          </p>
        ) : left <= 0 ? (
          <p className="text-sm text-muted-foreground">This code has expired. Close and open again for a new one.</p>
        ) : (
          <div className="flex flex-col items-center gap-2 rounded-lg border bg-muted/40 py-4">
            <output aria-label="Pairing code" className="font-mono text-3xl font-semibold tracking-[0.2em] select-all">
              {code.code}
            </output>
            <span className="text-xs text-muted-foreground tabular-nums">Expires in {duration(left)}</span>
          </div>
        )}
        <p className="text-xs text-muted-foreground">
          In a terminal, <code className="font-mono">alm pv pair</code> makes a code too.
        </p>
      </DialogContent>
    </Dialog>
  )
}

function PairedBrowsers() {
  const pairing = useApi<PairingInfo>("/api/pairing")
  const [open, setOpen] = useState(false)
  const [before, setBefore] = useState(0)
  const now = useNow(false)
  const browsers = pairing.data?.browsers ?? []
  const remove = useMutation<unknown, ApiError, PairedBrowser>({
    mutationFn: (b) => apiSend("DELETE", `/api/pairing/${encodeURIComponent(b.id)}`),
    onSuccess: (_, b) => {
      toast.success(`Unpaired ${b.name}`)
      queryClient.invalidateQueries({ queryKey: ["/api/pairing"] })
    },
    onError: (e) => toast.error(e.message),
  })
  return (
    <Group
      title="Browsers"
      line="Paired extensions can switch backends and run actions."
      actions={
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            setBefore(browsers.length)
            setOpen(true)
          }}
        >
          Pair another
        </Button>
      }
    >
      {pairing.isPending ? (
        <div className="p-4">
          <Skeleton className="h-10 rounded-lg" />
        </div>
      ) : pairing.isError ? (
        <p role="alert" className="m-0 px-5 py-4 text-sm text-red-700 dark:text-red-300">
          Paired browsers aren't known: {pairing.error.message}
        </p>
      ) : browsers.length === 0 ? (
        <p className="m-0 px-5 py-4 text-sm text-muted-foreground">No browser is paired yet.</p>
      ) : (
        browsers.map((b) => (
          <Row
            key={b.id}
            label={b.name}
            hint={
              <>
                <span className="font-mono">{b.id}</span> · {browserKind(b)} · {b.last_used ? `used ${ago(b.last_used, now)}` : `paired ${ago(b.created, now)}`}
              </>
            }
          >
            <Button variant="ghost" size="sm" disabled={remove.isPending} onClick={() => remove.mutate(b)} aria-label={`Unpair ${b.name} (${b.id})`}>
              Unpair
            </Button>
          </Row>
        ))
      )}
      <PairDialog open={open} onOpenChange={setOpen} before={before} />
    </Group>
  )
}

export default function SettingsPage() {
  const settings = useApi<Settings>("/api/settings")
  const save = useSaveSettings()
  const s = settings.data
  const auto = useApi<Autosleep>("/api/autosleep")
  const own = auto.data ? ownSleep(auto.data) : []
  const failed = settings.isError ? (
    <p role="alert" className="m-0 px-5 py-4 text-sm text-red-700 dark:text-red-300">
      Settings aren't known: {settings.error.message}
    </p>
  ) : (
    <div className="p-4">
      <Skeleton className="h-10 rounded-lg" />
    </div>
  )
  return (
    <div className="flex w-full max-w-3xl flex-col gap-9">
      <PageHeader title="Settings" />
      <Group title="Appearance" line="Here and in the extension's popup.">
        <Row label="Theme" id="set-theme">
          <ThemeChoice />
        </Row>
      </Group>
      <Group title="Previews" line="Defaults for every project.">
        {!s ? (
          failed
        ) : (
          <>
            <Row
              label="Autosleep"
              id="set-sleep"
              hint={
                own.length ? (
                  <>
                    Own value:{" "}
                    {own.map((o, i) => (
                      <span key={o.project}>
                        {i > 0 && ", "}
                        <Link to={`/?q=${encodeURIComponent(o.project)}`} className="link">
                          {o.project}
                        </Link>{" "}
                        ({o.label})
                      </span>
                    ))}
                  </>
                ) : (
                  "A project can have its own, on a preview's Settings tab."
                )
              }
            >
              <select aria-labelledby="set-sleep" value={s.sleep_after} onChange={(e) => save.mutate({ sleep_after: e.target.value })} className={selectClass}>
                {choicesWith(s.sleep_after).map((c) => (
                  <option key={c.value} value={c.value}>
                    {c.label}
                  </option>
                ))}
              </select>
            </Row>
            <Row label="Banner on preview pages" hint="Names the preview and its backend; the extension shows it.">
              <Toggle label="Banner on preview pages" checked={s.banner} onChange={(v) => save.mutate({ banner: v })} />
            </Row>
          </>
        )}
      </Group>
      <Group title="Keyboard" line="Single keys: / to search, N for a new preview, ? for the list.">
        {!s ? (
          failed
        ) : (
          <Row label="Keyboard shortcuts">
            <Toggle label="Keyboard shortcuts" checked={s.shortcuts} onChange={(v) => save.mutate({ shortcuts: v })} />
          </Row>
        )}
      </Group>
      <PairedBrowsers />
    </div>
  )
}
