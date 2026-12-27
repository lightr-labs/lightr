"use client";

import { Delete02Icon, Upload04Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRef, useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/utils";

const ALLOWED_TYPES = new Set([
  "image/png",
  "image/jpeg",
  "image/webp",
  "image/gif",
]);
const MAX_BYTES = 2 * 1024 * 1024;

export function resolveMediaSrc(raw?: string | null): string {
  const val = (raw ?? "").trim();
  if (!val) return "";
  if (val.startsWith("/v1/media/")) return `/api/engine${val}`;
  return val;
}

export function MediaAvatar({
  src,
  alt,
  fallback,
  size = "md",
  rounded = "full",
  className,
}: {
  src?: string | null;
  alt: string;
  fallback: string;
  size?: "xs" | "sm" | "md" | "lg";
  rounded?: "full" | "md";
  className?: string;
}) {
  const resolved = resolveMediaSrc(src);
  const [failed, setFailed] = useState(false);

  const dims =
    size === "xs"
      ? "size-5 text-[10px]"
      : size === "sm"
        ? "size-7 text-xs"
        : size === "lg"
          ? "size-14 text-lg"
          : "size-9 text-sm";

  const shape = rounded === "full" ? "rounded-full" : "rounded-md";
  const initials = (fallback.trim().slice(0, 2) || "?").toUpperCase();

  if (resolved && !failed) {
    return (
      /* eslint-disable-next-line @next/next/no-img-element */
      <img
        src={resolved}
        alt={alt}
        onError={() => setFailed(true)}
        className={cn(
          "shrink-0 border border-border/70 bg-muted object-cover",
          dims,
          shape,
          className,
        )}
      />
    );
  }

  return (
    <span
      aria-label={alt}
      className={cn(
        "inline-flex shrink-0 items-center justify-center border border-border/70 bg-muted font-mono font-medium text-muted-foreground select-none",
        dims,
        shape,
        className,
      )}
    >
      {initials}
    </span>
  );
}

export function AvatarPicker({
  label,
  value,
  fallback,
  rounded = "full",
  onUpload,
  onSaveUrl,
  onRemove,
  busy = false,
}: {
  label: string;
  value?: string | null;
  fallback: string;
  rounded?: "full" | "md";
  onUpload: (file: File) => Promise<void>;
  onSaveUrl: (url: string) => Promise<void>;
  onRemove: () => Promise<void>;
  busy?: boolean;
}) {
  const fileRef = useRef<HTMLInputElement | null>(null);
  const [urlDraft, setUrlDraft] = useState(
    value && /^https?:\/\//i.test(value) ? value : "",
  );
  const [uploading, setUploading] = useState(false);

  const handleFile = async (file: File | undefined) => {
    if (!file) return;
    if (!ALLOWED_TYPES.has(file.type)) {
      toast.error("Use PNG, JPEG, WebP, or GIF.");
      return;
    }
    if (file.size > MAX_BYTES) {
      toast.error("Image must be 2 MiB or smaller.");
      return;
    }
    setUploading(true);
    try {
      await onUpload(file);
      setUrlDraft("");
      toast.success("Image uploaded.");
    } catch (err) {
      toast.error(errorMessage(err));
    } finally {
      setUploading(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  };

  const handleUrl = async () => {
    const trimmed = urlDraft.trim();
    if (!trimmed) return;
    if (!/^https?:\/\//i.test(trimmed)) {
      toast.error("URL must start with http:// or https://");
      return;
    }
    try {
      await onSaveUrl(trimmed);
      toast.success("Image URL saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-4">
        <MediaAvatar
          key={value ?? "empty"}
          src={value}
          alt={label}
          fallback={fallback}
          size="lg"
          rounded={rounded}
        />
        <div className="flex flex-wrap items-center gap-2">
          <input
            ref={fileRef}
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            className="hidden"
            onChange={(e) => void handleFile(e.target.files?.[0])}
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            loading={uploading}
            disabled={busy}
            onClick={() => fileRef.current?.click()}
          >
            <HugeiconsIcon
              icon={Upload04Icon}
              data-icon="inline-start"
              strokeWidth={1.75}
            />
            Upload
          </Button>
          {value && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={busy || uploading}
              onClick={() => {
                void onRemove()
                  .then(() => {
                    setUrlDraft("");
                    toast.success("Image removed.");
                  })
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon
                icon={Delete02Icon}
                data-icon="inline-start"
                className="text-destructive"
                strokeWidth={1.75}
              />
              Remove
            </Button>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label className="text-xs text-muted-foreground">Or image URL</Label>
        <div className="flex w-full items-center gap-2">
          <Input
            type="url"
            placeholder="https://example.com/logo.png"
            value={urlDraft}
            onChange={(e) => setUrlDraft(e.target.value)}
            className="h-8 font-mono text-xs"
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={!urlDraft.trim() || busy || uploading}
            onClick={() => void handleUrl()}
          >
            Apply
          </Button>
        </div>
      </div>
    </div>
  );
}
