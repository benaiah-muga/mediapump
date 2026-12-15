import * as React from "react";
import { useQueryClient } from "@tanstack/react-query";
import { History as HistoryIcon, Loader2, Search, Trash2, TriangleAlert, X } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { JobRow } from "@/components/job-row";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { FilterTabs } from "@/components/ui/filter-tabs";
import { useDebouncedValue, useHistory } from "@/hooks/use-api";

const TABS = [
  { value: "terminal", label: "All history" },
  { value: "completed", label: "Completed" },
  { value: "failed", label: "Failed" },
  { value: "cancelled", label: "Cancelled" },
] as const;

type HistoryTab = (typeof TABS)[number]["value"];

export default function HistoryPage() {
  const queryClient = useQueryClient();
  const [status, setStatus] = React.useState<HistoryTab>("terminal");
  const [search, setSearch] = React.useState("");
  const debouncedSearch = useDebouncedValue(search, 250);
  const [busy, setBusy] = React.useState(false);
  const { data, isLoading, isFetching, isError, refetch } = useHistory({ q: debouncedSearch.trim() || undefined, status });
  const items = data?.items ?? [];

  const clear = async () => {
    setBusy(true);
    try {
      const result = await api.jobs.clear(status === "terminal" ? "" : status);
      toast.success("History cleared", {
        description: `${result.removed} record${result.removed === 1 ? "" : "s"} removed. Files in your library are untouched.`,
      });
      await queryClient.invalidateQueries({ queryKey: ["history"] });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (error) {
      toast.error("Couldn't clear history", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Archive"
        title="Download history"
        description="A durable record of finished, failed, and cancelled jobs. History lives in SQLite inside the daemon, independent of this app window."
        actions={
          items.length > 0 ? (
            <Button variant="outline" onClick={() => void clear()} disabled={busy || isFetching}>
              {busy ? <Loader2 className="animate-spin" /> : <Trash2 />} Clear {status === "terminal" ? "history" : status}
            </Button>
          ) : undefined
        }
      />

      <div className="mb-4 flex flex-col gap-3 rounded-lg border border-border/70 bg-card/40 p-3 sm:flex-row sm:items-end sm:p-4">
        <div className="min-w-0 flex-1 space-y-1.5">
          <label htmlFor="history-search" className="text-[11px] font-medium text-muted-foreground">
            Search history
          </label>
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              id="history-search"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Title, channel, or link"
              className="pl-8"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
            />
          </div>
        </div>
        <div className="min-w-0 overflow-x-auto no-scrollbar">
          <FilterTabs value={status} onChange={setStatus} label="History filter" options={TABS} />
        </div>
      </div>

      <div className="mb-3 flex items-center gap-2 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
        {data ? `${data.items.length} record${data.items.length === 1 ? "" : "s"}` : "Loading history"}
        {isFetching && <Loader2 className="size-3.5 animate-spin text-brand" aria-label="Refreshing history" />}
        {debouncedSearch && (
          <Button type="button" variant="ghost" size="sm" className="h-6 px-1.5 text-[11px]" onClick={() => setSearch("")}>
            <X className="size-3" /> Clear search
          </Button>
        )}
      </div>

      {isError ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="flex items-center gap-2 text-destructive">
            <TriangleAlert className="size-4" /> History couldn't be loaded.
          </span>
          <Button variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      ) : isLoading ? (
        <div className="space-y-3 rounded-lg border border-border/70 bg-card/50 p-4">
          {[0, 1, 2, 3].map((index) => (
            <div key={index} className="skeleton h-24 rounded-md" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <EmptyState
          icon={HistoryIcon}
          title={search || status !== "terminal" ? "No history matches those filters" : "No downloads in history yet"}
          description={
            search || status !== "terminal"
              ? "Try another search or switch back to all history."
              : "Jobs appear here once they've finished, failed, or been cancelled. They stay even if you close the app or restart the daemon."
          }
          action={
            search || status !== "terminal" ? (
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setSearch("");
                  setStatus("terminal");
                }}
              >
                Clear filters
              </Button>
            ) : undefined
          }
        />
      ) : (
        <div className="rounded-lg border border-border/70 bg-card/50">
          <ul className="divide-y divide-border/60 px-3 sm:px-4">
            {items.map((job) => (
              <JobRow key={job.id} job={job} />
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
