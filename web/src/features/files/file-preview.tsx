import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { Download, ExternalLink, FileQuestion, FileText, FolderInput, Pencil, Trash2 } from "lucide-react";
import Image from "next/image";
import { useState } from "react";
import { Dialog, Loading } from "@/components/workspace";
import { VideoPlayer } from "@/features/media/media-player";
import { fetchResponse, RequestError } from "@/lib/api-client";
import { transferUrl, type FileEntry } from "./api";

function PreviewError({ retry }: { retry?: () => void }) {
  const tr = useTranslation();
  return (
    <div className="empty compact" role="alert">
      <FileQuestion size={28} />
      <p>{tr("无法预览此文件，可下载原文件查看。")}</p>
      {retry && <button className="btn" onClick={retry}>{tr("重试")}</button>}
    </div>
  );
}

export function useTextPreview(src: string, version?: number) {
  return useQuery({
    queryKey: ["text-preview", src, version],
    queryFn: async ({ signal }) => {
      const response = await fetchResponse(src, { signal });
      if (response.headers.get("content-type")?.split(";")[0] !== "text/plain") {
        throw new Error("Unexpected text preview response");
      }
      return {
        text: await response.text(),
        truncated: response.headers.get("x-preview-truncated") === "1",
        before: response.headers.get("x-preview-before"),
      };
    },
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
  });
}

export function TextPreview({ query, name, newestFirst }: {
  query: ReturnType<typeof useTextPreview>;
  name: string;
  newestFirst?: boolean;
}) {
  const tr = useTranslation();
  if (query.isPending) return <Loading />;
  if (query.isError) {
    const unsupported = query.error instanceof RequestError && query.error.status === 415;
    return <PreviewError retry={unsupported ? undefined : () => query.refetch()} />;
  }
  if (!query.data.text) {
    return (
      <div className="empty compact" role="status">
        <FileText size={28} />
        <p>{tr("此文件为空")}</p>
      </div>
    );
  }
  return (
    <div className="file-preview-text">
      {query.data.truncated && <p role="status">{tr("仅显示文件开头的部分内容，下载原文件可查看全文。")}</p>}
      <pre tabIndex={0} aria-label={name}>
        {newestFirst ? query.data.text.trimEnd().split("\n").reverse().join("\n\n") : query.data.text}
      </pre>
    </div>
  );
}

function FileTextPreview({ src, name }: { src: string; name: string }) {
  const query = useTextPreview(src);
  return <TextPreview query={query} name={name} />;
}

export function FilePreview({
  file,
  bucket,
  close,
  onRename,
  onMove,
  onDelete,
}: {
  file: FileEntry;
  bucket: string;
  close: () => void;
  onRename?: () => void;
  onMove?: () => void;
  onDelete?: () => void;
}) {
  const tr = useTranslation();
  const [status, setStatus] = useState<"loading" | "ready" | "error">("loading");
  const original = transferUrl(bucket, file.path);
  const src = original + "?preview=1";
  const video = Boolean(file.previewType?.startsWith("video/"));
  const pdf = file.previewType === "application/pdf";

  return (
    <Dialog title={file.name} className="file-preview-dialog" busy={false} close={close}>
      {video ? (
        <VideoPlayer
          key={src}
          src={src}
          tracksUrl={original + "?preview=tracks"}
          streamsUrl={original + "?preview=streams"}
          hlsUrl={(quality) => original + "?preview=hls&quality=" + encodeURIComponent(quality)}
          title={file.name}
          missingMessage="文件已不存在，请刷新目录。"
        />
      ) : (
        <div className={pdf ? "file-preview-stage pdf" : "file-preview-stage"}>
          {!file.previewType ? (
            <FileTextPreview src={src} name={file.name} />
          ) : status === "error" ? (
            <PreviewError retry={() => setStatus("loading")} />
          ) : pdf ? (
            <>
              <iframe
                key={src}
                className="file-preview-pdf"
                src={src}
                title={file.name}
                onLoad={() => setStatus("ready")}
                onError={() => setStatus("error")}
              />
              {status === "loading" && <Loading />}
            </>
          ) : (
            <>
              <Image unoptimized fill loading="eager" sizes="90vw" src={src} alt={file.name}
                     onLoad={() => setStatus("ready")} onError={() => setStatus("error")} />
              {status === "loading" && <Loading />}
            </>
          )}
        </div>
      )}
      <div className="actions">
        {onRename && (
          <button type="button" className="btn" onClick={onRename}>
            <Pencil size={16} />{tr("重命名")}
          </button>
        )}
        {onMove && (
          <button type="button" className="btn" onClick={onMove}>
            <FolderInput size={16} />{tr("移动到")}
          </button>
        )}
        {onDelete && (
          <button type="button" className="btn" onClick={onDelete}>
            <Trash2 size={16} />{tr("删除")}
          </button>
        )}
        {pdf && (
          <a className="btn" href={src} target="_blank" rel="noopener noreferrer">
            <ExternalLink size={16} />{tr("在新标签页打开")}
          </a>
        )}
        <a className="btn" href={original} download={file.name}><Download size={16} />{tr("下载原文件")}</a>
      </div>
    </Dialog>
  );
}
