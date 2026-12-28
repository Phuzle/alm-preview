// ⌘K: jump to any preview, service, address or action.

import { ArrowUpRight, Boxes, Globe, Search, Server, Share2, Zap } from "lucide-react"
import { Dialog as D } from "radix-ui"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { findItems, kindLabel, type JumpItem, type JumpKind } from "@/lib/jump"
import { cn } from "@/lib/utils"

const icons: Record<JumpKind, ReactNode> = {
  preview: <Boxes />,
  shared: <Share2 />,
  service: <Server />,
  address: <Globe />,
  action: <Zap />,
}

export function JumpDialog({
  open,
  onOpenChange,
  items,
  onPick,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  items: JumpItem[]
  onPick: (it: JumpItem) => void
}) {
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-50 bg-black/40 backdrop-blur-[2px] data-[state=open]:animate-in data-[state=open]:fade-in-0" />
        <D.Content
          aria-describedby={undefined}
          className="glass fixed top-[12vh] left-1/2 z-50 flex max-h-[70vh] w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 flex-col overflow-hidden bg-popover/95 outline-none data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-98"
        >
          <D.Title className="sr-only">Jump to</D.Title>
          <JumpBody
            items={items}
            onPick={(it) => {
              onOpenChange(false)
              onPick(it)
            }}
          />
        </D.Content>
      </D.Portal>
    </D.Root>
  )
}

/** The query and results: mounted while the dialog is open, so each opening starts empty. */
function JumpBody({ items, onPick }: { items: JumpItem[]; onPick: (it: JumpItem) => void }) {
  const [query, setQuery] = useState("")
  const [active, setActive] = useState(0)
  const found = useMemo(() => findItems(items, query), [items, query])
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => {
    list.current?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: "nearest" })
  }, [active])
  const pick = (it: JumpItem | undefined) => {
    if (it) onPick(it)
  }
  return (
    <>
      <label className="flex items-center gap-3 border-b px-4">
        <Search aria-hidden="true" className="size-4 text-muted-foreground" />
        <input
          autoFocus
          role="combobox"
          aria-expanded="true"
          aria-controls="jump-list"
          aria-activedescendant={found[active] ? `jump-${active}` : undefined}
          aria-label="Jump to"
          placeholder="Jump to a preview, service, address or action"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || (e.ctrlKey && e.key === "n")) {
              e.preventDefault()
              setActive((a) => Math.min(found.length - 1, a + 1))
            } else if (e.key === "ArrowUp" || (e.ctrlKey && e.key === "p")) {
              e.preventDefault()
              setActive((a) => Math.max(0, a - 1))
            } else if (e.key === "Enter") {
              e.preventDefault()
              pick(found[active])
            }
          }}
          className="h-13 min-w-0 grow bg-transparent text-[15px] outline-none placeholder:text-muted-foreground"
        />
      </label>
      <div ref={list} id="jump-list" role="listbox" aria-label="Results" className="overflow-y-auto p-2">
        {found.length === 0 && <p className="px-3 py-6 text-center text-sm text-muted-foreground">Nothing matches “{query}”</p>}
        {found.map((it, i) => (
          <div key={it.key}>
            {(i === 0 || found[i - 1].kind !== it.kind) && <div className="px-3 pt-2.5 pb-1 text-xs text-subtle">{kindLabel[it.kind]}</div>}
            <div
              id={`jump-${i}`}
              data-index={i}
              role="option"
              aria-selected={i === active}
              onMouseMove={() => setActive(i)}
              onClick={() => pick(it)}
              className={cn(
                "flex h-10 cursor-pointer items-center gap-3 rounded-[10px] px-3 text-sm [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-muted-foreground",
                i === active && "bg-foreground/7",
              )}
            >
              {icons[it.kind]}
              <span className={cn("min-w-0 truncate", it.kind === "address" && "font-mono text-[13px]")}>{it.label}</span>
              {it.hint && <span className="ml-auto min-w-0 shrink truncate pl-3 text-xs text-muted-foreground">{it.hint}</span>}
              {it.href && <ArrowUpRight aria-hidden="true" className={cn(!it.hint && "ml-auto")} />}
            </div>
          </div>
        ))}
      </div>
    </>
  )
}
