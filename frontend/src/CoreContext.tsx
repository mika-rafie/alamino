import { createContext, use, type ReactNode } from "react";

import type { Core } from "./core";

const CoreContext = createContext<Core | null>(null);

interface CoreProviderProps {
  core: Core;
  children: ReactNode;
}

export function CoreProvider({ core, children }: CoreProviderProps) {
  return <CoreContext value={core}>{children}</CoreContext>;
}

/** The Go side, as a screen sees it. */
export function useCore(): Core {
  const core = use(CoreContext);
  if (core === null) {
    throw new Error("useCore is used outside a CoreProvider");
  }
  return core;
}
