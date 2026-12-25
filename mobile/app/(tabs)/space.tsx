import React, { useCallback, useEffect, useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, Text } from "react-native";
import { apiGet, apiPost, formatBytes } from "../../src/api/client";
import { EmptyState, Label, Panel, Screen } from "../../src/components/Screen";
import { useConnection } from "../../src/state/ConnectionProvider";
import { useTheme } from "../../src/theme";

type Entry = { from: string; to: string; size: number; status: string; sha256: string };
type History = { entries: Entry[]; manifestPath: string };

export default function SpaceScreen() {
  const theme = useTheme();
  const { baseUrl } = useConnection();
  const [dir, setDir] = useState("");
  const [history, setHistory] = useState<History | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    if (!baseUrl) return;
    setBusy(true); setError("");
    try {
      const phone = await apiGet<{ dest?: string }>({ baseUrl }, "/api/phone");
      const quarantineDir = phone.dest ? phone.dest.replace(/[\\/]+$/, "") + "/.ocd-quarantine" : "";
      setDir(quarantineDir);
      if (quarantineDir) setHistory(await apiGet<History>({ baseUrl }, "/api/dedupe/restore?dir=" + encodeURIComponent(quarantineDir)));
      else setHistory({ entries: [], manifestPath: "" });
    } catch (e) { setError(e instanceof Error ? e.message : "Could not load space information."); }
    finally { setBusy(false); }
  }, [baseUrl]);

  useEffect(() => { void load(); }, [load]);

  const restore = async () => {
    if (!dir) return;
    setBusy(true); setMessage(""); setError("");
    try {
      const preview = await apiPost<{ restoredFiles: Entry[]; errors: string[] }>({ baseUrl }, "/api/dedupe/restore", { quarantineDir: dir, dryRun: true });
      if (!preview.restoredFiles?.length) {
        setMessage(preview.errors?.join("\n") || "There are no files ready to restore.");
        return;
      }
      const result = await apiPost<{ restored: number; errors: string[] }>({ baseUrl }, "/api/dedupe/restore", { quarantineDir: dir, dryRun: false });
      setMessage(`Restored ${result.restored} file(s).`);
      if (result.errors?.length) setError(result.errors.join("\n"));
      await load();
    } catch (e) { setError(e instanceof Error ? e.message : "Restore failed."); }
    finally { setBusy(false); }
  };

  const active = (history?.entries ?? []).filter(e => e.status === "quarantined" || e.status === "pending");
  const total = active.reduce((sum, entry) => sum + entry.size, 0);

  return (
    <Screen title="Space" subtitle="Understand what occupies your libraries and recover files from quarantine.">
      {!baseUrl ? <EmptyState title="Connect your computer" detail="Connect to your OCD desktop in Settings to inspect quarantine history." /> : null}
      <Panel>
        <Label>Quarantine</Label>
        <Text style={[styles.big, { color: theme.text }]}>{active.length.toLocaleString()} recoverable files</Text>
        <Text style={{ color: theme.muted, fontSize: 13 }}>{formatBytes(total)} currently stored in quarantine.</Text>
        <Text style={{ color: theme.muted, fontSize: 11 }} numberOfLines={2}>{dir || "Quarantine folder not configured"}</Text>
        <Pressable disabled={busy || active.length === 0} onPress={restore} style={[styles.button, { backgroundColor: theme.text, opacity: active.length ? 1 : 0.4 }]}><Text style={{ color: theme.background, fontWeight: "700" }}>Restore quarantined files</Text></Pressable>
      </Panel>
      <Panel>
        <Label>Library analysis</Label>
        <Text style={{ color: theme.muted, fontSize: 13, lineHeight: 19 }}>Storage breakdown, visual duplicate matching and cleanup recommendations will be surfaced here after the engine's storage-analysis API is complete.</Text>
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
