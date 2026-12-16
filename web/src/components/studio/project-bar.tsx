import * as React from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Download, FileJson, FolderOpen, History, Loader2, Plus, Save, Upload } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeDialog } from "@/components/ui/native-dialog";
import { useStudioProjects } from "@/hooks/use-api";
import { formatDateTime } from "@/lib/format";
import type { StudioProject, StudioProjectKind, StudioProjectVersion } from "@/types";

interface ProjectBarProps {
  kind: StudioProjectKind;
  label: string;
  name: string;
  onNameChange: (name: string) => void;
  document: Record<string, unknown>;
  projectId: string | null;
  onProjectIdChange: (id: string | null) => void;
  onLoad: (project: StudioProject) => void;
  onNew: () => void;
  actions?: React.ReactNode;
}

export function ProjectBar({
  kind,
  label,
  name,
  onNameChange,
  document,
  projectId,
  onProjectIdChange,
  onLoad,
  onNew,
  actions,
}: ProjectBarProps) {
  const queryClient = useQueryClient();
  const projectsQuery = useStudioProjects(kind);
  const projects = projectsQuery.data?.items ?? [];
  const current = projects.find((project) => project.id === projectId);
  const ids = React.useId();
  const fileRef = React.useRef<HTMLInputElement>(null);
  const [busy, setBusy] = React.useState<string | null>(null);
  const [openId, setOpenId] = React.useState("");
  const [historyOpen, setHistoryOpen] = React.useState(false);
  const [versions, setVersions] = React.useState<StudioProjectVersion[]>([]);
  const [versionsBusy, setVersionsBusy] = React.useState(false);

  const refreshProjects = async () => {
    await queryClient.invalidateQueries({ queryKey: ["studio", "projects"] });
  };

  const save = async () => {
    if (!name.trim()) {
      toast.error("Name the project before saving.");
      return;
    }
    setBusy("save");
    try {
      const saved = projectId
        ? await api.studio.projects.update(projectId, { kind, name: name.trim(), document })
        : await api.studio.projects.create({ kind, name: name.trim(), document });
      onProjectIdChange(saved.id);
      setOpenId("");
      await refreshProjects();
      toast.success(projectId ? "Project saved as a new version" : "Project saved", {
        description: `${name.trim()} · version ${saved.version}`,
      });
    } catch (error) {
      toast.error("Couldn't save the project", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const loadProject = (id: string) => {
    const project = projects.find((item) => item.id === id);
    if (!project) return;
    onProjectIdChange(project.id);
    onLoad(project);
    setOpenId("");
    toast.success("Project loaded", { description: `${project.name} · version ${project.version}` });
  };

  const newProject = () => {
    onProjectIdChange(null);
    onNew();
  };

  const openHistory = async () => {
    if (!projectId) return;
    setHistoryOpen(true);
    setVersionsBusy(true);
    try {
      const response = await api.studio.projects.versions(projectId);
      setVersions(response.items);
    } catch (error) {
      toast.error("Couldn't read the version history", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
      setHistoryOpen(false);
    } finally {
      setVersionsBusy(false);
    }
  };

  const restore = (version: StudioProjectVersion) => {
    if (!projectId) return;
    onLoad({
      id: projectId,
      kind,
      name: name.trim() || "Project",
      version: version.version,
      document: version.document,
      createdAt: current?.createdAt ?? version.createdAt,
      updatedAt: version.createdAt,
    });
    setHistoryOpen(false);
    toast.success(`Version ${version.version} restored in the editor`, { description: "Save to make it the current version." });
  };

  const downloadJson = () => {
    const blob = new Blob([`${JSON.stringify({ kind, name, document }, null, 2)}\n`], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const anchor = window.document.createElement("a");
    anchor.href = url;
    anchor.download = `${(name.trim() || "mediapump-project").replace(/[^a-zA-Z0-9._ -]/g, "-")}.json`;
    anchor.click();
    URL.revokeObjectURL(url);
  };

  const importJson = async (file: File) => {
    try {
      const text = await file.text();
      const payload = JSON.parse(text) as { document?: Record<string, unknown>; name?: string; kind?: string };
      const imported = payload.document && typeof payload.document === "object" ? payload.document : payload;
      if (!imported || typeof imported !== "object" || Array.isArray(imported)) {
        throw new Error("The file must contain a project object.");
      }
      const importedName =
        typeof payload.name === "string" && payload.name.trim() ? payload.name.trim() : file.name.replace(/\.json$/i, "");
      onProjectIdChange(null);
      onLoad({
        id: "",
        kind,
        name: importedName,
        version: 0,
        document: imported as Record<string, unknown>,
        createdAt: "",
        updatedAt: "",
      });
      toast.success("Project JSON loaded", { description: "The imported project is unsaved until you save it." });
    } catch (error) {
      toast.error("Couldn't import that project JSON", {
        description: error instanceof Error ? error.message : "Choose a valid Mediapump project file.",
      });
    } finally {
      if (fileRef.current) fileRef.current.value = "";
    }
  };

  return (
    <>
      <div className="rounded-lg border border-border/70 bg-card/50 p-3">
        <div className="flex flex-wrap items-end gap-3">
          <div className="min-w-[180px] flex-1 space-y-1.5">
            <Label htmlFor={`${ids}-name`} className="mono-label">
              {label}
            </Label>
            <Input
              id={`${ids}-name`}
              value={name}
              onChange={(event) => onNameChange(event.target.value)}
              maxLength={160}
              placeholder="Untitled project"
            />
          </div>
          <Button type="button" variant="brand" size="sm" onClick={() => void save()} disabled={busy !== null}>
            {busy === "save" ? <Loader2 className="animate-spin" /> : <Save />} Save
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={newProject} disabled={busy !== null}>
            <Plus /> New
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={() => void openHistory()} disabled={!projectId}>
            <History /> History
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={downloadJson}>
            <Download /> JSON
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={() => fileRef.current?.click()}>
            <Upload /> Import JSON
          </Button>
          <input
            ref={fileRef}
            type="file"
            accept="application/json,.json"
            className="sr-only"
            aria-label="Import project JSON"
            onChange={(event) => {
              const file = event.target.files?.[0];
              if (file) void importJson(file);
            }}
          />
          <div className="min-w-[210px] space-y-1.5">
            <Label htmlFor={`${ids}-open`} className="mono-label">
              <FolderOpen className="mr-1 inline size-3" /> Open saved project
            </Label>
            <select
              id={`${ids}-open`}
              value={openId}
              onChange={(event) => {
                setOpenId(event.target.value);
                if (event.target.value) loadProject(event.target.value);
              }}
              className="h-9 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground focus-visible:outline-none"
            >
              <option value="">{projectsQuery.isLoading ? "Loading projects…" : "Choose a saved project"}</option>
              {projects.map((project) => (
                <option key={project.id} value={project.id}>
                  {project.name} · v{project.version}
                </option>
              ))}
            </select>
          </div>
          {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-2">
          {projectId ? (
            <Badge variant="outline">
              <FolderOpen className="size-3" /> Saved · version {current?.version ?? "…"}
            </Badge>
          ) : (
            <Badge variant="warning">Unsaved draft</Badge>
          )}
          <span className="text-[11px] leading-relaxed text-muted-foreground">
            Save creates a new numbered JSON version. Older versions stay in History and can be restored into the editor.
          </span>
        </div>
      </div>

      <NativeDialog
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        title="Project history"
        description="Every save keeps the previous JSON documents. Restoring a version loads it into the editor; save to make it current."
        footer={
          <Button type="button" variant="outline" onClick={() => setHistoryOpen(false)}>
            Close
          </Button>
        }
      >
        {versionsBusy ? (
          <div className="flex items-center gap-2 py-6 text-sm text-muted-foreground" role="status">
            <Loader2 className="size-4 animate-spin" /> Reading version history
          </div>
        ) : versions.length === 0 ? (
          <p className="py-6 text-sm text-muted-foreground">No saved versions yet. Save the project to create version 1.</p>
        ) : (
          <ul className="space-y-2">
            {versions.map((version) => (
              <li
                key={version.version}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/70 bg-background/40 p-3"
              >
                <div>
                  <p className="text-sm font-medium">Version {version.version}</p>
                  <p className="mt-0.5 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                    {formatDateTime(version.createdAt)}
                  </p>
                </div>
                <Button type="button" variant="outline" size="sm" onClick={() => restore(version)}>
                  <FileJson /> Restore to editor
                </Button>
              </li>
            ))}
          </ul>
        )}
      </NativeDialog>
    </>
  );
}
