import {
  Activity,
  ArrowLeftRight,
  AudioLines,
  Captions,
  Clapperboard,
  Download,
  HardDrive,
  History,
  Image as ImageIcon,
  LayoutDashboard,
  LibraryBig,
  ListChecks,
  ListMusic,
  RadioTower,
  Server,
  Settings as SettingsIcon,
  type LucideIcon,
} from "lucide-react";

export interface NavItem {
  to: string;
  label: string;
  icon: LucideIcon;
  end?: boolean;
  chord?: string;
}

export interface NavGroup {
  label: string;
  items: NavItem[];
}

export const NAV_GROUPS: NavGroup[] = [
  {
    label: "Workspace",
    items: [
      { to: "/", label: "Overview", icon: LayoutDashboard, end: true, chord: "o" },
      { to: "/downloads", label: "Downloads", icon: Download, chord: "d" },
      { to: "/playlists", label: "Playlists", icon: ListMusic, chord: "p" },
      { to: "/library", label: "Media Library", icon: LibraryBig, chord: "l" },
      { to: "/channels", label: "Channel Monitor", icon: RadioTower, chord: "c" },
    ],
  },
  {
    label: "Studio",
    items: [
      { to: "/converter", label: "Universal Converter", icon: ArrowLeftRight, chord: "t" },
      { to: "/studio/image", label: "Image Studio", icon: ImageIcon, chord: "i" },
      { to: "/studio/video", label: "Video Editor", icon: Clapperboard, chord: "v" },
      { to: "/studio/audio", label: "Audio Editor", icon: AudioLines, chord: "m" },
      { to: "/studio/queue", label: "Processing Queue", icon: ListChecks, chord: "q" },
    ],
  },
  {
    label: "Tools",
    items: [
      { to: "/subtitles", label: "Subtitles", icon: Captions, chord: "u" },
      { to: "/history", label: "Download History", icon: History, chord: "h" },
      { to: "/engine", label: "Engine Diagnostics", icon: Activity, chord: "e" },
    ],
  },
  {
    label: "System",
    items: [
      { to: "/settings", label: "Settings", icon: SettingsIcon, chord: "s" },
      { to: "/daemon", label: "Daemon Status", icon: Server, chord: "n" },
      { to: "/storage", label: "Storage Management", icon: HardDrive, chord: "b" },
    ],
  },
];

export const NAV_ITEMS: NavItem[] = NAV_GROUPS.flatMap((group) => group.items);

export const CHORD_ROUTES: Record<string, string> = Object.fromEntries(
  NAV_ITEMS.filter((item) => item.chord).map((item) => [item.chord as string, item.to]),
);

export function labelForPath(pathname: string): string {
  if (pathname === "/") return "Overview";
  const matches = NAV_ITEMS.filter((item) => item.to !== "/" && (pathname === item.to || pathname.startsWith(`${item.to}/`)));
  return matches.sort((a, b) => b.to.length - a.to.length)[0]?.label ?? "Mediapump";
}
