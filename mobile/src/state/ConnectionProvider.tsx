import AsyncStorage from "@react-native-async-storage/async-storage";
import React, { createContext, useContext, useEffect, useMemo, useState } from "react";

const STORAGE_KEY = "ocd.desktop.baseUrl";

type ConnectionContextValue = {
  baseUrl: string;
  ready: boolean;
  setBaseUrl: (value: string) => Promise<void>;
};

const ConnectionContext = createContext<ConnectionContextValue | null>(null);

export function ConnectionProvider({ children }: React.PropsWithChildren) {
  const [baseUrl, setBaseUrlState] = useState("");
  const [ready, setReady] = useState(false);

  useEffect(() => {
    AsyncStorage.getItem(STORAGE_KEY)
      .then(value => setBaseUrlState(value ?? ""))
      .finally(() => setReady(true));
  }, []);

  const value = useMemo<ConnectionContextValue>(() => ({
    baseUrl,
    ready,
    setBaseUrl: async (input: string) => {
      const clean = input.trim().replace(/\/+$/, "");
      setBaseUrlState(clean);
      if (clean) await AsyncStorage.setItem(STORAGE_KEY, clean);
      else await AsyncStorage.removeItem(STORAGE_KEY);
    }
  }), [baseUrl, ready]);

  return <ConnectionContext.Provider value={value}>{children}</ConnectionContext.Provider>;
}

export function useConnection() {
  const value = useContext(ConnectionContext);
  if (!value) throw new Error("useConnection must be used inside ConnectionProvider");
  return value;
}
