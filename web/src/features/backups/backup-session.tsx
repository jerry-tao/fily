"use client";

import { createContext, useContext, useState, type ReactNode } from "react";

const Session = createContext<{
  destinations: Record<number, string>;
  setDestination: (id: number, destination: string) => void;
} | null>(null);

export function BackupSession({ children }: { children: ReactNode }) {
  const [destinations, setDestinations] = useState<Record<number, string>>({});
  function setDestination(id: number, destination: string) {
    setDestinations((previous) => ({ ...previous, [id]: destination }));
  }
  return <Session.Provider value={{ destinations, setDestination }}>{children}</Session.Provider>;
}

export function useBackupDestination(id: number) {
  const session = useContext(Session);
  if (!session) throw new Error("BackupSession is required");
  return {
    destination: session.destinations[id] ?? "",
    setDestination: (destination: string) => session.setDestination(id, destination),
  };
}
