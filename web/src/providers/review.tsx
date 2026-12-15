import * as React from "react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { extractUrls } from "@/lib/urls";
import type { AccessFailure, MediaInfo } from "@/types";

export type ReviewItemStatus = "loading" | "ready" | "error";

export interface ReviewItem {
  key: string;
  url: string;
  status: ReviewItemStatus;
  info?: MediaInfo;
  failure?: AccessFailure;
}

interface ReviewContextValue {
  open: boolean;
  setOpen: (open: boolean) => void;
  items: ReviewItem[];
  openReview: (input: string) => boolean;
  retryItem: (key: string) => void;
  isAnalyzing: boolean;
}

const ReviewContext = React.createContext<ReviewContextValue | null>(null);

function failureFromError(error: unknown): AccessFailure {
  if (error instanceof ApiError) {
    return {
      code: error.code,
      message: error.message,
      recommendation: error.recommendation,
      detail: error.detail,
      retryable: error.retryable,
    };
  }
  return {
    code: "network_error",
    message: "The daemon didn't respond while analyzing that link.",
    recommendation: "Check that the daemon is running, then retry.",
    retryable: true,
  };
}

export function ReviewProvider({ children }: { children: React.ReactNode }) {
  const [open, setOpen] = React.useState(false);
  const [items, setItems] = React.useState<ReviewItem[]>([]);
  const generation = React.useRef(0);

  const updateItem = React.useCallback((generationAtStart: number, key: string, update: Partial<ReviewItem>) => {
    if (generationAtStart !== generation.current) return;
    setItems((previous) => previous.map((item) => (item.key === key ? { ...item, ...update } : item)));
  }, []);

  const analyze = React.useCallback(
    async (url: string, key: string, generationAtStart: number) => {
      try {
        const info = await api.analyze(url);
        updateItem(generationAtStart, key, { status: "ready", info, failure: undefined });
      } catch (error) {
        updateItem(generationAtStart, key, { status: "error", failure: failureFromError(error), info: undefined });
      }
    },
    [updateItem],
  );

  const openReview = React.useCallback(
    (input: string): boolean => {
      let urls = extractUrls(input);
      if (urls.length === 0) return false;
      if (urls.length > 20) {
        urls = urls.slice(0, 20);
        toast.info("Only the first 20 links were added to this review.");
      }
      generation.current += 1;
      const currentGeneration = generation.current;
      const nextItems: ReviewItem[] = urls.map((url) => ({ key: url, url, status: "loading" }));
      setItems(nextItems);
      setOpen(true);

      let cursor = 0;
      const workers = Array.from({ length: Math.min(3, urls.length) }, async () => {
        while (cursor < urls.length) {
          const index = cursor;
          cursor += 1;
          await analyze(urls[index], urls[index], currentGeneration);
        }
      });
      void Promise.all(workers);
      return true;
    },
    [analyze],
  );

  const retryItem = React.useCallback(
    (key: string) => {
      const generationAtStart = generation.current;
      setItems((previous) => previous.map((item) => (item.key === key ? { ...item, status: "loading", failure: undefined } : item)));
      void analyze(key, key, generationAtStart);
    },
    [analyze],
  );

  const value = React.useMemo<ReviewContextValue>(
    () => ({
      open,
      setOpen,
      items,
      openReview,
      retryItem,
      isAnalyzing: items.some((item) => item.status === "loading"),
    }),
    [open, items, openReview, retryItem],
  );

  return <ReviewContext.Provider value={value}>{children}</ReviewContext.Provider>;
}

export function useReview() {
  const context = React.useContext(ReviewContext);
  if (!context) throw new Error("useReview must be used inside ReviewProvider");
  return context;
}
