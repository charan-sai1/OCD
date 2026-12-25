import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ActivityIndicator, FlatList, Image, Pressable, StyleSheet, Text, View } from "react-native";
import { useRouter } from "expo-router";
import * as MediaLibrary from "expo-media-library/legacy";
import { File, UploadType } from "expo-file-system";
import { Screen, Panel, Label, EmptyState } from "../src/components/Screen";
import { useConnection } from "../src/state/ConnectionProvider";
import { useTheme } from "../src/theme";

type PhoneAsset = MediaLibrary.Asset;

export default function SelectMediaScreen() {
  const router = useRouter();
  const theme = useTheme();
  const { baseUrl } = useConnection();
  const [assets, setAssets] = useState<PhoneAsset[]>([]);
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [cursor, setCursor] = useState<string | undefined>();
  const [hasMore, setHasMore] = useState(false);
  const [permission, setPermission] = useState(false);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState("");
  const [error, setError] = useState("");
  const [uploaded, setUploaded] = useState(0);

  const selectedAssets = useMemo(() => assets.filter(asset => selected[asset.id]), [assets, selected]);

  const load = useCallback(async (reset: boolean) => {
    if (busy) return;
    setBusy(true); setError("");
    try {
      if (!permission) {
        const access = await MediaLibrary.requestPermissionsAsync(false, ["photo", "video"]);
        if (!access.granted) {
          setError("Allow photo and video access to choose media for backup.");
          return;
        }
        setPermission(true);
      }
      const page = await MediaLibrary.getAssetsAsync({
        first: 60,
        after: reset ? undefined : cursor,
        mediaType: [MediaLibrary.MediaType.photo, MediaLibrary.MediaType.video],
        sortBy: [MediaLibrary.SortBy.creationTime]
      });
      setAssets(current => reset ? page.assets : [...current, ...page.assets]);
      setCursor(page.endCursor);
      setHasMore(page.hasNextPage);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the phone library.");
    } finally { setBusy(false); }
  }, [busy, cursor, permission]);

  useEffect(() => { void load(true); }, []);

  const toggle = (id: string) => setSelected(current => ({ ...current, [id]: !current[id] }));

  const upload = async () => {
    if (!baseUrl || selectedAssets.length === 0 || busy) return;
    setBusy(true); setError(""); setUploaded(0);
    let complete = 0;
    try {
      for (const asset of selectedAssets) {
        setProgress("Preparing " + asset.filename);
        const info = await MediaLibrary.getAssetInfoAsync(asset);
        const localUri = (info as { localUri?: string; uri?: string }).localUri || (info as { uri?: string }).uri;
        if (!localUri) throw new Error("The original file for " + asset.filename + " is not available on this device.");
        const file = new File(localUri);
        const result = await file.upload(baseUrl + "/api/mobile/upload", {
          uploadType: UploadType.MULTIPART,
          fieldName: "file",
          mimeType: asset.mediaType === MediaLibrary.MediaType.video ? "video/mp4" : "image/jpeg",
          parameters: { relativePath: asset.filename, assetId: asset.id },
          onProgress: ({ bytesSent, totalBytes }) => {
            const percent = totalBytes > 0 ? Math.min(100, Math.round(bytesSent / totalBytes * 100)) : 0;
            setProgress(asset.filename + " · " + percent + "%");
          }
        });
        if (result.status < 200 || result.status >= 300) {
          throw new Error(asset.filename + ": upload failed (" + result.status + ") " + result.body);
        }
        complete += 1;
        setUploaded(complete);
        setProgress("Uploaded " + complete + " of " + selectedAssets.length);
      }
      setSelected({});
      setProgress("All " + complete + " selected files are safely in the computer inbox.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Upload stopped. Completed files remain in the inbox; retry the remaining selection.");
    } finally { setBusy(false); }
  };

  return (
    <Screen title="Choose media" subtitle="Select photos and videos to copy to your computer. Originals on this phone are never deleted.">
      {!baseUrl ? <EmptyState title="Connect your computer first" detail="Save your computer's local address in Settings before uploading." /> : null}
      <Panel>
        <View style={styles.summary}>
          <View>
            <Label>Selected</Label>
            <Text style={[styles.count, { color: theme.text }]}>{selectedAssets.length}</Text>
          </View>
          <Pressable onPress={() => setSelected(Object.fromEntries(assets.map(a => [a.id, true])))} disabled={assets.length === 0 || busy}>
            <Text style={{ color: theme.text, fontWeight: "700" }}>Select loaded</Text>
          </Pressable>
        </View>
        <Pressable onPress={upload} disabled={!baseUrl || selectedAssets.length === 0 || busy} style={[styles.upload, { backgroundColor: theme.text, opacity: selectedAssets.length && baseUrl ? 1 : 0.4 }]}>
          <Text style={{ color: theme.background, fontWeight: "700" }}>{busy ? "Working…" : "Copy selected to computer"}</Text>
        </Pressable>
        {progress ? <Text style={{ color: theme.muted, fontSize: 12 }}>{progress}</Text> : null}
        {uploaded > 0 ? <Text style={{ color: theme.success, fontSize: 12 }}>{uploaded} file(s) uploaded in this session.</Text> : null}
        {error ? <Text style={{ color: theme.danger, fontSize: 12 }}>{error}</Text> : null}
      </Panel>
      {assets.length === 0 && busy ? <ActivityIndicator color={theme.text} /> :
        assets.length === 0 ? <EmptyState title="No media found" detail="No photos or videos are available in the selected library permissions." /> :
        <FlatList
          data={assets}
          keyExtractor={asset => asset.id}
          numColumns={3}
          scrollEnabled={false}
          columnWrapperStyle={styles.row}
          contentContainerStyle={styles.grid}
          renderItem={({ item }) => {
            const active = !!selected[item.id];
            return (
              <Pressable onPress={() => toggle(item.id)} style={[styles.tile, { borderColor: active ? theme.text : "transparent" }]}>
                <Image source={{ uri: item.uri }} style={styles.image} />
                {active ? <View style={[styles.check, { backgroundColor: theme.text }]}><Text style={{ color: theme.background, fontWeight: "700" }}>✓</Text></View> : null}
                {item.mediaType === MediaLibrary.MediaType.video ? <View style={styles.video}><Text style={{ color: "#FFF", fontSize: 9 }}>VIDEO</Text></View> : null}
              </Pressable>
            );
          }}
        />}
      {hasMore ? <Pressable onPress={() => load(false)} disabled={busy} style={[styles.more, { borderColor: theme.border }]}><Text style={{ color: theme.text, fontWeight: "600" }}>{busy ? "Loading…" : "Load more"}</Text></Pressable> : null}
      <Pressable onPress={() => router.back()} style={styles.back}><Text style={{ color: theme.muted }}>Back to Backups</Text></Pressable>
    </Screen>
  );
}

const styles = StyleSheet.create({
  summary: { flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
  count: { fontSize: 26, fontWeight: "700" },
  upload: { minHeight: 46, borderRadius: 14, alignItems: "center", justifyContent: "center" },
  grid: { gap: 3 },
  row: { gap: 3 },
  tile: { flex: 1, aspectRatio: 1, borderWidth: 2, borderRadius: 5, overflow: "hidden", backgroundColor: "#DADAD6" },
  image: { width: "100%", height: "100%" },
  check: { position: "absolute", right: 7, top: 7, width: 22, height: 22, borderRadius: 11, alignItems: "center", justifyContent: "center" },
  video: { position: "absolute", left: 6, bottom: 6, backgroundColor: "rgba(0,0,0,0.6)", paddingHorizontal: 5, paddingVertical: 3, borderRadius: 4 },
  more: { minHeight: 44, borderWidth: 1, borderRadius: 14, alignItems: "center", justifyContent: "center" },
  back: { alignItems: "center", padding: 10 }
});
