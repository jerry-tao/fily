"use client";

import { useTranslation } from "@/i18n/provider";
import { Cpu, HardDrive, MemoryStick } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { formatBytes } from "@/lib/format";

type SystemStats = {
  cpuModel: string;
  logicalCpus: number;
  cpuPercent: number | null;
  memory: { total: number; available: number } | null;
  disks: { mountpoint: string; total: number; used: number; free: number }[] | null;
};

function Usage({ label, percent, children }: {
  label: ReactNode;
  percent: number | null;
  children: ReactNode;
}) {
  const tr = useTranslation();
  return (
    <div className="system-usage">
      <strong>{label}</strong>
      <b>{percent === null ? tr("暂不可用") : `${percent.toFixed(1)}%`}</b>
      {percent !== null && (
        <span className="usage-track" aria-hidden="true">
          <i style={{ width: `${percent}%` }} />
        </span>
      )}
      <div className="system-details">{children}</div>
    </div>
  );
}

function SystemReadings({ stats }: { stats: SystemStats }) {
  const tr = useTranslation();
  const { cpuModel, logicalCpus, cpuPercent, memory, disks } = stats;
  return (
    <div className="system-readings">
      <Usage label={<><Cpu size={17} />CPU</>} percent={cpuPercent}>
        {cpuModel && <span>{cpuModel}</span>}
        <span>{tr("{0} 个逻辑核心", logicalCpus)}</span>
      </Usage>
      <Usage
        label={<><MemoryStick size={17} />{tr("内存")}</>}
        percent={memory && (1 - memory.available / memory.total) * 100}
      >
        {memory && (
          <>
            <span>{tr("已用 ")}{formatBytes(memory.total - memory.available)}</span>
            <span>{tr("可用 ")}{formatBytes(memory.available)}</span>
            <span>{tr("共 ")}{formatBytes(memory.total)}</span>
          </>
        )}
      </Usage>
      <section className="system-disks">
        <h3><HardDrive size={17} />{tr("磁盘（打开时读取）")}</h3>
        {disks?.length ? disks.map(({ mountpoint, total, used, free }) => (
          <Usage key={mountpoint} label={mountpoint === "/" ? tr("系统盘 /") : mountpoint} percent={100 * used / total}>
            <span>{tr("已用 ")}{formatBytes(used)}</span>
            <span>{tr("空闲 ")}{formatBytes(free)}</span>
            <span>{tr("共 ")}{formatBytes(total)}</span>
          </Usage>
        )) : <p>{tr("暂无可用的磁盘信息")}</p>}
      </section>
    </div>
  );
}

export function SystemInfoDialog({ close }: { close: () => void }) {
  const tr = useTranslation();
  const [reading, setReading] = useState<{ stats: SystemStats; time: Date } | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const stream = new EventSource("/api/system/stats");
    stream.onmessage = (event) => {
      try {
        const stats: SystemStats = JSON.parse(event.data);
        setReading({ stats, time: new Date() });
        setError(null);
      } catch {
        stream.close();
        setError(new Error("无法读取系统信息"));
      }
    };
    stream.onerror = () => {
      setError(new Error(stream.readyState === EventSource.CLOSED
        ? "无法连接到 Fily 服务"
        : "连接中断，正在重连…"));
    };
    return () => stream.close();
  }, [attempt]);

  function retry() {
    setReading(null);
    setError(null);
    setAttempt((n) => n + 1);
  }

  return (
    <Dialog title={tr("系统信息")} className="system-info" busy={false} close={close}>
      {error ? <QueryError error={error} retry={retry} /> : reading ? (
        <>
          <SystemReadings stats={reading.stats} />
          <div className="system-live">
            <i className="dot" />
            {tr("Fily 服务 · 实时更新")}
            <time>{reading.time.toLocaleTimeString(tr.locale, { hour12: false })}</time>
          </div>
        </>
      ) : <Loading />}
    </Dialog>
  );
}
