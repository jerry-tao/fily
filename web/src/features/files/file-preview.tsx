import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { Download, FileQuestion, FileText } from "lucide-react";
import Image from "next/image";
import { useState } from "react";
import { Dialog, Loading } from "@/components/workspace";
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

function TextPreview({ src, name }: { src: string; name: string }) {
  const tr = useTranslation();
  const query = useQuery({
    queryKey: ["text-preview", src],
    queryFn: async ({ signal }) => {
      const response = await fetchResponse(src, { signal });
      if (response.headers.get("content-type")?.split(";")[0] !== "text/plain") {
        throw new Error("Unexpected text preview response");
      }
      return {
        text: await response.text(),
        truncated: response.headers.get("x-preview-truncated") === "1",
      };
    },
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
  });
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
      <pre tabIndex={0} aria-label={name}>{query.data.text}</pre>
    </div>
  );
}

export function FilePreview({ file, bucket, close }: { file: FileEntry; bucket: string; close: () => void }) {
  const tr = useTranslation();
  const [status, setStatus] = useState<"loading" | "ready" | "error">("loading");
  const original = transferUrl(bucket, file.path);
  const src = original + "?preview=1";

  return (
    <Dialog title={file.name} className="file-preview-dialog" busy={false} close={close}>
      <div className="file-preview-stage">
        {!file.previewType ? (
          <TextPreview src={src} name={file.name} />
        ) : status === "error" ? (
          <PreviewError retry={() => setStatus("loading")} />
        ) : (
          <>
            {file.previewType.startsWith("video/") ? (
              <video controls playsInline preload="metadata" src={src} aria-label={file.name}
                     onLoadedMetadata={() => setStatus("ready")} onError={() => setStatus("error")} />
            ) : (
              <Image unoptimized fill loading="eager" sizes="90vw" src={src} alt={file.name}
                     onLoad={() => setStatus("ready")} onError={() => setStatus("error")} />
            )}
            {status === "loading" && <Loading />}
          </>
        )}
      </div>
      <div className="actions">
        <a className="btn" href={original} download={file.name}><Download size={16} />{tr("下载原文件")}</a>
      </div>
    </Dialog>
  );
}
