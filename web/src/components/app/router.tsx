import { useCallback, useEffect, useMemo, useState, type AnchorHTMLAttributes, type ReactNode } from "react"
import { RouterContext, useRouter, type RouterValue } from "@/lib/router-context"

function current() {
  return { pathname: window.location.pathname, search: window.location.search }
}

export function RouterProvider({ children }: { children: ReactNode }) {
  const [loc, setLoc] = useState(current)
  useEffect(() => {
    const on = () => setLoc(current())
    window.addEventListener("popstate", on)
    return () => window.removeEventListener("popstate", on)
  }, [])
  const navigate = useCallback((to: string, opts?: { replace?: boolean }) => {
    const before = window.location.pathname
    if (opts?.replace) window.history.replaceState(null, "", to)
    else window.history.pushState(null, "", to)
    setLoc(current())
    if (window.location.pathname !== before) window.scrollTo(0, 0)
  }, [])
  const value = useMemo<RouterValue>(() => {
    const search = new URLSearchParams(loc.search)
    return {
      pathname: loc.pathname,
      search,
      navigate,
      setParams: (p, opts) => {
        const next = new URLSearchParams(window.location.search)
        for (const [k, v] of Object.entries(p)) {
          if (v === null || v === "") next.delete(k)
          else next.set(k, v)
        }
        const qs = next.toString()
        navigate(window.location.pathname + (qs ? `?${qs}` : ""), { replace: opts?.replace ?? true })
      },
    }
  }, [loc, navigate])
  return <RouterContext.Provider value={value}>{children}</RouterContext.Provider>
}

/** A link that changes page without a reload (and opens new tabs as usual). */
export function Link({ to, children, ...rest }: { to: string; children: ReactNode } & AnchorHTMLAttributes<HTMLAnchorElement>) {
  const { navigate } = useRouter()
  return (
    <a
      href={to}
      {...rest}
      onClick={(e) => {
        rest.onClick?.(e)
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        navigate(to)
      }}
    >
      {children}
    </a>
  )
}
