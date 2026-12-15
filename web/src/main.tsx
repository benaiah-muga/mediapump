import * as React from "react";
import * as ReactDOM from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { registerSW } from "virtual:pwa-register";
import { toast } from "sonner";
import "@fontsource-variable/bricolage-grotesque";
import "@fontsource-variable/instrument-sans";
import "@fontsource-variable/jetbrains-mono";
import "./index.css";
import App from "@/App";
import { ApiError } from "@/api";
import { DaemonProvider } from "@/providers/daemon";
import { ThemeProvider } from "@/providers/theme";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      retry: (failureCount, error) => {
        if (error instanceof ApiError && error.status >= 400 && error.status < 500) return false;
        return failureCount < 1;
      },
    },
    mutations: { retry: false },
  },
});

const updateServiceWorker = registerSW({
  immediate: true,
  onNeedRefresh() {
    toast("A new version of Mediapump is ready", {
      id: "mediapump-update",
      description: "Reload to use the latest app shell. Your daemon and downloads keep running.",
      duration: Infinity,
      action: { label: "Reload", onClick: () => void updateServiceWorker?.(true) },
    });
  },
  onOfflineReady() {
    toast.success("Mediapump is ready offline", {
      description: "The app shell is cached. The local daemon still does the downloading.",
    });
  },
  onRegisterError(error) {
    console.warn("Mediapump service worker registration failed", error);
  },
});

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <BrowserRouter>
          <DaemonProvider>
            <App />
          </DaemonProvider>
        </BrowserRouter>
      </ThemeProvider>
    </QueryClientProvider>
  </React.StrictMode>,
);
