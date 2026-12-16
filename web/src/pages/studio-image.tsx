import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowRightLeft, Image as ImageIcon, Images, Layers, Loader2, Plus, Search, SlidersHorizontal, Trash2, Wand2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryStreamUrl, libraryThumbnailUrl } from "@/api";
import { PageHeader } from "@/components/page-header";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { FilterTabs } from "@/components/ui/filter-tabs";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { ImagePreview } from "@/components/studio/image-preview";
import { LibraryPickerDialog } from "@/components/studio/library-picker-dialog";
import { MediaUpload } from "@/components/studio/media-upload";
import { FolderPickerDialog } from "@/components/studio/folder-picker-dialog";
import { ProjectBar } from "@/components/studio/project-bar";
import { StudioQueue } from "@/components/studio/studio-queue";
import { useDebouncedValue, useLibrary, useSettings } from "@/hooks/use-api";
import {
  defaultImageConfig,
  fileKind,
  imageEditorSupports,
  imageProjectDocument,
  isGIF,
  type ImageConfig,
  type ImageStudioMode,
  type ImageTextConfig,
} from "@/lib/studio";
import type { LibraryFile, StudioProject } from "@/types";

const MODES = [
  { value: "edit", label: "Edit" },
  { value: "batch", label: "Batch" },
  { value: "collage", label: "Collage" },
  { value: "gif", label: "GIF frames" },
] as const;

const OUTPUT_FORMATS = ["png", "jpg", "webp", "avif", "bmp", "tiff"];

function Section({
  title,
  icon: Icon,
  children,
  initialOpen = true,
}: {
  title: string;
  icon: React.ComponentType<{ className?: string }>;
  children: React.ReactNode;
  initialOpen?: boolean;
}) {
  return (
    <details
      open={initialOpen}
      className="rounded-lg border border-border/70 bg-background/35 p-3 [&_summary::-webkit-details-marker]:hidden"
      onToggle={(event) => {
        // Native details owns its own state. This keeps focus and find-in-page working.
        void event.currentTarget.open;
      }}
    >
      <summary className="flex cursor-pointer items-center gap-2 text-xs font-medium text-foreground">
        <Icon className="size-3.5 text-brand" aria-hidden="true" />
        {title}
      </summary>
      <div className="mt-3 space-y-3">{children}</div>
    </details>
  );
}

function CollagePreview({
  files,
  columns,
  gap,
  cellSize,
  background,
}: {
  files: LibraryFile[];
  columns: number;
  gap: number;
  cellSize: number;
  background: string;
}) {
  if (files.length === 0) {
    return (
      <div className="flex min-h-[280px] items-center justify-center rounded-lg border border-dashed border-border/80 p-8 text-center text-sm text-muted-foreground">
        Select two or more images to preview a contact sheet.
      </div>
    );
  }
  return (
    <div className="studio-canvas-checker flex min-h-[280px] items-center justify-center overflow-auto rounded-lg border border-border/80 p-4">
      <div
        className="grid w-full max-w-full"
        style={{
          gridTemplateColumns: `repeat(${Math.max(1, columns)}, minmax(0, 1fr))`,
          gap: `${Math.max(0, gap)}px`,
          padding: `${Math.max(0, gap)}px`,
          backgroundColor: background || "transparent",
          maxWidth: `${Math.max(1, cellSize) * Math.max(1, columns)}px`,
        }}
      >
        {files.map((file) => (
          <div key={file.id} className="flex aspect-square items-center justify-center overflow-hidden bg-black/10">
            <img src={libraryStreamUrl(file.id)} alt="" className="size-full object-contain" />
          </div>
        ))}
      </div>
    </div>
  );
}

