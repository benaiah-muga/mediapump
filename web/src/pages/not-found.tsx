import { Link } from "react-router-dom";
import { Compass } from "lucide-react";
import { Button } from "@/components/ui/button";

export default function NotFoundPage() {
  return (
    <div className="flex min-h-[60dvh] flex-col items-center justify-center text-center">
      <p className="mono-label mb-3">Error 404</p>
      <span className="mb-4 inline-flex size-12 items-center justify-center rounded-xl border border-border/80 bg-muted/40 text-muted-foreground">
        <Compass className="size-5" />
      </span>
      <h1 className="font-display text-3xl font-semibold tracking-[-0.04em]">That page isn't part of the pump.</h1>
      <p className="mt-2 max-w-md text-sm leading-relaxed text-muted-foreground">
        The address may be outdated, or the link may point at something that hasn't been built yet.
      </p>
      <Button asChild className="mt-6">
        <Link to="/">Back to Overview</Link>
      </Button>
    </div>
  );
}
