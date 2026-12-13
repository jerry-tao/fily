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

export function PhotoInfo({ photo }: { photo: Photo }) {
  const tr = useTranslation();
  const gps = photo.gpsInfo;
  const lat = coordinate(gps?.Latitude, "NS");
  const lon = coordinate(gps?.Longitude, "EW");
  const capture = photo.time && !photo.time.startsWith("0001-")
    ? photo.time.replace("T", " ").replace(/\.\d+/, "").replace(/([+-]\d\d:\d\d)$/, " $1")
    : "";
  const location = [photo.country, photo.province, photo.city].filter(Boolean).join(" · ");
  return (
    <aside className="photo-info" id="photo-info" aria-label={tr("照片信息")}>
      <InfoGroup title={tr("拍摄信息")} rows={[
        [tr("拍摄时间"), capture], [tr("设备"), [photo.make, photo.model].filter(Boolean).join(" · ")],
        [tr("镜头"), photo.lensModel || photo.lensMake], [tr("曝光时间"), photo.exposureTime && photo.exposureTime + tr(" 秒")],
        [tr("曝光程序"), photo.exposureProgram],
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
