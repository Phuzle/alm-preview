import { lazy, Suspense, useEffect } from "react"
import { LiveProvider } from "@/components/app/live-provider"
import { Shell } from "@/components/app/shell"
import { ThemeProvider } from "@/components/app/theme-provider"
import { Skeleton } from "@/components/ui/skeleton"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import type { SessionInfo } from "@/lib/api-types"
import { queryClient, signedOut, useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { match } from "@/lib/routes"
import { SignInPage } from "@/pages/sign-in"

const PreviewsPage = lazy(() => import("@/pages/previews"))
const PreviewPage = lazy(() => import("@/pages/preview"))
const RemovePage = lazy(() => import("@/pages/remove"))
const SharedPage = lazy(() => import("@/pages/shared"))
const SharedServicePage = lazy(() => import("@/pages/shared-service"))
const RoutingPage = lazy(() => import("@/pages/routing"))
const ActivityPage = lazy(() => import("@/pages/activity"))
const DataPage = lazy(() => import("@/pages/data"))
const StorePage = lazy(() => import("@/pages/store"))
const DoctorPage = lazy(() => import("@/pages/doctor"))
const OverviewPage = lazy(() => import("@/pages/overview"))
const SettingsPage = lazy(() => import("@/pages/settings"))
// The shared parts with sample data, for whoever builds a page (dev only).
const PartsPage = import.meta.env.DEV ? lazy(() => import("@/pages/parts")) : null
// T-15 mockup: the extension popup at its real size, outside the frame.
const PopupMockup = lazy(() => import("@/pages/popup-mockup"))
const NotFoundPage = lazy(() => import("@/pages/placeholders").then((m) => ({ default: m.NotFoundPage })))

const titles: Record<string, string> = {
  previews: "Previews",
  overview: "Overview",
  shared: "Shared",
  routing: "Routing",
  data: "Data",
  doctor: "Doctor",
  activity: "Activity",
  settings: "Settings",
  notfound: "Not found",
}

function Page() {
  const { pathname } = useRouter()
  const route = match(pathname)
  const parts = PartsPage && pathname === "/__parts"
  useEffect(() => {
    document.title =
      (route.page === "preview"
        ? `${route.project}/${route.slug}${route.tab === "services" ? "" : ` · ${route.tab}`}`
        : route.page === "remove"
          ? `Remove ${route.project}/${route.slug}`
          : route.page === "sharedService"
            ? `${route.service} · ${route.provider}`
            : route.page === "store"
              ? `${route.id.startsWith("volume:") ? route.id.slice(7) : route.id.split(":").slice(3).join(":")} · Data`
              : parts
                ? "Parts"
                : titles[route.page]) + " · alm-preview"
  }, [route, parts])
  if (parts) return <PartsPage />
  switch (route.page) {
    case "previews":
      return <PreviewsPage />
    case "preview":
      return <PreviewPage project={route.project} slug={route.slug} tab={route.tab} />
    case "remove":
      return <RemovePage project={route.project} slug={route.slug} />
    case "overview":
      return <OverviewPage />
    case "shared":
      return <SharedPage />
    case "sharedService":
      return <SharedServicePage provider={route.provider} service={route.service} />
    case "routing":
      return <RoutingPage />
    case "activity":
      return <ActivityPage />
    case "data":
      return <DataPage />
    case "store":
      return <StorePage id={route.id} />
    case "doctor":
      return <DoctorPage />
    case "settings":
      return <SettingsPage />
    default:
      return <NotFoundPage />
  }
}

export default function App() {
  const session = useApi<SessionInfo>("/api/session")
  useEffect(() => {
    // Any 401 while signed in: ask /api/session again, which then fails
    // too and shows the sign-in page. Once signed out, nothing more.
    signedOut.handler = () => {
      if (queryClient.getQueryData(["/api/session"])) queryClient.resetQueries({ queryKey: ["/api/session"] })
    }
  }, [])
  const signedIn = !!session.data?.signed_in
  const { pathname } = useRouter()
  let body
  if (session.isPending) body = null
  else if (session.isError && session.error.status === 401) body = <SignInPage />
  else if (session.isError && !session.data) body = <SignInPage apiGone={session.error.message} />
  else if (pathname === "/__popup")
    body = (
      <Suspense fallback={null}>
        <PopupMockup />
      </Suspense>
    )
  else
    body = (
      <Shell>
        <Suspense fallback={<Skeleton className="h-40 rounded-xl" />}>
          <Page />
        </Suspense>
      </Shell>
    )
  return (
    <ThemeProvider enabled={signedIn}>
      <LiveProvider enabled={signedIn}>
        <TooltipProvider>
          {body}
          <Toaster position="bottom-right" />
        </TooltipProvider>
      </LiveProvider>
    </ThemeProvider>
  )
}
