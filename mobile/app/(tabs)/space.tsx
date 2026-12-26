import React, { useCallback, useEffect, useState } from "react";
import { ActivityIndicator, Alert, Pressable, StyleSheet, Text } from "react-native";
import { apiGet, apiPost, formatBytes } from "../../src/api/client";
import { EmptyState, Label, Panel, Screen } from "../../src/components/Screen";
import { useConnection } from "../../src/state/ConnectionProvider";
import { useTheme } from "../../src/theme";

type Entry = { from: string; to: string; size: number; status: string; sha256: string };
type History = { entries: Entry[]; manifestPath: string };
type LibraryStats = { total: number; images: number; videos: number; bytes: number };

export default function SpaceScreen() {
  const theme = useTheme();
  const { baseUrl, quarantineDir: dir, mobileToken } = useConnection();
  const [history, setHistory] = useState<History | null>(null);
  const [stats, setStats] = useState<LibraryStats | null>(null);
  const [serverDir, setServerDir] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    if (!baseUrl) return;
    setBusy(true); setError("");
    try {
      const [phone, gallery] = await Promise.all([
        apiGet<{ quarantine?: string }>({ baseUrl, token: mobileToken }, "/api/phone"),
        apiGet<{ stats?: LibraryStats }>({ baseUrl, token: mobileToken }, "/api/photos?limit=1&stats=1")
      ]);
      setStats(gallery.stats ?? null);
      const target = dir || phone.quarantine || "";
      setServerDir(target);
      if (target) setHistory(await apiGet<History>({ baseUrl, token: mobileToken }, "/api/dedupe/restore?dir=" + encodeURIComponent(target)));
      else setHistory({ entries: [], manifestPath: "" });
    } catch (e) { setError(e instanceof Error ? e.message : "Could not load space information."); }
    finally { setBusy(false); }
  }, [baseUrl, dir, mobileToken]);

  useEffect(() => { void load(); }, [load]);

  const executeRestore = async () => {
    if (!serverDir) return;
    setBusy(true); setMessage(""); setError("");
    try {
      const result = await apiPost<{ restored: number; errors: string[] }>({ baseUrl, token: mobileToken }, "/api/dedupe/restore", { quarantineDir: serverDir, dryRun: false });
      setMessage(`Restored ${result.restored} file(s).`);
      if (result.errors?.length) setError(result.errors.join("\n"));
      await load();
    } catch (e) { setError(e instanceof Error ? e.message : "Restore failed."); }
    finally { setBusy(false); }
  };

  const restore = async () => {
    if (!serverDir) return;
    setBusy(true); setMessage(""); setError("");
    try {
      const preview = await apiPost<{ restoredFiles: Entry[]; errors: string[] }>({ baseUrl, token: mobileToken }, "/api/dedupe/restore", { quarantineDir: serverDir, dryRun: true });
      const count = preview.restoredFiles?.length ?? 0;
      if (!count) {
        setMessage(preview.errors?.join("\n") || "There are no files ready to restore.");
        return;
      }
      Alert.alert(
        `Restore ${count} file(s)?`,
        "Files will be returned to their original folders. OCD verifies their contents and will not overwrite a different file.",
        [{ text: "Cancel", style: "cancel" }, { text: "Restore", style: "destructive", onPress: () => { void executeRestore(); } }]
      );
    } catch (e) { setError(e instanceof Error ? e.message : "Restore preview failed."); }
    finally { setBusy(false); }
  };

  const active = (history?.entries ?? []).filter(e => e.status === "quarantined" || e.status === "pending");
  const total = active.reduce((sum, entry) => sum + entry.size, 0);

  return (
    <Screen title="Space" subtitle="Understand what occupies your libraries and recover files from quarantine.">
      {!baseUrl ? <EmptyState title="Connect your computer" detail="Connect to your OCD desktop and set your quarantine folder in Settings." /> : null}
      <Panel>
        <Label>Quarantine</Label>
        <Text style={[styles.big, { color: theme.text }]}>{active.length.toLocaleString()} recoverable files</Text>
        <Text style={{ color: theme.muted, fontSize: 13 }}>{formatBytes(total)} currently stored in quarantine.</Text>
        <Text style={{ color: theme.muted, fontSize: 11 }} numberOfLines={2}>{serverDir || "Set the quarantine folder in Settings"}</Text>
        <Pressable disabled={busy || active.length === 0} onPress={restore} style={[styles.button, { backgroundColor: theme.text, opacity: active.length ? 1 : 0.4 }]}><Text style={{ color: theme.background, fontWeight: "700" }}>Restore quarantined files</Text></Pressable>
      </Panel>
      <Panel>
        <Label>Library footprint</Label>
        {stats ? <>
          <Text style={[styles.big, { color: theme.text }]}>{stats.total.toLocaleString()} items</Text>
          <Text style={{ color: theme.muted, fontSize: 13 }}>{stats.images.toLocaleString()} photos · {stats.videos.toLocaleString()} videos</Text>
          <Text style={{ color: theme.text, fontSize: 18, fontWeight: "700" }}>{formatBytes(stats.bytes)}</Text>
        </> : <Text style={{ color: theme.muted, fontSize: 13 }}>Connect a library and build its index to see storage usage.</Text>}
      </Panel>
      {busy ? <ActivityIndicator color={theme.text} /> : null}
      {message ? <Text style={{ color: theme.success }}>{message}</Text> : null}
      {error ? <Text style={{ color: theme.danger }}>{error}</Text> : null}
      <Pressable onPress={load} style={[styles.refresh, { borderColor: theme.border }]}><Text style={{ color: theme.text, fontWeight: "600" }}>Refresh space data</Text></Pressable>
    </Screen>
  );
}

const styles = StyleSheet.create({
  big: { fontSize: 24, fontWeight: "700", letterSpacing: -0.6 },
  button: { minHeight: 46, borderRadius: 14, alignItems: "center", justifyContent: "center" },
  refresh: { minHeight: 44, borderRadius: 14, borderWidth: 1, alignItems: "center", justifyContent: "center" }
});
