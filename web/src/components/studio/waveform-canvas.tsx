import * as React from "react";
import { timecode } from "@/lib/studio";

interface WaveformCanvasProps {
  peaks: number[];
  duration: number;
  label: string;
  regionStart?: number;
  regionDuration?: number;
  playhead?: number;
  className?: string;
}

export function WaveformCanvas({ peaks, duration, label, regionStart = 0, regionDuration, playhead, className }: WaveformCanvasProps) {
  const canvasRef = React.useRef<HTMLCanvasElement>(null);

  React.useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const width = 1200;
    const height = 150;
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext("2d");
    if (!context) return;
    context.clearRect(0, 0, width, height);
    context.fillStyle = "rgba(0,0,0,0)";
    context.fillRect(0, 0, width, height);
    const safeDuration = Math.max(0.001, duration);
    if (peaks.length > 0) {
      const startFraction = Math.max(0, Math.min(1, regionStart / safeDuration));
      const durationFraction = Math.max(0, Math.min(1, (regionDuration ?? safeDuration) / safeDuration));
      const regionX = startFraction * width;
      const regionWidth = Math.max(1, durationFraction * width);
      context.fillStyle = "rgba(198, 154, 80, 0.10)";
      context.fillRect(regionX, 0, regionWidth, height);
      context.fillStyle = "rgba(198, 154, 80, 0.35)";
      context.fillRect(regionX, 0, 1, height);
      context.fillRect(regionX + regionWidth - 1, 0, 1, height);
      const step = width / peaks.length;
      const mid = height / 2;
      context.fillStyle = "hsl(39 63% 58% / 0.78)";
      peaks.forEach((peak, index) => {
        const barHeight = Math.max(1, peak * (height * 0.42));
        context.fillRect(index * step, mid - barHeight, Math.max(1, step * 0.72), barHeight * 2);
      });
      if (playhead !== undefined && playhead >= 0 && playhead <= safeDuration) {
        const x = (playhead / safeDuration) * width;
        context.strokeStyle = "hsl(40 33% 92% / 0.9)";
        context.lineWidth = 1.5;
        context.beginPath();
        context.moveTo(x, 0);
        context.lineTo(x, height);
        context.stroke();
      }
      context.fillStyle = "hsl(216 9% 63% / 0.85)";
      context.font = '10px "JetBrains Mono Variable", monospace';
      context.fillText(timecode(0), 4, height - 6);
      context.textAlign = "right";
      context.fillText(timecode(safeDuration), width - 4, height - 6);
      context.textAlign = "left";
    } else {
      context.fillStyle = "hsl(216 9% 63% / 0.7)";
      context.font = '10px "JetBrains Mono Variable", monospace';
      context.fillText("No waveform available for this clip.", 8, height / 2);
    }
  }, [duration, peaks, playhead, regionDuration, regionStart]);

  return (
    <canvas
      ref={canvasRef}
      role="img"
      aria-label={label}
      className={className ?? "studio-waveform block h-[150px] w-full rounded-md border border-border/70"}
    />
  );
}
