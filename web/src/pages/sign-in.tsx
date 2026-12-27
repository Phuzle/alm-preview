import { Logo } from "@/components/app/state"

/** Shown when the API says we're not signed in. */
export function SignInPage({ apiGone }: { apiGone?: string }) {
  const here = window.location.pathname + window.location.search
  const cmd = here === "/" ? "alm pv dashboard" : `alm pv dashboard '${here}'`
  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <div className="flex max-w-lg flex-col gap-4">
        <Logo className="size-10" />
        {apiGone ? (
          <>
            <h1 className="text-2xl font-semibold">The API doesn't answer</h1>
            <p className="text-sm text-muted-foreground">
              The dashboard needs alm-preview's service. Check it with <code className="rounded bg-muted px-1.5 py-0.5 font-mono">alm plugins ls</code>; its log
              is logs/api.log in the plugin's folder.
            </p>
            <p className="text-xs text-muted-foreground">{apiGone}</p>
          </>
        ) : (
          <>
            <h1 className="text-2xl font-semibold">Sign in from your terminal</h1>
            <p className="text-sm text-muted-foreground">
              This dashboard only opens for links it made. Run this, and open the link it prints (it opens by itself):
            </p>
            <pre className="rounded-lg border bg-card px-4 py-3 font-mono text-sm select-all">{cmd}</pre>
            <p className="text-xs text-muted-foreground">Each link works once, for two minutes, and signs in this browser for 30 days.</p>
          </>
        )}
      </div>
    </div>
  )
}
