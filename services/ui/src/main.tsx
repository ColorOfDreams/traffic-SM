import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import "maplibre-gl/dist/maplibre-gl.css"

import { App, MatchingPage } from "@/app"
import { CongestionPage } from "@/components/congestion-page"
import { E2ETestPage, TrafficTestPage } from "@/components/e2e-test-page"
import { TrafficPerformancePage } from "@/components/traffic-performance-page"
import "@/index.css"

const pathname = window.location.pathname.replace(/\/+$/, "") || "/"

function currentPage() {
  switch (pathname) {
    case "/manager":
    case "/matching":
      return <MatchingPage />
    case "/congestion":
      return <CongestionPage />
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
    {currentPage()}
  </StrictMode>,
)
