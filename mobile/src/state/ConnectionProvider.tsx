import AsyncStorage from "@react-native-async-storage/async-storage";
import React, { createContext, useContext, useEffect, useMemo, useState } from "react";

const STORAGE_KEY = "ocd.desktop.baseUrl";
const QUARANTINE_KEY = "ocd.quarantine.dir";

type ConnectionContextValue = {
  baseUrl: string;
  ready: boolean;
  quarantineDir: string;
  setBaseUrl: (value: string) => Promise<void>;
  setQuarantineDir: (value: string) => Promise<void>;
};

const ConnectionContext = createContext<ConnectionContextValue | null>(null);

export function ConnectionProvider({ children }: React.PropsWithChildren) {
  const [baseUrl, setBaseUrlState] = useState("");
  const [ready, setReady] = useState(false);
  const [quarantineDir, setQuarantineDirState] = useState("");

  useEffect(() => {
    Promise.all([AsyncStorage.getItem(STORAGE_KEY), AsyncStorage.getItem(QUARANTINE_KEY)])
      .then(([url, dir]) => { setBaseUrlState(url ?? ""); setQuarantineDirState(dir ?? ""); })
      .finally(() => setReady(true));
  }, []);

  const value = useMemo<ConnectionContextValue>(() => ({
    baseUrl,
    ready,
    quarantineDir,
    setBaseUrl: async (input: string) => {
      const clean = input.trim().replace(/\/+$/, "");
      setBaseUrlState(clean);
      if (clean) await AsyncStorage.setItem(STORAGE_KEY, clean);
      else await AsyncStorage.removeItem(STORAGE_KEY);
    },
    setQuarantineDir: async (input: string) => {
      const clean = input.trim();
      setQuarantineDirState(clean);
      if (clean) await AsyncStorage.setItem(QUARANTINE_KEY, clean);
      else await AsyncStorage.removeItem(QUARANTINE_KEY);
    }
  }), [baseUrl, ready, quarantineDir]);

  return <ConnectionContext.Provider value={value}>{children}</ConnectionContext.Provider>;
}

export function useConnection() {
  const value = useContext(ConnectionContext);
  if (!value) throw new Error("useConnection must be used inside ConnectionProvider");
  return value;
}
