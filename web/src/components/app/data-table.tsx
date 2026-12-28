// Tables (docs/ui-conventions.md, "Tables"): 64 px rows (56 px in secondary
// tables), the whole row opens its object's page and the name is a real
// link, so middle-click and the keyboard work. Rows take part in J/K
// navigation (useListNav): data-nav-row marks a row, data-nav-link its
// link, data-open its address for O.

import type { ComponentProps, MouseEvent, ReactNode } from "react"
import { useRouter } from "@/lib/router-context"
import { cn } from "@/lib/utils"
import { Link } from "./router"

export function DataTable({
  children,
  minWidth = 760,
  size = "md",
  label,
  className,
}: {
  children: ReactNode
  minWidth?: number
  size?: "md" | "sm"
  label?: string
  className?: string
}) {
  return (
    <div className={cn("glass overflow-x-auto", className)}>
      <table aria-label={label} data-size={size} className="dt" style={{ minWidth }}>
        {children}
      </table>
    </div>
  )
}

export function Th({ children, width, align, className }: { children?: ReactNode; width?: string; align?: "right"; className?: string }) {
  return (
    <th scope="col" style={width ? { width } : undefined} className={cn(align === "right" && "text-right", className)}>
      {children ?? <span className="sr-only">Actions</span>}
    </th>
  )
}

/** Clicks on these inside a row do their own thing. */
const interactive = "a, button, input, select, textarea, label, [role=menuitem], [data-no-row]"

/** A row that opens `to` when clicked anywhere but its own controls. */
export function Tr({ to, open, children, className, ...rest }: { to?: string; open?: string } & ComponentProps<"tr">) {
  const { navigate } = useRouter()
  const onClick = (e: MouseEvent<HTMLTableRowElement>) => {
    rest.onClick?.(e)
    if (!to || e.defaultPrevented || e.button !== 0) return
    if ((e.target as HTMLElement).closest(interactive)) return
    if (window.getSelection()?.toString()) return // selecting text, not opening
    if (e.metaKey || e.ctrlKey) {
      window.open(to, "_blank")
      return
    }
    navigate(to)
  }
  return (
    <tr {...rest} data-nav-row={to ? "" : undefined} data-open={open} onClick={onClick} className={cn(to && "cursor-pointer", className)}>
      {children}
    </tr>
  )
}

/** The row's first cell: its name, as a link when the row has a page. */
export function RowHead({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <th scope="row" className={cn("text-left font-normal", className)}>
      {children}
    </th>
  )
}

/** The object's name, linking to its page. */
export function RowLink({ to, children, className }: { to: string; children: ReactNode; className?: string }) {
  return (
    <Link to={to} data-nav-link="" className={cn("text-[15px] font-medium text-foreground no-underline hover:underline focus-visible:outline-none", className)}>
      {children}
    </Link>
  )
}

/** A trouble line under a row's name ("api exited 1 · 3 min ago"). */
export function RowTrouble({ children }: { children: ReactNode }) {
  return <div className="mt-0.5 truncate font-mono text-xs text-red-700 dark:text-red-300">{children}</div>
}

export function Td({
  children,
  align,
  mono,
  muted,
  className,
}: {
  children?: ReactNode
  align?: "right"
  mono?: boolean
  muted?: boolean
  className?: string
}) {
  return (
    <td className={cn(align === "right" && "text-right whitespace-nowrap", mono && "font-mono text-[12.5px]", muted && "text-muted-foreground", className)}>
      {children}
    </td>
  )
}
