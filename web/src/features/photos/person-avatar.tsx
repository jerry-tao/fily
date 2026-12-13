import { useTranslation } from "@/i18n/provider";
import Image from "next/image";
import { UserRound } from "lucide-react";
import { peopleBase as base } from "./people-api";

export function Avatar({ id }: { id: number }) {
  const tr = useTranslation();
  return id ? (
    <Image unoptimized width={112} height={112} src={base + "/avatar/" + id} alt={tr("人物头像")} />
  ) : (
    <UserRound aria-label={tr("尚无头像")} size={40} />
  );
}
