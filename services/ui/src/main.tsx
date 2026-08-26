import { lazy, StrictMode, Suspense, useEffect } from "react"
import { createRoot } from "react-dom/client"
import "maplibre-gl/dist/maplibre-gl.css"

import "@/index.css"

const App = lazy(() => import("@/app").then((module) => ({ default: module.App })))
const ManagerPage = lazy(() => import("@/components/manager-page").then((module) => ({ default: module.ManagerPage })))
const CongestionPage = lazy(() => import("@/components/congestion-page").then((module) => ({ default: module.CongestionPage })))
const E2ETestPage = lazy(() => import("@/components/e2e-test-page").then((module) => ({ default: module.E2ETestPage })))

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
    case "/":
      return <App />
    case "/manager":
      return <ManagerPage />
    case "/congestion":
      return <CongestionPage />
    case "/dashboard":
      return <GrafanaDashboardRedirect />
    case "/test":
      return <E2ETestPage />
    case "/simulator":
      return <ManagerPage initialTool="simulator" />
    case "/matching":
    case "/traffic-test":
    case "/performance":
      return <NotFoundPage />
    default:
      return <App />
  }
}

function NotFoundPage() {
  return (
    <main className="grid h-dvh place-items-center bg-background px-6 text-center">
      <div>
        <p className="text-sm font-semibold text-primary">404</p>
        <h1 className="mt-2 text-2xl font-bold text-foreground">Trang này không còn tồn tại</h1>
        <p className="mt-2 text-sm text-muted-foreground">Đường dẫn cũ đã được gỡ khỏi Traffic System.</p>
        <a href="/manager" className="mt-5 inline-flex rounded-xl bg-primary px-4 py-2.5 text-sm font-semibold text-primary-foreground">Về Test Manager</a>
      </div>
    </main>
  )
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Suspense fallback={<div className="grid h-dvh place-items-center bg-background text-sm text-muted-foreground">Đang tải giao diện…</div>}>
      {currentPage()}
    </Suspense>
  </StrictMode>,
)
