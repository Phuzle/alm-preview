import { useState } from "react"
import { Copy } from "lucide-react"
import { ApiError, apiSend } from "@/lib/api"
import { Button } from "@/components/ui/button"
import { formatCode } from "./logic"

/** Pairing: the code comes from `alm pv pair` (or the dashboard) and is typed here. */
export function Pair({ onPaired, notice }: { onPaired: (token: string, id: string) => void; notice?: string }) {
  const [code, setCode] = useState("")
  const [error, setError] = useState(notice ?? "")
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)

  const go = async () => {
    if (code.replace("-", "").length < 8 || busy) return
    setBusy(true)
    setError("")
    try {
      const r = await apiSend<{ id: string; token: string }>("POST", "/api/pair", { code, name: "Chrome" })
      onPaired(r.token, r.id)
    } catch (e) {
      setError(
        e instanceof ApiError && e.status === 0
          ? "The service doesn't answer at preview.localhost. Is alm-preview installed (alm plugins ls)?"
          : (e as Error).message,
      )
      setBusy(false)
    }
  }

  return (
    <main className="flex grow flex-col gap-5 px-5 py-6">
      <div className="flex flex-col gap-1.5">
        <h1 className="text-xl font-bold tracking-tight">Pair this browser</h1>
        <p className="text-[13px] leading-normal text-muted-foreground">One time. The extension then talks only to alm-preview on this computer.</p>
      </div>
      <div className="flex flex-col gap-2">
        <div className="text-xs font-semibold text-muted-foreground">1 · In a terminal, run</div>
        <div className="flex items-center rounded-[10px] bg-zinc-900 py-1 pr-1 pl-3.5 dark:bg-zinc-800">
          <code className="grow font-mono text-sm text-zinc-50">alm pv pair</code>
          <Button
            size="sm"
            variant="ghost"
            className="text-zinc-200 hover:bg-zinc-700 hover:text-zinc-50"
            onClick={() => navigator.clipboard.writeText("alm pv pair").then(() => setCopied(true))}
          >
            <Copy aria-hidden="true" />
            {copied ? "Copied" : "Copy"}
          </Button>
        </div>
        <div className="text-xs text-muted-foreground">or open the dashboard's Settings, under Paired browsers.</div>
      </div>
      <form
        className="flex flex-col gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          go()
        }}
      >
        <label htmlFor="code" className="text-xs font-semibold text-muted-foreground">
          2 · Type the code it shows
        </label>
        <input
          id="code"
          autoFocus
          autoComplete="off"
          spellCheck={false}
          placeholder="XXXX-XXXX"
          value={code}
          onChange={(e) => setCode(formatCode(e.target.value))}
          className="h-[52px] rounded-[10px] border-2 border-input bg-background px-3.5 font-mono text-[22px] tracking-[0.18em] uppercase outline-none placeholder:text-muted-foreground/50 focus:border-brand focus:ring-4 focus:ring-indigo-500/20"
        />
        <div className="text-xs text-muted-foreground">Works once, for five minutes. Capitals and the dash are added for you.</div>
        {error && (
          <div role="alert" className="text-xs text-red-700 dark:text-red-300">
            {error}
          </div>
        )}
        <Button
          type="submit"
          size="lg"
          className="mt-2 h-11 bg-indigo-600 text-sm font-semibold text-white hover:bg-indigo-700"
          disabled={busy || code.length < 9}
        >
          {busy ? "Pairing…" : "Pair"}
        </Button>
      </form>
    </main>
  )
}
