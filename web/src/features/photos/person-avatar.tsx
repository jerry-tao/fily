import Image from "next/image";
import { UserRound } from "lucide-react";
import { peopleBase as base } from "./people-api";

export function Avatar({ id }: { id: number }) {
  return id ? (
    <Image unoptimized width={112} height={112} src={base + "/avatar/" + id} alt="人物头像" />
  ) : (
    <UserRound aria-label="尚无头像" size={40} />
  );
}
