import React, { useCallback, useEffect, useState } from "react";
import { useRouter } from "expo-router";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";
import { apiGet, apiPost, formatBytes } from "../../src/api/client";
import { EmptyState, Label, Panel, Screen } from "../../src/components/Screen";
import { useConnection } from "../../src/state/ConnectionProvider";
import { useTheme } from "../../src/theme";

type PhoneState = {
  inbox: string; dest: string; ready: boolean; count: number; bytes: number;
  countHuman: string; note?: string; destReady: boolean;
  lastImport?: { imported: number; skipped: number; removed: number; bytes: number; errors: string[] };
};

export default function BackupsScreen() {
  const router = useRouter();
  const theme = useTheme();
  const { baseUrl, mobileToken } = useConnection();
  const [state, setState] = useState<PhoneState | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  const refresh = useCallback(async () => {
    if (!baseUrl) return;
    setBusy(true); setError("");
    try { setState(await apiGet<PhoneState>({ baseUrl, token: mobileToken }, "/api/phone")); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not load backup status."); }
    finally { setBusy(false); }
  }, [baseUrl, mobileToken]);

  useEffect(() => { void refresh(); }, [refresh]);

  const runImport = async (dryRun: boolean) => {
    if (!baseUrl) return;
    setBusy(true); setMessage(""); setError("");
    try {
      const result = await apiPost<{ result: { imported: number; skipped: number; removed: number; human: string; errors: string[] } }>(
        { baseUrl, token: mobileToken }, "/api/phone/import", { dryRun, clear: false }
      );
      const r = result.result;
      setMessage(`${dryRun ? "Preview" : "Backup"} complete · ${r.imported} copied · ${r.skipped} already present · ${r.human} verified`);
      if (r.errors?.length) setError(r.errors.join("\n"));
      await refresh();
    } catch (e) { setError(e instanceof Error ? e.message : "Backup failed."); }
    finally { setBusy(false); }
  };

  return (
    <Screen title="Backups" subtitle="Copy new media to your computer and verify it before anything is cleared.">
      {!baseUrl ? <EmptyState title="Connect your computer" detail="Set your OCD desktop address in Settings to see backup destinations. You can still copy directly to an external drive from the phone." /> : null}
      <Pressable onPress={() => router.push("/select-media")} style={[styles.button, { backgroundColor: theme.text }]}>
        <Text style={{ color: theme.background, fontWeight: "700" }}>Choose photos and videos from this phone</Text>
      </Pressable>
      {state ? <>
        <Panel>
          <Label>Computer inbox</Label>
          <Text style={[styles.path, { color: theme.text }]}>{state.inbox || "Not configured"}</Text>
          <View style={styles.row}><Text style={{ color: theme.muted }}>Waiting</Text><Text style={[styles.value, { color: theme.text }]}>{state.count.toLocaleString()} files</Text></View>
          <View style={styles.row}><Text style={{ color: theme.muted }}>Size</Text><Text style={[styles.value, { color: theme.text }]}>{state.countHuman || formatBytes(state.bytes)}</Text></View>
          <View style={styles.row}><Text style={{ color: theme.muted }}>Destination</Text><Text style={[styles.value, { color: state.destReady ? theme.success : theme.danger }]}>{state.dest || "Not configured"}</Text></View>
          {state.note ? <Text style={{ color: theme.muted, fontSize: 12 }}>{state.note}</Text> : null}
        </Panel>
        <Panel>
          <Label>Backup actions</Label>
          <Text style={[styles.note, { color: theme.muted }]}>Selected phone media is copied to the computer inbox over your local network. Import verifies the destination copy before clearing the temporary inbox file. Originals on your phone are never deleted.</Text>
          <Pressable disabled={busy || !state.ready || !state.destReady} onPress={() => runImport(true)} style={[styles.button, { backgroundColor: theme.surfaceAlt }]}><Text style={{ color: theme.text, fontWeight: "700" }}>Preview backup</Text></Pressable>
          <Pressable disabled={busy || !state.ready || !state.destReady} onPress={() => runImport(false)} style={[styles.button, { backgroundColor: theme.text }]}><Text style={{ color: theme.background, fontWeight: "700" }}>Back up inbox</Text></Pressable>
        </Panel>
      </> : null}
      {busy ? <ActivityIndicator color={theme.text} /> : null}
      {message ? <Text style={{ color: theme.success, fontSize: 13 }}>{message}</Text> : null}
      {error ? <Text style={{ color: theme.danger, fontSize: 13 }}>{error}</Text> : null}
      <Pressable onPress={refresh} style={[styles.refresh, { borderColor: theme.border }]}><Text style={{ color: theme.text, fontWeight: "600" }}>Refresh status</Text></Pressable>
    </Screen>
  );
}

const styles = StyleSheet.create({
  path: { fontSize: 13, lineHeight: 19 },
  row: { flexDirection: "row", justifyContent: "space-between", alignItems: "center" },
  value: { fontSize: 13, fontWeight: "700", maxWidth: "65%", textAlign: "right" },
  note: { fontSize: 12, lineHeight: 18 },
  button: { minHeight: 46, borderRadius: 14, alignItems: "center", justifyContent: "center" },
  refresh: { minHeight: 44, borderRadius: 14, borderWidth: 1, alignItems: "center", justifyContent: "center" }
});
