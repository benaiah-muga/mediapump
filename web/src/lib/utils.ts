import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function sleep(ms: number) {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

export function pluralize(count: number, singular: string, plural?: string) {
  return `${count.toLocaleString()} ${count === 1 ? singular : (plural ?? `${singular}s`)}`;
}

export function clamp(value: number, min: number, max: number) {
  return Math.min(Math.max(value, min), max);
}

export function isMac() {
  if (typeof navigator === "undefined") return false;
  return /Mac|iPhone|iPad/.test(navigator.platform);
}

export function modKeyLabel() {
  return isMac() ? "⌘" : "Ctrl";
}

/** Convert a stored key binding such as "mod+k" into a human-readable label. */
export function shortcutLabel(keys: string) {
  return keys
    .split("+")
    .map((part) => {
      const k = part.trim().toLowerCase();
      if (k === "mod") return modKeyLabel();
      if (k === "shift") return "Shift";
      if (k === "alt") return isMac() ? "Option" : "Alt";
      return k.length === 1 ? k.toUpperCase() : k[0].toUpperCase() + k.slice(1);
    })
    .join(isMac() ? "" : " + ");
}

/** Normalize a KeyboardEvent into the same "mod+shift+k" syntax used by settings. */
export function keyboardEventToBinding(event: KeyboardEvent): string {
  const parts: string[] = [];
  if (event.ctrlKey || event.metaKey) parts.push("mod");
  if (event.altKey) parts.push("alt");
  if (event.shiftKey) parts.push("shift");
  let key = event.key.toLowerCase();
  if (["control", "meta", "shift", "alt"].includes(key)) return "";
  if (key === " ") key = "space";
  if (key === "escape") key = "esc";
  parts.push(key);
  return parts.join("+");
}

/** Parse a "g d" style chord or a single binding. */
export function eventMatchesBinding(event: KeyboardEvent, binding: string, isChordPending = false) {
  const parts = binding.trim().toLowerCase().split(/\s+/);
  const target = isChordPending && parts.length > 1 ? parts[1] : parts[0];
  if (!target) return false;
  const combo = keyboardEventToBinding(event);
  return combo === normalizeBinding(target);
}

function normalizeBinding(binding: string) {
  const pieces = binding
    .toLowerCase()
    .split("+")
    .map((piece) => {
      const p = piece.trim();
      if (p === "ctrl" || p === "meta") return "mod";
      if (p === "option") return "alt";
      return p;
    });
  const modifiers = ["mod", "alt", "shift"];
  const present = modifiers.filter((m) => pieces.includes(m));
  const key = pieces.find((p) => !modifiers.includes(p)) ?? "";
  return [...present, key].filter(Boolean).join("+");
}
