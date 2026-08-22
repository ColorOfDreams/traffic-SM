import { lazy, StrictMode, Suspense, useEffect } from "react"
import { createRoot } from "react-dom/client"
import "maplibre-gl/dist/maplibre-gl.css"

import "@/index.css"

const App = lazy(() => import("@/app").then((module) => ({ default: module.App })))
const MatchingPage = lazy(() => import("@/app").then((module) => ({ default: module.MatchingPage })))
const ManagerPage = lazy(() => import("@/components/manager-page").then((module) => ({ default: module.ManagerPage })))
const CongestionPage = lazy(() => import("@/components/congestion-page").then((module) => ({ default: module.CongestionPage })))
const E2ETestPage = lazy(() => import("@/components/e2e-test-page").then((module) => ({ default: module.E2ETestPage })))
const TrafficTestPage = lazy(() => import("@/components/e2e-test-page").then((module) => ({ default: module.TrafficTestPage })))
const TrafficPerformancePage = lazy(() => import("@/components/traffic-performance-page").then((module) => ({ default: module.TrafficPerformancePage })))

const pathname = window.location.pathname.replace(/\/+$/, "") || "/"

function GrafanaDashboardRedirect() {
  const grafanaURL = `${window.location.protocol}//${window.location.hostname}:3000/d/traffic-pipeline/traffic-pipeline?orgId=1&refresh=5s`

  useEffect(() => {
    window.location.replace(grafanaURL)
  }, [grafanaURL])

  return (
    <main className="grid h-dvh place-items-center bg-background px-6 text-center text-sm text-muted-foreground">
      <p>
        Đang mở Grafana… <a className="text-primary underline" href={grafanaURL}>Mở thủ công</a>
      </p>
    </main>
  )
}

function currentPage() {
  switch (pathname) {
    case "/manager":
      return <ManagerPage />
    case "/matching":
      return <MatchingPage />
    case "/congestion":
      return <CongestionPage />
    case "/dashboard":
      return <GrafanaDashboardRedirect />
    case "/test":
      return <E2ETestPage />
    case "/traffic-test":
      return <TrafficTestPage />
    case "/performance":
      return <TrafficPerformancePage />
    default:
      return <App />
  }
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Suspense fallback={<div className="grid h-dvh place-items-center bg-background text-sm text-muted-foreground">Đang tải giao diện…</div>}>
      {currentPage()}
    </Suspense>
  </StrictMode>,
)
