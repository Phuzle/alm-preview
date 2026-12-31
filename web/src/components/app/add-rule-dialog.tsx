// Add a route rule from the Routing page (T-26): an address, one
// condition (header, cookie or path) and the preview those requests go to.
// The dialog says the rule in one sentence and shows the command it is
// the same as; alm's proxy takes it live, with no restart.

import { useMemo, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { ApiError, apiSend } from "@/lib/api"
import type { HostInfo, Row } from "@/lib/api-types"
import { queryClient } from "@/lib/query"
import { ruleBody, ruleCommand, ruleHosts, ruleProblem, ruleSentence, type RuleKind } from "@/lib/routing"

const fieldClass = "well h-9 w-full rounded-[9px] px-3 font-mono text-[13px] outline-none"

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1.5">
      <span className="text-xs text-muted-foreground">{label}</span>
      {children}
    </label>
  )
}

const placeholder: Record<RuleKind, string> = { header: "X-Preview: b", cookie: "preview=b", path: "/api" }

export function AddRuleDialog({
  hosts,
  previews,
  open,
  onOpenChange,
}: {
  hosts: HostInfo[] | null | undefined
  previews: Row[] | null | undefined
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const choices = useMemo(() => ruleHosts(hosts), [hosts])
  const [hostKey, setHostKey] = useState("")
  const [kind, setKind] = useState<RuleKind>("header")
  const [value, setValue] = useState("")
  const [to, setTo] = useState("")
  const [toService, setToService] = useState("")
  const [pending, setPending] = useState(false)

  const host = choices.find((h) => h.host === hostKey) ?? null
  // Requests can go to an up preview of the same project.
  const targets = (previews ?? []).filter((p) => host && p.project === host.project && !p.state.startsWith("down"))
  const services = Object.keys(targets.find((p) => p.id === to)?.urls ?? {}).sort()
  const form = { host, kind, value, to, toService }
  const problem = ruleProblem(form)

  const add = async () => {
    if (problem || pending) return
    setPending(true)
    try {
      await apiSend("POST", "/api/routes", ruleBody(form))
      toast.success(ruleSentence(form))
      onOpenChange(false)
      setValue("")
    } catch (e) {
      toast.error((e as ApiError).message)
    } finally {
      setPending(false)
      void queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
      void queryClient.invalidateQueries({ queryKey: ["/api/routes"] })
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>Add a rule</DialogTitle>
        <DialogDescription>Some requests to an address go to another preview. It applies at once, with no restart.</DialogDescription>
        {choices.length === 0 ? (
          <p className="m-0 text-sm text-muted-foreground">No preview has an address a rule can go on yet.</p>
        ) : (
          <div className="flex flex-col gap-3">
            <Field label="Address">
              <select
                className={fieldClass}
                value={hostKey}
                onChange={(e) => {
                  setHostKey(e.target.value)
                  setTo("")
                  setToService("")
                }}
              >
                <option value="">Pick an address…</option>
                {choices.map((h) => (
                  <option key={h.host} value={h.host}>
                    {h.host} {h.current ? "(the project's)" : `(${h.id})`}
                  </option>
                ))}
              </select>
            </Field>
            <div className="grid grid-cols-[120px_1fr] gap-3">
              <Field label="When">
                <select className={fieldClass} value={kind} onChange={(e) => setKind(e.target.value as RuleKind)}>
                  <option value="header">header</option>
                  <option value="cookie">cookie</option>
                  <option value="path">path</option>
                </select>
              </Field>
              <Field label={kind === "path" ? "Under" : "Is"}>
                <input className={fieldClass} value={value} onChange={(e) => setValue(e.target.value)} placeholder={placeholder[kind]} spellCheck={false} />
              </Field>
            </div>
            <div className="grid grid-cols-[1fr_140px] gap-3">
              <Field label="Goes to">
                <select
                  className={fieldClass}
                  value={to}
                  disabled={!host}
                  onChange={(e) => {
                    setTo(e.target.value)
                    setToService("")
                  }}
                >
                  <option value="">{host ? "Pick a preview…" : "Pick an address first"}</option>
                  {targets.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.id}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Service">
                <select className={fieldClass} value={toService} disabled={!to} onChange={(e) => setToService(e.target.value)}>
                  <option value="">its main one</option>
                  {services.map((s) => (
                    <option key={s} value={s}>
                      {s}
                    </option>
                  ))}
                </select>
              </Field>
            </div>
            {problem ? (
              <p className="m-0 text-sm text-muted-foreground">{problem}</p>
            ) : (
              <>
                <p className="m-0 text-sm">{ruleSentence(form)}</p>
                <p className="m-0 text-xs text-muted-foreground">
                  Same as <code className="font-mono text-[12px] text-foreground">{ruleCommand(form)}</code>
                </p>
              </>
            )}
          </div>
        )}
        <div className="flex justify-end gap-2">
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!!problem || pending} onClick={() => void add()}>
            Add rule
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
