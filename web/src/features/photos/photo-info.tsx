import { useTranslation } from "@/i18n/provider";
import { formatBytes } from "@/lib/format";
import type { GPSCoordinate, Photo } from "./api";

function coordinate(value: GPSCoordinate | undefined, directions: string) {
  if (!value) return "";
  const direction = String.fromCharCode(value.Orientation);
  if (!directions.includes(direction)) return "";
  const degrees = value.Degrees + value.Minutes / 60 + value.Seconds / 3600;
  return Number.isFinite(degrees) ? `${degrees.toFixed(5)}° ${direction}` : "";
}

function InfoGroup({ title, rows }: { title: string; rows: [string, string | undefined][] }) {
  const available = rows.filter(([, value]) => value);
  if (!available.length) return null;
  return (
    <section>
      <h3>{title}</h3>
      <dl>{available.map(([label, value]) => (
        <div key={label}><dt>{label}</dt><dd>{value}</dd></div>
      ))}</dl>
    </section>
  );
}

function formatDecimal(value: number, digits = 2) {
  return String(Number(value.toFixed(digits)));
}

const exposureProgramLabels = {
  Manual: "手动",
  Normal: "正常程序",
  "Aperture priority": "光圈优先",
  "Shutter priority": "快门优先",
  Creative: "创意程序",
  Action: "动作程序",
  Portrait: "人像模式",
  Landscape: "风景模式",
} as const;

export function PhotoInfo({ photo }: { photo: Photo }) {
  const tr = useTranslation();
  const gps = photo.gpsInfo;
  const lat = coordinate(gps?.Latitude, "NS");
  const lon = coordinate(gps?.Longitude, "EW");
  const capture = photo.time && !photo.time.startsWith("0001-")
    ? photo.time.replace("T", " ").replace(/\.\d+/, "").replace(/([+-]\d\d:\d\d)$/, " $1")
    : "";
  const location = [photo.country, photo.province, photo.city].filter(Boolean).join(" · ");
  const aperture = photo.fNumber && photo.fNumber > 0 ? `f/${formatDecimal(photo.fNumber, 2)}` : "";
  const iso = photo.iso && photo.iso > 0 ? String(photo.iso) : "";
  const focal = photo.focalLength && photo.focalLength > 0
    ? (photo.focalLength35mm && photo.focalLength35mm > 0
      ? `${formatDecimal(photo.focalLength, 1)} mm (${tr("等效 {0} mm", photo.focalLength35mm)})`
      : `${formatDecimal(photo.focalLength, 1)} mm`)
    : (photo.focalLength35mm && photo.focalLength35mm > 0 ? tr("等效 {0} mm", photo.focalLength35mm) : "");
  const programKey = photo.exposureProgram && photo.exposureProgram in exposureProgramLabels
    ? exposureProgramLabels[photo.exposureProgram as keyof typeof exposureProgramLabels]
    : undefined;
  const program = programKey ? tr(programKey) : (photo.exposureProgram ?? "");
  return (
    <aside className="photo-info" id="photo-info" aria-label={tr("照片信息")}>
      <InfoGroup title={tr("拍摄信息")} rows={[
        [tr("拍摄时间"), capture], [tr("设备"), [photo.make, photo.model].filter(Boolean).join(" · ")],
        [tr("镜头"), photo.lensModel || photo.lensMake],
        [tr("光圈"), aperture],
        [tr("曝光时间"), photo.exposureTime && photo.exposureTime + tr(" 秒")],
        ["ISO", iso],
        [tr("焦距"), focal],
        [tr("曝光程序"), program],
      ]} />
      <InfoGroup title={tr("位置")} rows={[
        [tr("拍摄地点"), location], [tr("坐标"), lat && lon ? `${lat}, ${lon}` : ""],
        [tr("海拔"), lat && lon && gps && Number.isFinite(gps.Altitude) ? tr("{0} 米", gps.Altitude) : ""],
      ]} />
      <InfoGroup title={tr("文件")} rows={[
        [tr("存储桶"), photo.bucketName],
        [tr("格式"), [photo.fileName.split(".").slice(1).pop()?.toUpperCase(), photo.live ? tr("实况照片") : ""].filter(Boolean).join(" · ")],
        [tr("尺寸"), photo.width && photo.height ? `${photo.width} × ${photo.height}` : ""],
        [tr("大小"), photo.fileSize ? formatBytes(photo.fileSize) : ""], [tr("路径"), photo.filePath],
      ]} />
    </aside>
  );
}
