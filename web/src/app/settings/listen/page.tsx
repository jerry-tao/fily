"use client";

import { useContext } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { formatAddress, ListenFields, readAddress, type ListenAddress } from "@/features/settings/listen-fields";
import { RestartContext, type RestartTarget } from "@/features/settings/reconnect";
import { useTranslation } from "@/i18n/provider";
import { jsonBody, request } from "@/lib/api-client";

const endpoint = "/api/system/listen";
const bundledWorkspace =
  process.env.NEXT_PUBLIC_FILY_STATIC === "1" || process.env.NEXT_PUBLIC_FILY_DESKTOP === "1";
type Addresses = { current: ListenAddress; saved: ListenAddress };

export default function ListenSettings() {
  const tr = useTranslation();
  const reconnect = useContext(RestartContext);
  const queryClient = useQueryClient();
  const addresses = useQuery({
    queryKey: [endpoint],
    queryFn: ({ signal }) => request<Addresses>(endpoint, { signal }),
    staleTime: 0,
  });
  const save = useMutation({
    mutationFn: (address: ListenAddress) => request<{ restart: RestartTarget }>(endpoint, jsonBody("PUT", address)),
    onSuccess: ({ restart }) => {
      if (bundledWorkspace && restart) {
        reconnect(restart);
      } else {
        void queryClient.invalidateQueries({ queryKey: [endpoint] });
      }
    },
  });

  if (addresses.isPending) return <Loading />;
  if (addresses.isError) return <QueryError error={addresses.error} retry={() => void addresses.refetch()} />;
  const { current, saved } = addresses.data;
  const temporary = formatAddress(current) !== formatAddress(saved);

  return (
    <>
      <PageHeading title={tr("监听地址")} description={tr("设置工作空间和 WebDAV 共用的 IP 和端口。")} />
      <form
        className="panel form settings-body listen-settings"
        onChange={() => save.reset()}
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate(readAddress(new FormData(event.currentTarget)));
        }}
      >
        <p>{tr("当前监听地址")} <code>{formatAddress(current)}</code></p>
        {temporary && (
          <p className="listen-temporary" role="status">
            {tr("已保存的地址 {0} 不可用，当前使用临时地址。", formatAddress(saved))}
          </p>
        )}
        <fieldset disabled={save.isPending}>
          <ListenFields key={formatAddress(saved)} address={saved} />
          {save.isError && <p className="error-text" role="alert">{tr.message(save.error.message)}</p>}
          <div className="inline-actions">
            <button className="btn primary" type="submit">{save.isPending ? tr("正在保存…") : tr("保存并重启")}</button>
          </div>
        </fieldset>
      </form>
    </>
  );
}
