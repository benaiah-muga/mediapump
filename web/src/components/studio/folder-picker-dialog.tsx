import * as React from "react";
import { ArrowUp, Folder, HardDrive, Loader2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { NativeDialog } from "@/components/ui/native-dialog";
import { useFileListing, useFileRoots } from "@/hooks/use-api";

interface FolderPickerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  value?: string;
  onChange: (path: string | undefined) => void;
  defaultRoot?: string;
}

function normalizePath(value: string): string {
  return value.replace(/\\/g, "/").replace(/\/+/g, "/").replace(/\/$/, "") || "/";
}

function joinPath(root: string, relative: string): string {
  const cleanRoot = root.replace(/[\\/]+$/, "");
  const cleanRelative = relative.replace(/^[\\/]+/, "");
  if (!cleanRelative) return root;
  const separator = cleanRoot.includes("\\") ? "\\" : "/";
  return `${cleanRoot}${separator}${cleanRelative.replace(/[\\/]+/g, separator)}`;
}

function relativeToRoot(root: string, value: string): string | null {
  const normalizedRoot = normalizePath(root);
  const normalizedValue = normalizePath(value);
  if (normalizedValue === normalizedRoot) return "";
  if (!normalizedValue.startsWith(`${normalizedRoot}/`)) return null;
  return normalizedValue.slice(normalizedRoot.length + 1);
}

