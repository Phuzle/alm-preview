import { LoaderCircle, RotateCw } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import { IconButton } from "@/components/app/parts"
import { rerunAll } from "@/lib/rerun"

/** Runs failed hook runs of owner again: the same hook, for the same
 * consumer and service (T-28). "icon" sits in a table row, "small" is a
 * button with words. */
export function RerunHook({
  owner,
  runs,
  what,
  look = "small",
  disabledWhy,
  text = "Run again",
}: {
  owner: string
  runs: string[]
  what: string
  look?: "icon" | "small"
  disabledWhy?: string
  /** The small button's words. */
  text?: string
}) {
  const [busy, setBusy] = useState<string | null>(null)
  const why = disabledWhy || (runs.length === 0 ? "No failed run of it is kept" : undefined)
  const go = async () => {
    setBusy("Running…")
    const r = await rerunAll(owner, runs, setBusy)
    setBusy(null)
    if (r.ok) toast.success(r.message || `${what} ran again and worked`)
    else toast.error(r.message.split("\n")[0])
  }
  const label = `Run ${what} again`
  if (look === "icon")
    return (
      <IconButton label={busy ? `Running ${what}` : label} disabledWhy={why} disabled={busy !== null} onClick={() => void go()}>
        {busy ? <LoaderCircle className="animate-spin" /> : <RotateCw />}
      </IconButton>
    )
  return (
    <button
      type="button"
      className="btn h-8 gap-1.5 px-3 text-[13px]"
      title={why ?? label}
      aria-label={label}
      disabled={busy !== null || !!why}
      onClick={() => void go()}
    >
      {busy ? <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" /> : <RotateCw aria-hidden="true" className="size-3.5" />}
      {busy ? "Running…" : text}
    </button>
  )
}
