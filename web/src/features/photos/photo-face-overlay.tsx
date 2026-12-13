import { useTranslation } from "@/i18n/provider";
import type { PhotoFace } from "./people-api";

export function PhotoFaceOverlay({ faces, width, height }: {
  faces: PhotoFace[]; width: number; height: number;
}) {
  const tr = useTranslation();
  // Match the still's centered object-fit: contain rectangle inside the zoom canvas.
  return (
    <ul className="photo-face-overlay" aria-label={tr("照片中的人脸")}
        style={{ width: `min(100%, ${100 * width / height}cqh)`, height: `min(100%, ${100 * height / width}cqw)` }}>
      {faces.map(({ id, name, left, top, right, bottom }) => (
        <li key={id} className="photo-face-box" style={{
          left: left / width * 100 + "%", top: top / height * 100 + "%",
          width: (right - left) / width * 100 + "%", height: (bottom - top) / height * 100 + "%",
        }}>
          <span className="photo-face-name" data-right={left + right > width} data-below={top + bottom < height}>
            {name.trim() || tr("待命名")}
          </span>
        </li>
      ))}
    </ul>
  );
}
