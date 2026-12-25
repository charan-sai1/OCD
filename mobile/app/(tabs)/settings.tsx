import React, { useEffect, useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, Text, TextInput } from "react-native";
import { apiGet } from "../../src/api/client";
import { Label, Panel, Screen } from "../../src/components/Screen";
import { useConnection } from "../../src/state/ConnectionProvider";
import { useTheme } from "../../src/theme";

export default function SettingsScreen() {
  const theme = useTheme();
  const { baseUrl, setBaseUrl, quarantineDir, setQuarantineDir, mobileToken, setMobileToken } = useConnection();
  const [draft, setDraft] = useState(baseUrl);
  const [quarantineDraft, setQuarantineDraft] = useState(quarantineDir);
  const [tokenDraft, setTokenDraft] = useState(mobileToken);
  useEffect(() => { setDraft(baseUrl); }, [baseUrl]);
  useEffect(() => { setQuarantineDraft(quarantineDir); }, [quarantineDir]);
  useEffect(() => { setTokenDraft(mobileToken); }, [mobileToken]);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [quarantineStatus, setQuarantineStatus] = useState("");
  const [pairingStatus, setPairingStatus] = useState("");

  const connect = async () => {
    const clean = draft.trim().replace(/\/+$/, "");
    if (!/^https?:\/\//i.test(clean)) {
      setStatus("Enter a complete address, for example http://192.168.1.20:8090");
      return;
    }
    setBusy(true); setStatus("");
    try {
      await apiGet({ baseUrl: clean }, "/api/version");
      await setBaseUrl(clean);
      setStatus("Connected. This address is stored only on this device.");
    } catch (e) {
      setStatus(e instanceof Error ? e.message : "Could not reach OCD at that address.");
    } finally { setBusy(false); }
  };

  return (
    <Screen title="Settings" subtitle="OCD works with your own storage. No account or cloud connection is required.">
      <Panel>
        <Label>Computer connection</Label>
        <TextInput
          value={draft}
          onChangeText={setDraft}
          placeholder="http://192.168.1.20:8090"
          placeholderTextColor={theme.muted}
          autoCapitalize="none"
          autoCorrect={false}
          keyboardType="url"
          style={[styles.input, { backgroundColor: theme.surfaceAlt, borderColor: theme.border, color: theme.text }]}
        />
        <Text style={{ color: theme.muted, fontSize: 12, lineHeight: 18 }}>Use the local network address shown by OCD Manager on your computer. Both devices must be on the same Wi-Fi.</Text>
        <Pressable onPress={connect} disabled={busy} style={[styles.button, { backgroundColor: theme.text }]}><Text style={{ color: theme.background, fontWeight: "700" }}>{busy ? "Connecting…" : "Save and connect"}</Text></Pressable>
        {busy ? <ActivityIndicator color={theme.text} /> : null}
        {status ? <Text style={{ color: status.startsWith("Connected") ? theme.success : theme.muted, fontSize: 12 }}>{status}</Text> : null}
        {baseUrl ? <Text style={{ color: theme.muted, fontSize: 11 }}>Current: {baseUrl}</Text> : null}
      </Panel>
      <Panel>
        <Label>Device pairing</Label>
        <TextInput
          value={tokenDraft}
          onChangeText={setTokenDraft}
          placeholder="Paste the pairing token from OCD on your computer"
          placeholderTextColor={theme.muted}
          autoCapitalize="none"
          autoCorrect={false}
          secureTextEntry
          style={[styles.input, { backgroundColor: theme.surfaceAlt, borderColor: theme.border, color: theme.text }]}
        />
        <Text style={{ color: theme.muted, fontSize: 12, lineHeight: 18 }}>On the computer, open OCD at 127.0.0.1, go to Setup and reveal the mobile pairing token. This token is stored only on this phone and is required for uploads and file-changing actions.</Text>
        <Pressable onPress={() => setMobileToken(tokenDraft).then(() => setPairingStatus("Pairing token saved on this device."))} style={[styles.button, { backgroundColor: theme.surfaceAlt }]}>
          <Text style={{ color: theme.text, fontWeight: "700" }}>Save pairing token</Text>
        </Pressable>
        {pairingStatus ? <Text style={{ color: theme.success, fontSize: 12 }}>{pairingStatus}</Text> : null}
      </Panel>
      <Panel>
        <Label>Quarantine folder</Label>
        <TextInput
          value={quarantineDraft}
          onChangeText={setQuarantineDraft}
          placeholder="Enter the computer folder used for duplicate quarantine"
          placeholderTextColor={theme.muted}
          autoCapitalize="none"
          autoCorrect={false}
          style={[styles.input, { backgroundColor: theme.surfaceAlt, borderColor: theme.border, color: theme.text }]}
        />
        <Pressable onPress={() => setQuarantineDir(quarantineDraft).then(() => setQuarantineStatus("Quarantine location saved on this device."))} style={[styles.button, { backgroundColor: theme.surfaceAlt }]}>
          <Text style={{ color: theme.text, fontWeight: "700" }}>Save quarantine location</Text>
        </Pressable>
        {quarantineStatus ? <Text style={{ color: theme.success, fontSize: 12 }}>{quarantineStatus}</Text> : null}
      </Panel>
      <Panel>
        <Label>Privacy</Label>
        <Text style={{ color: theme.text, fontSize: 14, fontWeight: "600" }}>Local-first by design</Text>
        <Text style={{ color: theme.muted, fontSize: 12, lineHeight: 18 }}>This app connects directly to your OCD computer over your local network. No cloud account, subscription, or remote media storage is used by this connection.</Text>
      </Panel>
      <Panel>
        <Label>About</Label>
        <Text style={{ color: theme.text, fontSize: 14, fontWeight: "700" }}>OCD Manager</Text>
        <Text style={{ color: theme.muted, fontSize: 12 }}>Mobile companion · 0.1.0</Text>
      </Panel>
    </Screen>
  );
}

const styles = StyleSheet.create({
  input: { height: 48, borderWidth: 1, borderRadius: 14, paddingHorizontal: 13, fontSize: 13 },
  button: { minHeight: 46, borderRadius: 14, alignItems: "center", justifyContent: "center" }
});
