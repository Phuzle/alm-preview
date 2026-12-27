import { Copy } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { Kbd } from "@/components/ui/kbd"
import { shortcuts } from "@/lib/shortcuts"
import { Link } from "./router"

export function ShortcutsDialog({ open, onOpenChange, enabled }: { open: boolean; onOpenChange: (o: boolean) => void; enabled: boolean }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>Keyboard shortcuts</DialogTitle>
        <DialogDescription>
          {enabled ? "Single keys work when you aren't typing in a box." : "Single-key shortcuts are off."}{" "}
          <Link to="/settings" onClick={() => onOpenChange(false)} className="text-indigo-700 underline-offset-2 hover:underline dark:text-indigo-300">
            Change in Settings
          </Link>
        </DialogDescription>
        <dl className="flex flex-col divide-y rounded-lg border text-sm">
          {shortcuts.map((s) => (
            <div key={s.what} className="flex items-center gap-3 px-3 py-2">
              <dt className="flex w-16 shrink-0 gap-1">
                {s.keys.map((k) => (
                  <Kbd key={k}>{k}</Kbd>
                ))}
              </dt>
              <dd className="grow">{s.what}</dd>
              {s.where && <dd className="text-xs text-muted-foreground">{s.where}</dd>}
            </div>
          ))}
        </dl>
      </DialogContent>
    </Dialog>
  )
}

function Command({ text }: { text: string }) {
  return (
    <div className="flex items-center gap-2 rounded-lg border bg-muted/50 py-1 pr-1 pl-3">
      <code className="grow font-mono text-[13px]">{text}</code>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`Copy ${text}`}
        onClick={() =>
          navigator.clipboard.writeText(text).then(
            () => toast.success("Copied"),
            () => toast.error("Couldn't copy"),
          )
        }
      >
        <Copy />
      </Button>
    </div>
  )
}

export function NewPreviewDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>New preview</DialogTitle>
        <DialogDescription>
          A preview runs one git worktree. In a worktree of a repository with <code className="font-mono">.alm/preview.yml</code>, run:
        </DialogDescription>
        <Command text="alm pv up" />
        <p className="text-sm text-muted-foreground">It shows up here as soon as it starts. To start with a copy of another preview's data:</p>
        <Command text="alm pv up --data-from shop/main" />
      </DialogContent>
    </Dialog>
  )
}