export default function ImageStudioPage() {
  const queryClient = useQueryClient();
  const settings = useSettings().data?.settings;
  const [mode, setMode] = React.useState<ImageStudioMode>("edit");
  const [search, setSearch] = React.useState("");
  const debouncedSearch = useDebouncedValue(search, 250);
  const imagesQuery = useLibrary({
    kind: "image",
    q: debouncedSearch.trim() || undefined,
    limit: 80,
    sort: "title",
    order: "asc",
  });
  const images = (imagesQuery.data?.items ?? []).filter((file) => !file.missing && imageEditorSupports(file));
  const [selected, setSelected] = React.useState<LibraryFile[]>([]);
  const [watermarkFile, setWatermarkFile] = React.useState<LibraryFile | null>(null);
  const [watermarkPickerOpen, setWatermarkPickerOpen] = React.useState(false);
  const [folderPickerOpen, setFolderPickerOpen] = React.useState(false);
  const [config, setConfig] = React.useState<ImageConfig>(() => defaultImageConfig());
  const [projectName, setProjectName] = React.useState("Untitled image project");
  const [projectId, setProjectId] = React.useState<string | null>(null);
  const [outputRoot, setOutputRoot] = React.useState("");
  const [outputDirectory, setOutputDirectory] = React.useState("Studio/Images");
  const [busy, setBusy] = React.useState(false);
  const ids = React.useId();

  const source = selected[0] ?? null;
  const projectDocument = React.useMemo(() => imageProjectDocument(mode, selected, config), [config, mode, selected]);

  const update = (patch: Partial<ImageConfig>) => setConfig((previous) => ({ ...previous, ...patch }));

  const switchMode = (next: ImageStudioMode) => {
    setMode(next);
    if (next === "edit" || next === "gif") setSelected((previous) => previous.slice(0, 1));
  };

  const selectImage = (file: LibraryFile) => {
    if (mode === "edit" || mode === "gif") {
      setSelected([file]);
      return;
    }
    setSelected((previous) => {
      const exists = previous.some((item) => item.id === file.id);
      return exists ? previous.filter((item) => item.id !== file.id) : [...previous, file];
    });
  };

  const clearSelection = () => setSelected([]);

  const handleLoad = (project: StudioProject) => {
    const document = project.document as {
      mode?: ImageStudioMode;
      sourceFileId?: string;
      sourceFileIds?: string[];
      config?: Partial<ImageConfig>;
    };
    setProjectName(project.name);
    setMode(document.mode && ["edit", "batch", "collage", "gif"].includes(document.mode) ? document.mode : "edit");
    setConfig({ ...defaultImageConfig(), ...(document.config ?? {}) });
    const watermarkId = document.config?.watermark?.fileId;
    const watermarkSource = images.find((file) => file.id === watermarkId);
    if (watermarkId) {
      if (watermarkSource) setWatermarkFile(watermarkSource);
      else {
        void api.library
          .get(watermarkId)
          .then((file) => setWatermarkFile(file))
          .catch(() => setWatermarkFile(null));
      }
    } else {
      setWatermarkFile(null);
    }
    const sourceIds = document.sourceFileIds?.length ? document.sourceFileIds : document.sourceFileId ? [document.sourceFileId] : [];
    if (sourceIds.length === 0) {
      setSelected([]);
      return;
    }
    const byId = new Map(images.map((file) => [file.id, file]));
    const applySelection = () => {
      setSelected(sourceIds.map((id) => byId.get(id)).filter((file): file is LibraryFile => Boolean(file)));
    };
    applySelection();
    const missingIds = sourceIds.filter((id) => !byId.has(id));
    if (missingIds.length === 0) return;
    void Promise.allSettled(missingIds.map((id) => api.library.get(id))).then((results) => {
      results.forEach((result, index) => {
        if (result.status === "fulfilled") byId.set(missingIds[index], result.value);
      });
      applySelection();
      if (results.some((result) => result.status !== "fulfilled")) {
        toast.error("One or more project images are no longer in the library.");
      }
    });
  };

  const handleNew = () => {
    setProjectName("Untitled image project");
    setMode("edit");
    setSelected([]);
    setConfig(defaultImageConfig());
    setWatermarkFile(null);
    setMode("edit");
  };

  const exportJob = async () => {
    if (selected.length === 0) {
      toast.error("Choose an image first.");
      return;
    }
    if (mode === "gif" && (selected.length === 0 || !isGIF(selected[0]))) {
      toast.error("Choose an animated GIF to extract frames.");
      return;
    }
    setBusy(true);
    try {
      const operation =
        mode === "edit" ? "image_edit" : mode === "batch" ? "image_batch" : mode === "collage" ? "image_collage" : "image_gif_frames";
      const job = await api.studio.jobs.create({
        operation,
        fileIds: mode === "edit" || mode === "gif" ? [selected[0].id] : selected.map((file) => file.id),
        projectId: projectId ?? undefined,
        outputRoot: outputRoot || undefined,
        outputDirectory: outputDirectory.trim(),
        config: { ...config, nameSuffix: config.nameSuffix ?? "" },
      });
      toast.success("Image job queued", { description: `${source?.title ?? "Selected images"} · ${job.operation ?? operation}` });
      await queryClient.invalidateQueries({ queryKey: ["conversions"] });
    } catch (error) {
      toast.error("Couldn't queue the image job", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(false);
    }
  };

  const addText = () => {
    update({
      texts: [
        ...config.texts,
        {
          text: "New text",
          x: 0.08,
          y: 0.82,
          size: 48,
          color: "#ffffff",
          font: "sans",
          align: "left",
          opacity: 1,
          background: "#000000",
          padding: 12,
        },
      ],
    });
  };

  const updateText = (index: number, patch: Partial<ImageTextConfig>) => {
    const texts = config.texts.map((text, position) => (position === index ? { ...text, ...patch } : text));
    update({ texts });
  };

  const removeText = (index: number) => update({ texts: config.texts.filter((_, position) => position !== index) });

  const outputBase = outputRoot || settings?.downloads.directory || "Download folder";
  const sourceTitle = selected.length > 1 ? `${selected.length} images selected` : source?.title || "No image selected";
  const showEditSections = mode === "edit" || mode === "batch";
  const showTextSections = mode === "edit" || mode === "batch";
  const outputFormat = config.outputFormat;

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Studio"
        title="Image Studio"
        description="Crop, resize, grade, annotate, and watermark images without overwriting the original. Rust renders the export; the browser previews it live."
        actions={
          <>
            <Button asChild variant="outline" size="sm">
              <Link to="/converter">
                <ArrowRightLeft /> Universal Converter
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/queue">
                <Images /> Processing Queue
              </Link>
            </Button>
          </>
        }
      />

      <ProjectBar
        kind="image"
        label="Image project"
        name={projectName}
        onNameChange={setProjectName}
        document={projectDocument as unknown as Record<string, unknown>}
        projectId={projectId}
        onProjectIdChange={setProjectId}
        onLoad={handleLoad}
        onNew={handleNew}
        actions={
          <Button type="button" variant="brand" size="sm" onClick={() => void exportJob()} disabled={busy || selected.length === 0}>
            {busy ? <Loader2 className="animate-spin" /> : <Wand2 />} Queue image job
          </Button>
        }
      />

      <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
        <FilterTabs value={mode} onChange={(value) => switchMode(value as ImageStudioMode)} label="Image Studio mode" options={MODES} />
        <p className="text-xs text-muted-foreground">Non-destructive settings. The source file is never rewritten.</p>
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-[230px_minmax(0,1fr)_320px]">
        <aside className="space-y-3" aria-label="Image bin">
          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <div className="flex items-center justify-between gap-2">
              <div>
                <p className="mono-label">Image bin</p>
                <p className="mt-1 text-xs text-muted-foreground">
                  {mode === "edit" || mode === "gif" ? "Choose one image." : "Choose one or more images."}
                </p>
              </div>
              {selected.length > 0 && (
                <Button type="button" variant="ghost" size="sm" onClick={clearSelection} aria-label="Clear selected images">
                  Clear
                </Button>
              )}
            </div>
            <div className="relative mt-3">
              <Search
                className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder="Search images"
                aria-label="Search library images"
                className="h-8 pl-8 text-xs"
              />
            </div>
            <div className="mt-3 max-h-[54vh] space-y-1.5 overflow-y-auto pr-1">
              {imagesQuery.isLoading ? (
                <div className="flex items-center gap-2 py-6 text-xs text-muted-foreground" role="status">
                  <Loader2 className="size-3.5 animate-spin" /> Reading images
                </div>
              ) : images.length === 0 ? (
                <p className="rounded-md border border-dashed border-border/80 px-3 py-6 text-center text-xs leading-relaxed text-muted-foreground">
                  No images yet. Import one below to start.
                </p>
              ) : (
                images.map((file) => {
                  const active = selected.some((item) => item.id === file.id);
                  return (
                    <button
                      key={file.id}
                      type="button"
                      onClick={() => selectImage(file)}
                      aria-pressed={mode === "edit" || mode === "gif" ? active : active}
                      className={`flex w-full items-center gap-2 rounded-md border p-1.5 text-left transition-colors ${
                        active ? "border-brand/60 bg-brand/[0.07]" : "border-border/60 bg-background/35 hover:border-foreground/20"
                      }`}
                    >
                      <div className="w-14 shrink-0">
                        <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind="image" alt="" />
                      </div>
                      <div className="min-w-0 flex-1">
                        <p className="line-clamp-2 text-[11px] font-medium leading-snug">{file.title}</p>
                        <p className="mt-0.5 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">
                          {file.width && file.height ? `${file.width}×${file.height}` : file.container?.toUpperCase()}
                        </p>
                      </div>
                    </button>
                  );
                })
              )}
            </div>
            <MediaUpload
              className="mt-3"
              compact
              accept="image/*"
              label="Import images"
              description="Copied into the library import folder."
              onUploaded={(files) => {
                const imported = files.filter((file) => fileKind(file) === "image");
                if (imported.length === 0) return;
                if (mode === "edit" || mode === "gif") setSelected([imported[0]]);
                else setSelected((previous) => [...previous, ...imported.filter((file) => !previous.some((item) => item.id === file.id))]);
              }}
            />
          </div>
        </aside>

        <section className="min-w-0 space-y-3" aria-label="Image preview">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="mono-label">Preview</p>
              <p className="mt-1 truncate text-sm font-medium">{sourceTitle}</p>
            </div>
            <Badge variant="outline">
              {mode === "edit" ? "Single edit" : mode === "batch" ? "Batch preset" : mode === "collage" ? "Contact sheet" : "GIF frames"}
            </Badge>
          </div>
          {mode === "edit" || mode === "batch" ? (
            <ImagePreview file={source} watermark={watermarkFile} config={config} />
          ) : mode === "collage" ? (
            <CollagePreview
              files={selected}
              columns={config.columns ?? 3}
              gap={config.gap ?? 8}
              cellSize={config.cellSize ?? 512}
              background={config.background}
            />
          ) : (
            <div className="studio-canvas-checker flex min-h-[280px] items-center justify-center rounded-lg border border-border/80 p-3">
              {source ? (
                <img
                  src={libraryStreamUrl(source.id)}
                  alt={`Animated preview of ${source.title}`}
                  className="max-h-[62vh] max-w-full object-contain"
                />
              ) : (
                <p className="text-sm text-muted-foreground">Choose an animated GIF from the image bin.</p>
              )}
            </div>
          )}
          {mode === "collage" && selected.length < 2 && (
            <p className="text-xs leading-relaxed text-muted-foreground">
              A contact sheet works best with two or more images. One image is allowed.
            </p>
          )}
          {mode === "gif" && (
            <p className="text-xs leading-relaxed text-muted-foreground">
              GIF frames are extracted from the first image in the bin. The preview shows the animation; the export writes separate images.
            </p>
          )}
        </section>

        <aside className="space-y-3" aria-label="Image settings">
          {showEditSections && (
            <>
              <Section title="Transform" icon={SlidersHorizontal}>
                <div className="grid grid-cols-2 gap-3">
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-rotate`} className="text-[11px]">
                      Rotate
                    </Label>
                    <Select value={String(config.rotate)} onValueChange={(value) => update({ rotate: Number(value) })}>
                      <SelectTrigger id={`${ids}-rotate`} className="h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {[0, 90, 180, 270].map((degree) => (
                          <SelectItem key={degree} value={String(degree)}>
                            {degree}°
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="flex items-end gap-3">
                    <label className="flex items-center gap-2 text-[11px]">
                      <Switch checked={config.flipHorizontal} onCheckedChange={(checked) => update({ flipHorizontal: checked })} /> Flip H
                    </label>
                    <label className="flex items-center gap-2 text-[11px]">
                      <Switch checked={config.flipVertical} onCheckedChange={(checked) => update({ flipVertical: checked })} /> Flip V
                    </label>
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-3">
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-width`} className="text-[11px]">
                      Width
                    </Label>
                    <Input
                      id={`${ids}-width`}
                      type="number"
                      min={1}
                      value={config.width ?? ""}
                      onChange={(event) => update({ width: event.target.value ? Number(event.target.value) : undefined })}
                      placeholder="Original"
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-height`} className="text-[11px]">
                      Height
                    </Label>
                    <Input
                      id={`${ids}-height`}
                      type="number"
                      min={1}
                      value={config.height ?? ""}
                      onChange={(event) => update({ height: event.target.value ? Number(event.target.value) : undefined })}
                      placeholder="Original"
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-percent`} className="text-[11px]">
                      Percent
                    </Label>
                    <Input
                      id={`${ids}-percent`}
                      type="number"
                      min={1}
                      max={1000}
                      value={config.percent ?? ""}
                      onChange={(event) => update({ percent: event.target.value ? Number(event.target.value) : undefined })}
                      placeholder="100"
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-fit`} className="text-[11px]">
                      Fit mode
                    </Label>
                    <Select value={config.resizeMode} onValueChange={(value) => update({ resizeMode: value as ImageConfig["resizeMode"] })}>
                      <SelectTrigger id={`${ids}-fit`} className="h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="fit">Contain</SelectItem>
                        <SelectItem value="fill">Cover / crop</SelectItem>
                        <SelectItem value="stretch">Stretch</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </div>
                <div className="flex items-start justify-between gap-3 rounded-md border border-border/60 bg-background/30 p-2.5">
                  <div>
                    <Label htmlFor={`${ids}-crop`} className="text-[11px]">
                      Crop
                    </Label>
                    <p className="mt-0.5 text-[10px] leading-relaxed text-muted-foreground">
                      Normalized crop box: 0,0 starts at the top left.
                    </p>
                  </div>
                  <Switch
                    id={`${ids}-crop`}
                    checked={Boolean(config.crop)}
                    onCheckedChange={(checked) => update({ crop: checked ? { x: 0, y: 0, width: 1, height: 1 } : undefined })}
                  />
                </div>
                {config.crop && (
                  <div className="grid grid-cols-4 gap-2">
                    {(["x", "y", "width", "height"] as const).map((key) => (
                      <div key={key} className="space-y-1">
                        <Label htmlFor={`${ids}-crop-${key}`} className="text-[10px] uppercase">
                          {key}
                        </Label>
                        <Input
                          id={`${ids}-crop-${key}`}
                          type="number"
                          min={0}
                          max={1}
                          step={0.01}
                          value={config.crop?.[key] ?? 0}
                          onChange={(event) => config.crop && update({ crop: { ...config.crop, [key]: Number(event.target.value) } })}
                          className="h-8 text-xs"
                        />
                      </div>
                    ))}
                  </div>
                )}
              </Section>

              <Section title="Color and detail" icon={Wand2}>
                {(
                  [
                    ["brightness", "Brightness", -100, 100, 1],
                    ["contrast", "Contrast", 0.1, 2.5, 0.05],
                    ["saturation", "Saturation", 0, 2.5, 0.05],
                    ["blur", "Blur", 0, 30, 0.5],
                    ["sharpen", "Sharpen", 0, 8, 0.2],
                  ] as const
                ).map(([key, label, min, max, step]) => (
                  <div key={key} className="space-y-1">
                    <Label htmlFor={`${ids}-${key}`} className="text-[11px]">
                      {label} ({Number(config[key]).toFixed(key === "brightness" ? 0 : 2)})
                    </Label>
                    <input
                      id={`${ids}-${key}`}
                      type="range"
                      min={min}
                      max={max}
                      step={step}
                      value={Number(config[key])}
                      onChange={(event) => update({ [key]: Number(event.target.value) } as Partial<ImageConfig>)}
                      className="w-full accent-[hsl(var(--brand))]"
                    />
                  </div>
                ))}
                <div className="flex gap-4">
                  <label className="flex items-center gap-2 text-[11px]">
                    <Switch checked={config.grayscale} onCheckedChange={(checked) => update({ grayscale: checked })} /> Grayscale
                  </label>
                  <label className="flex items-center gap-2 text-[11px]">
                    <Switch checked={config.sepia} onCheckedChange={(checked) => update({ sepia: checked })} /> Sepia
                  </label>
                </div>
                <p className="text-[10px] leading-relaxed text-muted-foreground">
                  The browser preview applies brightness, contrast, saturation, blur, and color modes. Sharpen is applied on export.
                </p>
              </Section>

              <Section title="Frame and background" icon={Layers} initialOpen={false}>
                <div className="grid grid-cols-2 gap-2">
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-border`} className="text-[11px]">
                      Border
                    </Label>
                    <Input
                      id={`${ids}-border`}
                      type="number"
                      min={0}
                      value={config.borderWidth}
                      onChange={(event) => update({ borderWidth: Number(event.target.value) || 0 })}
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-padding`} className="text-[11px]">
                      Padding
                    </Label>
                    <Input
                      id={`${ids}-padding`}
                      type="number"
                      min={0}
                      value={config.padding}
                      onChange={(event) => update({ padding: Number(event.target.value) || 0 })}
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-radius`} className="text-[11px]">
                      Corner radius
                    </Label>
                    <Input
                      id={`${ids}-radius`}
                      type="number"
                      min={0}
                      value={config.cornerRadius}
                      onChange={(event) => update({ cornerRadius: Number(event.target.value) || 0 })}
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-border-color`} className="text-[11px]">
                      Border color
                    </Label>
                    <Input
                      id={`${ids}-border-color`}
                      value={config.borderColor}
                      onChange={(event) => update({ borderColor: event.target.value })}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-background`} className="text-[11px]">
                    Canvas background
                  </Label>
                  <Input
                    id={`${ids}-background`}
                    value={config.background}
                    onChange={(event) => update({ background: event.target.value })}
                    placeholder="#000000 or transparent"
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </Section>
            </>
          )}

          {mode === "collage" && (
            <Section title="Contact sheet" icon={Images}>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-columns`} className="text-[11px]">
                    Columns
                  </Label>
                  <Input
                    id={`${ids}-columns`}
                    type="number"
                    min={1}
                    max={12}
                    value={config.columns ?? 3}
                    onChange={(event) => update({ columns: Number(event.target.value) || 1 })}
                    className="h-8 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-gap`} className="text-[11px]">
                    Gap
                  </Label>
                  <Input
                    id={`${ids}-gap`}
                    type="number"
                    min={0}
                    max={256}
                    value={config.gap ?? 8}
                    onChange={(event) => update({ gap: Number(event.target.value) || 0 })}
                    className="h-8 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-cell`} className="text-[11px]">
                    Cell size
                  </Label>
                  <Input
                    id={`${ids}-cell`}
                    type="number"
                    min={64}
                    max={4096}
                    value={config.cellSize ?? 512}
                    onChange={(event) => update({ cellSize: Number(event.target.value) || 512 })}
                    className="h-8 text-xs"
                  />
                </div>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-collage-background`} className="text-[11px]">
                  Background
                </Label>
                <Input
                  id={`${ids}-collage-background`}
                  value={config.background}
                  onChange={(event) => update({ background: event.target.value })}
                  placeholder="#141414"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <p className="text-[10px] leading-relaxed text-muted-foreground">
                Each image is scaled to fit one square cell. The sheet is exported as a single image.
              </p>
            </Section>
          )}

          {mode === "gif" && (
            <Section title="GIF frames" icon={Images}>
              <div className="grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-gif-max`} className="text-[11px]">
                    Maximum frames (0 = all)
                  </Label>
                  <Input
                    id={`${ids}-gif-max`}
                    type="number"
                    min={0}
                    max={10000}
                    value={config.maxFrames ?? 0}
                    onChange={(event) => update({ maxFrames: Number(event.target.value) || 0 })}
                    className="h-8 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-gif-bg`} className="text-[11px]">
                    Frame background
                  </Label>
                  <Input
                    id={`${ids}-gif-bg`}
                    value={config.background}
                    onChange={(event) => update({ background: event.target.value })}
                    placeholder="#ffffff"
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </div>
              <p className="text-[10px] leading-relaxed text-muted-foreground">
                Frames are written to the output folder as individual images and added to the library.
              </p>
            </Section>
          )}

          {showTextSections && (
            <>
              <Section title="Text overlays" icon={Plus} initialOpen={config.texts.length > 0}>
                <div className="flex justify-end">
                  <Button type="button" variant="outline" size="sm" onClick={addText}>
                    <Plus /> Add text
                  </Button>
                </div>
                {config.texts.length === 0 ? (
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    No text overlays. Add one for titles, captions, or lower thirds.
                  </p>
                ) : (
                  <div className="space-y-3">
                    {config.texts.map((text, index) => (
                      <div
                        key={`${index}-${text.text.slice(0, 8)}`}
                        className="space-y-2 rounded-md border border-border/60 bg-background/40 p-2.5"
                      >
                        <div className="flex items-start justify-between gap-2">
                          <Textarea
                            id={`${ids}-text-${index}`}
                            value={text.text}
                            onChange={(event) => updateText(index, { text: event.target.value })}
                            rows={2}
                            className="min-h-[52px] text-xs"
                            aria-label={`Text overlay ${index + 1}`}
                          />
                          <Button
                            type="button"
                            variant="ghost"
                            size="iconSm"
                            onClick={() => removeText(index)}
                            aria-label={`Remove text overlay ${index + 1}`}
                          >
                            <Trash2 />
                          </Button>
                        </div>
                        <div className="grid grid-cols-3 gap-2">
                          <div className="space-y-1">
                            <Label className="text-[10px]">X (0-1)</Label>
                            <Input
                              aria-label="X (0-1)"
                              type="number"
                              min={0}
                              max={1}
                              step={0.01}
                              value={text.x}
                              onChange={(event) => updateText(index, { x: Number(event.target.value) })}
                              className="h-7 text-xs"
                            />
                          </div>
                          <div className="space-y-1">
                            <Label className="text-[10px]">Y (0-1)</Label>
                            <Input
                              aria-label="Y (0-1)"
                              type="number"
                              min={0}
                              max={1}
                              step={0.01}
                              value={text.y}
                              onChange={(event) => updateText(index, { y: Number(event.target.value) })}
                              className="h-7 text-xs"
                            />
                          </div>
                          <div className="space-y-1">
                            <Label className="text-[10px]">Size</Label>
                            <Input
                              aria-label="Size"
                              type="number"
                              min={4}
                              max={400}
                              value={text.size}
                              onChange={(event) => updateText(index, { size: Number(event.target.value) })}
                              className="h-7 text-xs"
                            />
                          </div>
                          <div className="space-y-1">
                            <Label className="text-[10px]">Color</Label>
                            <Input
                              aria-label="Color"
                              value={text.color}
                              onChange={(event) => updateText(index, { color: event.target.value })}
                              className="h-7 font-mono text-[10px]"
                            />
                          </div>
                          <div className="space-y-1">
                            <Label className="text-[10px]">Font</Label>
                            <Select
                              value={text.font}
                              onValueChange={(value) => updateText(index, { font: value as ImageTextConfig["font"] })}
                            >
                              <SelectTrigger className="h-7 text-xs" aria-label="Font">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="sans">Sans</SelectItem>
                                <SelectItem value="serif">Serif</SelectItem>
                                <SelectItem value="mono">Mono</SelectItem>
                              </SelectContent>
                            </Select>
                          </div>
                          <div className="space-y-1">
                            <Label className="text-[10px]">Align</Label>
                            <Select
                              value={text.align}
                              onValueChange={(value) => updateText(index, { align: value as ImageTextConfig["align"] })}
                            >
                              <SelectTrigger className="h-7 text-xs" aria-label="Align">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="left">Left</SelectItem>
                                <SelectItem value="center">Center</SelectItem>
                                <SelectItem value="right">Right</SelectItem>
                              </SelectContent>
                            </Select>
                          </div>
                          <div className="space-y-1">
                            <Label className="text-[10px]">Opacity</Label>
                            <Input
                              aria-label="Opacity"
                              type="number"
                              min={0}
                              max={1}
                              step={0.05}
                              value={text.opacity ?? 1}
                              onChange={(event) => updateText(index, { opacity: Number(event.target.value) })}
                              className="h-7 text-xs"
                            />
                          </div>
                          <div className="space-y-1 col-span-2">
                            <Label className="text-[10px]">Background (optional)</Label>
                            <Input
                              aria-label="Background (optional)"
                              value={text.background ?? ""}
                              onChange={(event) => updateText(index, { background: event.target.value })}
                              placeholder="transparent"
                              className="h-7 font-mono text-[10px]"
                            />
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </Section>

              <Section title="Image watermark" icon={ImageIcon} initialOpen={Boolean(config.watermark)}>
                <div className="flex flex-wrap items-center gap-2">
                  <Button type="button" variant="outline" size="sm" onClick={() => setWatermarkPickerOpen(true)}>
                    <ImageIcon /> {config.watermark ? "Change watermark" : "Choose watermark"}
                  </Button>
                  {config.watermark && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        update({ watermark: undefined });
                        setWatermarkFile(null);
                      }}
                    >
                      Remove
                    </Button>
                  )}
                </div>
                <p className="line-clamp-1 text-[11px] text-muted-foreground">
                  {watermarkFile?.title || config.watermark?.fileId || "No watermark image chosen."}
                </p>
                {config.watermark && (
                  <div className="grid grid-cols-2 gap-2">
                    <div className="space-y-1">
                      <Label className="text-[10px]">X (0-1)</Label>
                      <Input
                        aria-label="X (0-1)"
                        type="number"
                        min={0}
                        max={1}
                        step={0.01}
                        value={config.watermark.x}
                        onChange={(event) => update({ watermark: { ...config.watermark!, x: Number(event.target.value) } })}
                        className="h-7 text-xs"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Y (0-1)</Label>
                      <Input
                        aria-label="Y (0-1)"
                        type="number"
                        min={0}
                        max={1}
                        step={0.01}
                        value={config.watermark.y}
                        onChange={(event) => update({ watermark: { ...config.watermark!, y: Number(event.target.value) } })}
                        className="h-7 text-xs"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Width (0-1)</Label>
                      <Input
                        aria-label="Width (0-1)"
                        type="number"
                        min={0.01}
                        max={1}
                        step={0.01}
                        value={config.watermark.width}
                        onChange={(event) => update({ watermark: { ...config.watermark!, width: Number(event.target.value) } })}
                        className="h-7 text-xs"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Opacity</Label>
                      <Input
                        aria-label="Opacity"
                        type="number"
                        min={0}
                        max={1}
                        step={0.05}
                        value={config.watermark.opacity ?? 1}
                        onChange={(event) => update({ watermark: { ...config.watermark!, opacity: Number(event.target.value) } })}
                        className="h-7 text-xs"
                      />
                    </div>
                  </div>
                )}
              </Section>
            </>
          )}

          <Section title="Output" icon={SlidersHorizontal}>
            <div className="grid grid-cols-2 gap-2">
              <div className="space-y-1">
                <Label htmlFor={`${ids}-output-format`} className="text-[11px]">
                  Format
                </Label>
                <Select value={outputFormat} onValueChange={(value) => update({ outputFormat: value })}>
                  <SelectTrigger id={`${ids}-output-format`} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {OUTPUT_FORMATS.map((format) => (
                      <SelectItem key={format} value={format}>
                        {format.toUpperCase()}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-quality`} className="text-[11px]">
                  Quality
                </Label>
                <Input
                  id={`${ids}-quality`}
                  type="number"
                  min={1}
                  max={100}
                  value={config.quality}
                  onChange={(event) => update({ quality: Number(event.target.value) || 88 })}
                  className="h-8 text-xs"
                />
              </div>
              {mode === "batch" && (
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-suffix`} className="text-[11px]">
                    Name suffix
                  </Label>
                  <Input
                    id={`${ids}-suffix`}
                    value={config.nameSuffix ?? ""}
                    onChange={(event) => update({ nameSuffix: event.target.value })}
                    placeholder="e.g. -web"
                    className="h-8 text-xs"
                  />
                </div>
              )}
            </div>
            <label className="flex items-start justify-between gap-3 rounded-md border border-border/60 bg-background/30 p-2.5">
              <span>
                <span className="block text-[11px] font-medium">Keep source metadata</span>
                <span className="mt-0.5 block text-[10px] leading-relaxed text-muted-foreground">
                  Best effort for JPEG, PNG, WebP, and TIFF output. Other formats strip metadata.
                </span>
              </span>
              <Switch
                checked={config.keepMetadata}
                onCheckedChange={(checked) => update({ keepMetadata: checked })}
                aria-label="Keep source metadata"
              />
            </label>
            <div className="space-y-2 border-t border-border/60 pt-3">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <p className="mono-label">Output folder</p>
                  <p className="mt-1 break-all font-mono text-[10px] leading-relaxed text-muted-foreground">
                    {outputBase} / {outputDirectory}
                  </p>
                </div>
                <Button type="button" variant="outline" size="sm" onClick={() => setFolderPickerOpen(true)}>
                  Change
                </Button>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-outdir`} className="text-[11px]">
                  Subfolder
                </Label>
                <Input
                  id={`${ids}-outdir`}
                  value={outputDirectory}
                  onChange={(event) => setOutputDirectory(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
            </div>
          </Section>

          <Button
            type="button"
            variant="brand"
            className="w-full"
            onClick={() => void exportJob()}
            disabled={busy || selected.length === 0}
          >
            {busy ? <Loader2 className="animate-spin" /> : <Wand2 />}
            {mode === "gif"
              ? "Queue GIF frame extraction"
              : mode === "collage"
                ? "Queue contact sheet"
                : mode === "batch"
                  ? "Queue image batch"
                  : "Queue image edit"}
          </Button>
        </aside>
      </div>

      <div className="mt-8">
        <StudioQueue limit={4} showViewAll />
      </div>

      <LibraryPickerDialog
        open={watermarkPickerOpen}
        onOpenChange={setWatermarkPickerOpen}
        onSelect={(files) => {
          const file = files[0];
          if (!file) return;
          setWatermarkFile(file);
          update({ watermark: { fileId: file.id, x: 0.7, y: 0.1, width: 0.2, opacity: 0.8 } });
        }}
        kind="image"
        title="Choose a watermark image"
      />
      <FolderPickerDialog
        open={folderPickerOpen}
        onOpenChange={setFolderPickerOpen}
        value={outputRoot}
        onChange={(path) => setOutputRoot(path ?? "")}
        defaultRoot={settings?.downloads.directory}
      />
    </div>
  );
}
