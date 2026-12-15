import { formatSpeed } from "@/lib/format";
import { clamp, cn } from "@/lib/utils";

interface FlowGaugeProps {
  speed: number;
  active: number;
  paused?: boolean;
  capKbps?: number;
  className?: string;
}

function niceMaximum(bytesPerSecond: number) {
  const floor = 10 * 1024 * 1024;
  const target = Math.max(floor, bytesPerSecond * 1.35);
  const exponent = Math.floor(Math.log10(target));
  const base = Math.pow(10, exponent);
  const n = target / base;
  const step = n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10;
  return step * base;
}

function polar(cx: number, cy: number, radius: number, degrees: number) {
  const rad = (degrees * Math.PI) / 180;
  return { x: cx + radius * Math.cos(rad), y: cy + radius * Math.sin(rad) };
}

function arcPath(cx: number, cy: number, radius: number, fraction: number) {
  const start = polar(cx, cy, radius, 180);
  const end = polar(cx, cy, radius, 180 + 180 * fraction);
  const largeArc = fraction > 0.999 ? 1 : 0;
  return `M ${start.x} ${start.y} A ${radius} ${radius} 0 ${largeArc} 1 ${end.x} ${end.y}`;
}

/**
 * The app's signature instrument: a real readout of aggregate daemon throughput,
 * styled like the brass gauge on a pump. It carries information, not decoration.
 */
export function FlowGauge({ speed, active, paused = false, capKbps = 0, className }: FlowGaugeProps) {
  const capBytes = capKbps > 0 ? (capKbps * 1024) / 8 : 0;
  const max = capBytes > 0 ? Math.max(capBytes, speed * 1.35) : niceMaximum(speed);
  const fraction = clamp(speed / max, 0, 1);
  const cx = 130;
  const cy = 128;
  const radius = 96;
  const ticks = Array.from({ length: 25 }, (_, index) => index);
  const maxLabel = formatSpeed(max).replace("/s", "");
  const status = paused ? "Held" : active > 0 ? `${active} active` : "Idle";
  const label = `Aggregate download speed ${formatSpeed(speed)}. ${status}.`;

  return (
    <div className={cn("flex w-full max-w-[310px] flex-col", className)} role="img" aria-label={label}>
      <div className="flex items-center justify-between gap-4">
        <span className="mono-label">Throughput</span>
        <span
          className={cn(
            "flex items-center gap-1.5 font-mono text-[10px] uppercase tracking-[0.14em]",
            paused ? "text-warning" : active > 0 ? "text-brand" : "text-muted-foreground",
          )}
        >
          <span
            className={cn(
              "size-1.5 rounded-full",
              paused ? "bg-warning" : active > 0 ? "animate-pulse-soft bg-brand" : "bg-muted-foreground/50",
            )}
          />
          {status}
        </span>
      </div>
      <svg viewBox="0 0 260 142" className="mt-1 w-full overflow-visible" aria-hidden="true">
        <path d={arcPath(cx, cy, radius, 1)} fill="none" stroke="hsl(var(--border))" strokeWidth="2" strokeLinecap="round" />
        {fraction > 0 && (
          <path d={arcPath(cx, cy, radius, fraction)} fill="none" stroke="hsl(var(--brand))" strokeWidth="2.5" strokeLinecap="round" />
        )}
        {ticks.map((index) => {
          const percent = index / 24;
          const angle = 180 + percent * 180;
          const major = index % 6 === 0;
          const outer = polar(cx, cy, 89, angle);
          const inner = polar(cx, cy, major ? 77 : 83, angle);
          return (
            <line
              key={index}
              x1={outer.x}
              y1={outer.y}
              x2={inner.x}
              y2={inner.y}
              stroke={percent <= fraction ? "hsl(var(--brand))" : "hsl(var(--muted-foreground))"}
              strokeOpacity={percent <= fraction ? 0.95 : major ? 0.55 : 0.28}
              strokeWidth={major ? 1.6 : 1}
              strokeLinecap="round"
            />
          );
        })}
        {(() => {
          const needle = polar(cx, cy, 69, 180 + fraction * 180);
          return (
            <>
              <line x1={cx} y1={cy} x2={needle.x} y2={needle.y} stroke="hsl(var(--foreground))" strokeWidth="2" strokeLinecap="round" />
              <circle cx={cx} cy={cy} r="6" fill="hsl(var(--card))" stroke="hsl(var(--brand))" strokeWidth="2" />
              <circle cx={cx} cy={cy} r="1.7" fill="hsl(var(--brand))" />
            </>
          );
        })()}
        <text x="28" y="139" textAnchor="middle" className="fill-muted-foreground font-mono text-[8px]">
          0
        </text>
        <text x="232" y="139" textAnchor="middle" className="fill-muted-foreground font-mono text-[8px]">
          {maxLabel}
        </text>
      </svg>
      <div className="-mt-2 flex items-end justify-between gap-3">
        <div className="flex items-baseline gap-1.5">
          <span className="data-value text-[1.45rem] font-medium leading-none text-foreground">{formatSpeed(speed).replace("/s", "")}</span>
          <span className="font-mono text-[10px] text-muted-foreground">/s</span>
        </div>
        <span className="text-right text-[11px] leading-tight text-muted-foreground">
          {capKbps > 0 ? `cap ${formatSpeed(capBytes).replace("/s", "")}/s` : "unlimited line"}
        </span>
      </div>
    </div>
  );
}
