import React, { useCallback, useEffect, useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";
import { apiGet, Library } from "../../src/api/client";
import { EmptyState, Label, Panel, Screen } from "../../src/components/Screen";
import { useConnection } from "../../src/state/ConnectionProvider";
import { useTheme } from "../../src/theme";

type DevicesResponse = { android?: string[]; ios?: string[]; android_error?: string; ios_error?: string };

export default function DevicesScreen() {
  const theme = useTheme();
  const { baseUrl } = useConnection();
  const [libraries, setLibraries] = useState<Library[]>([]);
  const [devices, setDevices] = useState<DevicesResponse>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const refresh = useCallback(async () => {
    if (!baseUrl) return;
    setBusy(true);
    setError("");
    try {
      const [libs, connected] = await Promise.all([
        apiGet<{ items: Library[] }>({ baseUrl }, "/api/libraries"),
        apiGet<DevicesResponse>({ baseUrl }, "/api/import/devices")
      ]);
      setLibraries(libs.items ?? []);
      setDevices(connected);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read devices.");
    } finally { setBusy(false); }
  }, [baseUrl]);

  useEffect(() => { void refresh(); }, [refresh]);

  return (
    <Screen title="Devices" subtitle="Folders and drives connected to your OCD computer.">
      {!baseUrl ? <EmptyState title="Connect your computer" detail="Set the desktop address in Settings to see its libraries and attached devices." /> : null}
      {error ? <Text style={{ color: theme.danger }}>{error}</Text> : null}
      <Panel>
        <Label>Saved libraries</Label>
        {libraries.length === 0 && !busy ? <Text style={{ color: theme.muted }}>No libraries have been added yet.</Text> : null}
        {libraries.map(lib => (
          <View key={lib.id} style={[styles.line, { borderBottomColor: theme.border }]}>
            <View style={styles.flex}>
              <Text style={[styles.name, { color: theme.text }]}>{lib.name}</Text>
              <Text numberOfLines={1} style={[styles.path, { color: theme.muted }]}>{lib.path}</Text>
              <Text style={[styles.path, { color: lib.available ? theme.success : theme.danger }]}>{lib.available ? "Connected" : "Not connected"} · {lib.count.toLocaleString()} items</Text>
            </View>
            <Text style={{ color: theme.muted }}>›</Text>
          </View>
        ))}
      </Panel>
      <Panel>
        <Label>USB devices detected by computer</Label>
        {(devices.android ?? []).map(serial => <Text key={serial} style={{ color: theme.text }}>{serial} · Android</Text>)}
        {(devices.ios ?? []).map(serial => <Text key={serial} style={{ color: theme.text }}>{serial} · iPhone</Text>)}
        {!busy && !(devices.android?.length || devices.ios?.length) ? <Text style={{ color: theme.muted }}>No phone connected to the computer over USB.</Text> : null}
        {busy ? <ActivityIndicator color={theme.text} /> : null}
      </Panel>
      <Pressable onPress={refresh} style={[styles.button, { backgroundColor: theme.text }]}><Text style={{ color: theme.background, fontWeight: "700" }}>Refresh devices</Text></Pressable>
    </Screen>
  );
}

const styles = StyleSheet.create({
  line: { flexDirection: "row", alignItems: "center", paddingVertical: 12, borderBottomWidth: StyleSheet.hairlineWidth, gap: 12 },
  flex: { flex: 1 },
  name: { fontSize: 14, fontWeight: "700" },
  path: { fontSize: 11, marginTop: 3 },
  button: { height: 48, borderRadius: 16, alignItems: "center", justifyContent: "center" }
});
