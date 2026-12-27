import { useMutation } from "@tanstack/react-query"
import { ChevronRight, Monitor, Moon, Sun } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link } from "@/components/app/router"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { ApiError, apiSend } from "@/lib/api"
import type { PairCode, PairedBrowser, PairingInfo, Settings } from "@/lib/api-types"
import { ago, duration } from "@/lib/activity"
import { queryClient, useApi } from "@/lib/query"
import { choicesWith } from "@/lib/settings"
import { useTheme, type Theme } from "@/lib/theme-context"
import { useNow } from "@/lib/use-now"
import { cn } from "@/lib/utils"

function Row({ title, text, children, id }: { title: string; text: ReactNode; children?: ReactNode; id?: string }) {
  return (
    <div className="flex flex-wrap items-center gap-4 border-t px-5 py-4 first:border-t-0">
      <div className="flex min-w-60 flex-[1_1_240px] flex-col gap-1">
        <h2 id={id} className="text-[15px] font-semibold">
          {title}
        </h2>
        <div className="text-[13px] text-muted-foreground">{text}</div>
      </div>
      {children}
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
    <div className="flex flex-col gap-3 border-t px-5 py-4">
      <div className="flex flex-wrap items-center gap-4">
        <div className="flex min-w-60 flex-[1_1_240px] flex-col gap-1">
          <h2 className="text-[15px] font-semibold">Paired browsers</h2>
          <p className="text-[13px] text-muted-foreground">Each can switch backends and run actions. Unpairing one stops it at once.</p>
        </div>
        <Button
          variant="outline"
          onClick={() => {
            setBefore(browsers.length)
            setOpen(true)
          }}
        >
          Pair another
        </Button>
      </div>
      {pairing.isPending ? (
        <Skeleton className="h-12 rounded-lg" />
      ) : pairing.isError ? (
        <p className="text-sm text-red-700 dark:text-red-300">Paired browsers aren't known: {pairing.error.message}</p>
      ) : browsers.length === 0 ? (
        <p className="text-sm text-muted-foreground">No browser is paired yet.</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-lg border">
          {browsers.map((b) => (
            <li key={b.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5 text-sm">
              <span className="font-medium">{b.name}</span>
              <span className="font-mono text-xs text-muted-foreground">{b.id}</span>
              <span className="text-xs text-muted-foreground">{browserKind(b)}</span>
              <span className="grow" />
              <span className="text-xs text-muted-foreground">{b.last_used ? `used ${ago(b.last_used, now)}` : `paired ${ago(b.created, now)}`}</span>
              <Button variant="ghost" size="sm" disabled={remove.isPending} onClick={() => remove.mutate(b)} aria-label={`Unpair ${b.name} (${b.id})`}>
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
      <PairDialog open={open} onOpenChange={setOpen} before={before} />
    </div>
  )
}

export default function SettingsPage() {
  const settings = useApi<Settings>("/api/settings")
  const save = useSaveSettings()
  const s = settings.data
  return (
    <div className="flex w-full max-w-3xl flex-col gap-6">
      <h1 className="text-[26px] font-bold tracking-tight">Settings</h1>
      <section className="rounded-[14px] border bg-card">
        <Row id="set-theme" title="Theme" text="System follows your computer's setting. Applies here and in the extension popup.">
          <ThemeChoice />
        </Row>
        {!s ? (
          <div className="border-t p-5">
            {settings.isError ? (
              <p className="text-sm text-red-700 dark:text-red-300">Settings aren't known: {settings.error.message}</p>
            ) : (
              <Skeleton className="h-40 rounded-lg" />
            )}
          </div>
        ) : (
          <>
            <Row title="Banner on preview pages" text="A thin bar naming the preview and its backend. The extension shows it.">
              <Toggle label="Banner on preview pages" checked={s.banner} onChange={(v) => save.mutate({ banner: v })} />
            </Row>
            <Row
              title="Autosleep"
              text={
                <>
                  Default for every project; a project can override it with <code className="font-mono">alm pv autosleep --project</code>.
                </>
              }
            >
              <select
                aria-label="Autosleep"
                value={s.sleep_after}
                onChange={(e) => save.mutate({ sleep_after: e.target.value })}
                className="h-9 rounded-lg border bg-background px-2.5 text-[13px] font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
              >
                {choicesWith(s.sleep_after).map((c) => (
                  <option key={c.value} value={c.value}>
                    {c.label}
                  </option>
                ))}
              </select>
            </Row>
            <Row title="Keyboard shortcuts" text="Single keys: / to search, N for a new preview, ? for the list. Turn off if they get in the way.">
              <Toggle label="Keyboard shortcuts" checked={s.shortcuts} onChange={(v) => save.mutate({ shortcuts: v })} />
            </Row>
          </>
        )}
        <PairedBrowsers />
        <Row title="Shared services" text="Keycloak and others used by several previews.">
          <Button variant="outline" asChild>
            <Link to="/shared" className="no-underline">
              Manage <ChevronRight aria-hidden="true" />
            </Link>
          </Button>
        </Row>
      </section>
    </div>
  )
}