export function FolderPickerDialog({ open, onOpenChange, value, onChange, defaultRoot }: FolderPickerDialogProps) {
  const rootsQuery = useFileRoots();
  const roots = rootsQuery.data?.roots ?? [];
  const fallbackRoot = defaultRoot || rootsQuery.data?.downloadDir || roots[0]?.path || "";
  const [root, setRoot] = React.useState("");
  const [path, setPath] = React.useState("");
  const [manualPath, setManualPath] = React.useState(value || "");
  const [error, setError] = React.useState("");
  const listingQuery = useFileListing(root || undefined, path, open && Boolean(root));

  React.useEffect(() => {
    if (!open) return;
    setError("");
    setManualPath(value || "");
    const candidates = [...roots.map((item) => item.path), fallbackRoot].filter(Boolean);
    let nextRoot = fallbackRoot;
    let nextPath = "";
    if (value) {
      const matched = candidates.find((candidate) => relativeToRoot(candidate, value) !== null);
      if (matched) {
        nextRoot = matched;
        nextPath = relativeToRoot(matched, value) ?? "";
      }
    }
    setRoot(nextRoot || "");
    setPath(nextPath);
    // Reset only when the dialog opens or the selected value changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, value, rootsQuery.data?.downloadDir]);

  React.useEffect(() => {
    if (!root && fallbackRoot) setRoot(fallbackRoot);
  }, [root, fallbackRoot]);

  const currentAbsolute = root ? joinPath(root, path) : "";
  const folders = (listingQuery.data?.entries ?? []).filter((entry) => entry.type === "folder");

  const applyTypedPath = () => {
    const candidate = manualPath.trim();
    if (!candidate) {
      setError("Enter an absolute folder path or choose a folder above.");
      return;
    }
    if (!/^(?:[a-zA-Z]:[\\/]|\/|\\\\)/.test(candidate)) {
      setError("Use an absolute path, such as /home/name/Videos or C:\\Videos.");
      return;
    }
    onChange(candidate);
    onOpenChange(false);
  };

  const useCurrent = () => {
    if (!currentAbsolute) {
      setError("Choose a managed folder first.");
      return;
    }
    onChange(currentAbsolute);
    onOpenChange(false);
  };

  return (
    <NativeDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Choose output folder"
      description="Output files are written here. Organization rules still apply inside the folder unless you turn them off."
      closeOnBackdrop
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              onChange(undefined);
              onOpenChange(false);
            }}
          >
            Use global default
          </Button>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="button" variant="brand" onClick={useCurrent} disabled={!currentAbsolute}>
            Use this folder
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <div className="space-y-1.5">
          <Label htmlFor="folder-root">Managed folder</Label>
          <select
            id="folder-root"
            autoFocus
            value={root}
            onChange={(event) => {
              setRoot(event.target.value);
              setPath("");
              setError("");
            }}
            className="h-9 w-full rounded-md border border-input bg-background px-3 text-sm text-foreground focus-visible:outline-none"
          >
            {roots.length === 0 && <option value={fallbackRoot}>{fallbackRoot || "No managed folders"}</option>}
            {roots.map((item) => (
              <option key={item.path} value={item.path}>
                {item.name} ({item.path})
              </option>
            ))}
          </select>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Managed folders come from Settings and Storage Management. You can type any absolute path below to use another location.
          </p>
        </div>

        <div className="rounded-lg border border-border/70 bg-background/40">
          <div className="flex flex-wrap items-center gap-1 border-b border-border/60 px-2 py-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 px-2"
              disabled={!path}
              onClick={() => setPath(listingQuery.data?.parent ?? "")}
              aria-label="Go to parent folder"
            >
              <ArrowUp className="size-3.5" />
            </Button>
            {(listingQuery.data?.breadcrumbs ?? [{ name: root ? root.replace(/^.*[\\/]/, "") : "Folder", path: "" }]).map((crumb) => (
              <button
                key={`${crumb.path}-${crumb.name}`}
                type="button"
                onClick={() => setPath(crumb.path)}
                className="max-w-[12rem] truncate rounded px-2 py-1 font-mono text-[10px] text-muted-foreground hover:bg-accent hover:text-foreground"
              >
                {crumb.name}
              </button>
            ))}
          </div>
          {listingQuery.isLoading ? (
            <div className="flex items-center gap-2 px-3 py-8 text-xs text-muted-foreground" role="status">
              <Loader2 className="size-4 animate-spin" /> Reading folders
            </div>
          ) : listingQuery.isError ? (
            <div className="px-3 py-6 text-xs leading-relaxed text-destructive">
              That folder could not be read. Choose another managed folder or type a path below.
            </div>
          ) : folders.length === 0 ? (
            <div className="px-3 py-8 text-center text-xs text-muted-foreground">
              This folder has no subfolders. You can select it as the output folder.
            </div>
          ) : (
            <ul className="max-h-64 overflow-y-auto py-1">
              {folders.map((folder) => (
                <li key={folder.path}>
                  <button
                    type="button"
                    onClick={() => {
                      setPath(folder.path);
                      setError("");
                    }}
                    className="flex w-full items-center gap-2 px-3 py-2 text-left text-sm text-foreground transition-colors hover:bg-accent"
                  >
                    <Folder className="size-4 shrink-0 text-brand" aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate">{folder.name}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="folder-manual">Or enter an absolute folder path</Label>
          <div className="flex flex-wrap gap-2">
            <input
              id="folder-manual"
              value={manualPath}
              onChange={(event) => setManualPath(event.target.value)}
              placeholder="/home/name/Downloads"
              className="h-9 min-w-[12rem] flex-1 rounded-md border border-input bg-background px-3 font-mono text-xs text-foreground focus-visible:outline-none"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
            />
            <Button type="button" variant="outline" onClick={applyTypedPath}>
              Use typed path
            </Button>
          </div>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Typed paths use the exact absolute location. Mediapump creates the folder when the first download starts.
          </p>
        </div>

        {error && (
          <p role="alert" className="rounded-md border border-destructive/25 bg-destructive/[0.06] px-3 py-2 text-xs text-destructive">
            {error}
          </p>
        )}
        <div className="flex items-center gap-2 rounded-md border border-border/60 bg-muted/20 px-3 py-2">
          <HardDrive className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
          <p className="min-w-0 break-all font-mono text-[10px] leading-relaxed text-muted-foreground" title={currentAbsolute}>
            {currentAbsolute || "No folder selected"}
          </p>
        </div>
      </div>
    </NativeDialog>
  );
}
