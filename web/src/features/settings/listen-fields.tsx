import { useTranslation } from "@/i18n/provider";

export type ListenAddress = { ip: string; port: number };

export function readAddress(data: FormData): ListenAddress {
  return { ip: String(data.get("ip")).trim(), port: Number(data.get("port")) };
}

export function formatAddress({ ip, port }: ListenAddress) {
  return ip.includes(":") ? `[${ip}]:${port}` : `${ip}:${port}`;
}

export function ListenFields({ address }: { address: ListenAddress }) {
  const tr = useTranslation();
  return (
    <div>
      <div className="listen-fields">
        <label>
          {tr("监听 IP")}
          <input name="ip" defaultValue={address.ip} autoComplete="off" spellCheck={false} required />
        </label>
        <label>
          {tr("端口")}
          <input name="port" type="number" min={1} max={65535} defaultValue={address.port} required />
        </label>
      </div>
      <small>{tr("127.0.0.1 仅限本机访问。使用局域网 IP 可让其他设备连接，请只在可信网络中使用。")}</small>
      <small>{tr("保存后，Fily 将重启监听服务并自动跳转。")}</small>
    </div>
  );
}
