import AsyncStorage from "@react-native-async-storage/async-storage";
import * as SecureStore from "expo-secure-store";
import React, { createContext, useContext, useEffect, useMemo, useState } from "react";

const STORAGE_KEY = "ocd.desktop.baseUrl";
const QUARANTINE_KEY = "ocd.quarantine.dir";
const DIRECT_DRIVE_KEY = "ocd.directDrive.uri";
const TOKEN_KEY = "ocd.mobile.token";

type ConnectionContextValue = {
  baseUrl: string;
  ready: boolean;
  quarantineDir: string;
  directDriveUri: string;
  mobileToken: string;
  setMobileToken: (value: string) => Promise<void>;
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
  const [mobileToken, setMobileTokenState] = useState("");

  useEffect(() => {
    Promise.all([AsyncStorage.getItem(STORAGE_KEY), AsyncStorage.getItem(QUARANTINE_KEY), AsyncStorage.getItem(DIRECT_DRIVE_KEY), SecureStore.getItemAsync(TOKEN_KEY)])
      .then(([url, dir, drive, token]) => { setBaseUrlState(url ?? ""); setQuarantineDirState(dir ?? ""); setDirectDriveUriState(drive ?? ""); setMobileTokenState(token ?? ""); })
      .catch(() => undefined)
      .finally(() => setReady(true));
  }, []);

  const value = useMemo<ConnectionContextValue>(() => ({
    baseUrl,
    ready,
    quarantineDir,
    directDriveUri,
    mobileToken,
    setMobileToken: async (input: string) => {
      const clean = input.trim();
      setMobileTokenState(clean);
      if (clean) await SecureStore.setItemAsync(TOKEN_KEY, clean);
      else await SecureStore.deleteItemAsync(TOKEN_KEY);
    },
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
  }), [baseUrl, ready, quarantineDir, directDriveUri, mobileToken]);

  return <ConnectionContext.Provider value={value}>{children}</ConnectionContext.Provider>;
}

export function useConnection() {
  const value = useContext(ConnectionContext);
  if (!value) throw new Error("useConnection must be used inside ConnectionProvider");
  return value;
}
