import AsyncStorage from "@react-native-async-storage/async-storage";
import React, { createContext, useContext, useEffect, useMemo, useState } from "react";

const STORAGE_KEY = "ocd.desktop.baseUrl";
const QUARANTINE_KEY = "ocd.quarantine.dir";
const DIRECT_DRIVE_KEY = "ocd.directDrive.uri";

type ConnectionContextValue = {
  baseUrl: string;
  ready: boolean;
  quarantineDir: string;
  directDriveUri: string;
  setDirectDriveUri: (value: string) => Promise<void>;
  setBaseUrl: (value: string) => Promise<void>;
  setQuarantineDir: (value: string) => Promise<void>;
};

const ConnectionContext = createContext<ConnectionContextValue | null>(null);

export function ConnectionProvider({ children }: React.PropsWithChildren) {
  const [baseUrl, setBaseUrlState] = useState("");
  const [ready, setReady] = useState(false);
  const [quarantineDir, setQuarantineDirState] = useState("");
  const [directDriveUri, setDirectDriveUriState] = useState("");

  useEffect(() => {
    Promise.all([AsyncStorage.getItem(STORAGE_KEY), AsyncStorage.getItem(QUARANTINE_KEY), AsyncStorage.getItem(DIRECT_DRIVE_KEY)])
      .then(([url, dir, drive]) => { setBaseUrlState(url ?? ""); setQuarantineDirState(dir ?? ""); setDirectDriveUriState(drive ?? ""); })
      .finally(() => setReady(true));
  }, []);

  const value = useMemo<ConnectionContextValue>(() => ({
    baseUrl,
    ready,
    quarantineDir,
    directDriveUri,
    setDirectDriveUri: async (input: string) => {
      const clean = input.trim();
      setDirectDriveUriState(clean);
      if (clean) await AsyncStorage.setItem(DIRECT_DRIVE_KEY, clean);
      else await AsyncStorage.removeItem(DIRECT_DRIVE_KEY);
    },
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
  }), [baseUrl, ready, quarantineDir, directDriveUri]);

  return <ConnectionContext.Provider value={value}>{children}</ConnectionContext.Provider>;
}

export function useConnection() {
  const value = useContext(ConnectionContext);
  if (!value) throw new Error("useConnection must be used inside ConnectionProvider");
  return value;
}
