import React, { useCallback, useEffect, useMemo, useState } from "react";
import AsyncStorage from "@react-native-async-storage/async-storage";
import { ActivityIndicator, FlatList, Image, Pressable, StyleSheet, Text, View } from "react-native";
import { useRouter } from "expo-router";
import * as MediaLibrary from "expo-media-library/legacy";
import { Directory, File, UploadType } from "expo-file-system";
import { Screen, Panel, Label, EmptyState } from "../src/components/Screen";
import { apiGet } from "../src/api/client";
import { useConnection } from "../src/state/ConnectionProvider";
import { useTheme } from "../src/theme";

type PhoneAsset = MediaLibrary.Asset;
const QUEUE_KEY = "ocd.mobile.pendingAssets.v1";
const MAX_QUEUE = 1000;

type DriveIndex = { version: 1; entries: Record<string, string> };
const DRIVE_INDEX_NAME = ".ocd-content-index.json";
const DRIVE_MEDIA_EXTENSIONS = new Set([
  "jpg", "jpeg", "png", "gif", "bmp", "webp", "heic", "heif", "avif", "tif", "tiff",
  "dng", "cr2", "cr3", "nef", "arw", "raf", "orf", "rw2", "pef",
  "mp4", "mov", "m4v", "3gp", "avi", "mkv", "webm", "wmv"
]);

async function buildDriveIndex(directory: Directory, onProgress: (count: number) => void): Promise<DriveIndex> {
  const entries: Record<string, string> = {};
  let scanned = 0;
  const visit = async (folder: Directory, prefix: string): Promise<void> => {
    for (const item of folder.list()) {
      if (item instanceof Directory) {
        await visit(item, prefix ? prefix + "/" + item.name : item.name);
      } else if (item.name !== DRIVE_INDEX_NAME && item.name !== DRIVE_INDEX_NAME + ".tmp" &&
                 DRIVE_MEDIA_EXTENSIONS.has(item.name.toLowerCase().split(".").pop() ?? "")) {
        // Hash every existing media file on first use. If a file cannot be read,
        // fail closed instead of silently building an incomplete duplicate index.
        const digest = await item.digest("SHA-256");
        entries[digest] = prefix ? prefix + "/" + item.name : item.name;
        scanned += 1;
        if (scanned % 25 === 0) onProgress(scanned);
      }
    }
  };
  await visit(directory, "");
  return { version: 1, entries };
}

async function loadDriveIndex(directory: Directory, onProgress: (count: number) => void): Promise<DriveIndex> {
  const indexFile = new File(directory, DRIVE_INDEX_NAME);
  if (indexFile.exists) {
    try {
      const parsed = JSON.parse(await indexFile.text()) as DriveIndex;
      if (parsed.version === 1 && parsed.entries && typeof parsed.entries === "object" && !Array.isArray(parsed.entries)) {
        return parsed;
      }
    } catch {
      // Rebuild from actual drive contents below. The index is only a cache.
    }
  }
  return buildDriveIndex(directory, onProgress);
}

function resolveIndexedFile(directory: Directory, relativePath: string): File | null {
  const parts = relativePath.split("/");
  if (!relativePath || parts.some(part => !part || part === "." || part === ".." || part.includes("\\\\"))) return null;
  let parent = directory;
  for (const part of parts.slice(0, -1)) parent = new Directory(parent, part);
  return new File(parent, parts[parts.length - 1]);
}

async function saveDriveIndex(directory: Directory, index: DriveIndex): Promise<void> {
  const target = new File(directory, DRIVE_INDEX_NAME);
  const temporary = new File(directory, DRIVE_INDEX_NAME + ".tmp");
  if (temporary.exists) temporary.delete();
  temporary.create();
  await temporary.write(JSON.stringify(index));
  // Replace only the cache. If interrupted between delete and move, the next
  // run rebuilds it from verified files; media files are never affected.
  if (target.exists) target.delete();
  await temporary.move(target);
}

export default function SelectMediaScreen() {
  const router = useRouter();
  const theme = useTheme();
  const { baseUrl, directDriveUri, mobileToken } = useConnection();
  const [assets, setAssets] = useState<PhoneAsset[]>([]);
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [queueAssets, setQueueAssets] = useState<PhoneAsset[]>([]);
  const [queueReady, setQueueReady] = useState(false);
  const [cursor, setCursor] = useState<string | undefined>();
  const [hasMore, setHasMore] = useState(false);
  const [permission, setPermission] = useState(false);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState("");
  const [error, setError] = useState("");
  const [uploaded, setUploaded] = useState(0);
  const [computerReady, setComputerReady] = useState(false);

  useEffect(() => {
    if (!baseUrl || !mobileToken) {
      setComputerReady(false);
      return;
    }
    let active = true;
    apiGet<{ inbox: string }>({ baseUrl, token: mobileToken }, "/api/phone")
      .then(state => { if (active) setComputerReady(!!state.inbox); })
      .catch(() => { if (active) setComputerReady(false); });
    return () => { active = false; };
  }, [baseUrl, mobileToken]);

  const selectedAssets = useMemo(() => queueAssets.filter(asset => selected[asset.id]), [queueAssets, selected]);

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

  useEffect(() => {
    AsyncStorage.getItem(QUEUE_KEY).then(raw => {
      if (raw) {
        const saved = JSON.parse(raw) as unknown[];
        if (saved.length > 0 && typeof saved[0] === "object") {
          const restored = saved as PhoneAsset[];
          setQueueAssets(restored);
          setSelected(Object.fromEntries(restored.map(asset => [asset.id, true])));
        } else if (saved.length > 0) {
          setSelected(Object.fromEntries((saved as string[]).map(id => [id, true])));
        }
      }
    }).catch(() => undefined).finally(() => setQueueReady(true));
    void load(true);
  }, []);

  useEffect(() => {
    if (!queueReady) return;
    const pending = queueAssets.filter(asset => selected[asset.id]);
    void AsyncStorage.setItem(QUEUE_KEY, JSON.stringify(pending));
  }, [selected, queueAssets, queueReady]);

  const toggle = (asset: PhoneAsset) => {
    const active = !!selected[asset.id];
    if (!active && queueAssets.length >= MAX_QUEUE && !queueAssets.some(item => item.id === asset.id)) {
      setError("Backup in batches of up to " + MAX_QUEUE.toLocaleString() + " items. Complete this batch before selecting more.");
      return;
    }
    setSelected(current => ({ ...current, [asset.id]: !active }));
    if (active) setQueueAssets(current => current.filter(item => item.id !== asset.id));
    else setQueueAssets(current => current.some(item => item.id === asset.id) ? current : [...current, asset]);
  };

  const selectLoaded = () => {
    const byId = new Map(queueAssets.map(asset => [asset.id, asset]));
    for (const asset of assets) byId.set(asset.id, asset);
    if (byId.size > MAX_QUEUE) {
      setError("Select up to " + MAX_QUEUE.toLocaleString() + " items per batch. Finish the current batch first.");
      return;
    }
    setSelected(current => ({ ...current, ...Object.fromEntries(assets.map(asset => [asset.id, true])) }));
    setQueueAssets([...byId.values()]);
  };

  const removeFromQueue = (id: string) => {
    setSelected(current => ({ ...current, [id]: false }));
    setQueueAssets(current => current.filter(asset => asset.id !== id));
  };

  const upload = async () => {
    if (!baseUrl || !mobileToken || !computerReady || selectedAssets.length === 0 || busy) return;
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
          headers: mobileToken ? { "X-OCD-Token": mobileToken } : {},
          mimeType: asset.mediaType === MediaLibrary.MediaType.video ? "video/mp4" : "image/jpeg",
          parameters: { relativePath: asset.filename, assetId: asset.id, createdAt: String(asset.creationTime) },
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
        removeFromQueue(asset.id);
        setProgress("Uploaded " + complete + " of " + selectedAssets.length);
      }
      setProgress("All " + complete + " selected files are safely in the computer inbox.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Upload stopped. Completed files remain in the inbox; retry the remaining selection.");
    } finally { setBusy(false); }
  };

  const copyToDrive = async () => {
    if (!directDriveUri || selectedAssets.length === 0 || busy) return;
    setBusy(true); setError(""); setUploaded(0);
    let complete = 0;
    let duplicates = 0;
    try {
      const root = new Directory(directDriveUri);
      const backupDir = new Directory(root, "OCD Manager");
      backupDir.create({ idempotent: true, intermediates: true });

      setProgress("Checking existing backup files for duplicates…");
      const index = await loadDriveIndex(backupDir, count => setProgress("Indexing existing backup · " + count.toLocaleString() + " media files checked…"));
      for (const asset of selectedAssets) {
        setProgress("Verifying " + asset.filename);
        const info = await MediaLibrary.getAssetInfoAsync(asset);
        const localUri = (info as { localUri?: string; uri?: string }).localUri || (info as { uri?: string }).uri;
        if (!localUri) throw new Error("The original file for " + asset.filename + " is not available on this device.");
        const source = new File(localUri);
        const sourceHash = await source.digest("SHA-256");

        // The index is a hint, never proof: re-hash the referenced destination
        // before skipping. This detects removed, replaced, or modified files.
        const indexedUri = index.entries[sourceHash];
        if (indexedUri) {
          const indexedFile = resolveIndexedFile(backupDir, indexedUri);
          if (indexedFile?.exists && await indexedFile.digest("SHA-256") === sourceHash) {
            duplicates += 1;
            removeFromQueue(asset.id);
            setProgress("Already backed up · " + asset.filename);
            continue;
          }
          delete index.entries[sourceHash];
        }

        const ext = asset.filename.includes(".") ? "." + asset.filename.split(".").pop() : "";
        const stem = ext ? asset.filename.slice(0, -ext.length) : asset.filename;
        let finished = false;
        for (let suffix = 0; suffix < 1000; suffix++) {
          const name = suffix === 0 ? asset.filename : stem + " (" + suffix + ")" + ext;
          const destination = new File(backupDir, name);
          if (destination.exists) {
            const existingHash = await destination.digest("SHA-256");
            if (existingHash === sourceHash) {
              index.entries[sourceHash] = destination.name;
              await saveDriveIndex(backupDir, index);
              duplicates += 1;
              removeFromQueue(asset.id);
              finished = true;
              break;
            }
            continue;
          }
          await source.copy(destination);
          const copiedHash = await destination.digest("SHA-256");
          if (copiedHash !== sourceHash) {
            destination.delete();
            throw new Error(name + " failed SHA-256 verification. The phone original was kept.");
          }
          index.entries[sourceHash] = destination.name;
          await saveDriveIndex(backupDir, index);
          complete += 1;
          setUploaded(complete);
          removeFromQueue(asset.id);
          finished = true;
          break;
        }
        if (!finished) throw new Error("Could not find a free file name for " + asset.filename);
        setProgress("Verified " + (complete + duplicates) + " of " + selectedAssets.length + " · " + asset.filename);
      }
      setProgress("Verified " + complete + " copied file(s); " + duplicates + " identical file(s) were already present.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "External-drive copy stopped. Phone originals are unchanged; retrying is safe.");
    } finally { setBusy(false); }
  };

  return (
    <Screen title="Choose media" subtitle="Select photos and videos in batches of up to 1,000. Originals on this phone are never deleted.">
      {!baseUrl && !directDriveUri ? <EmptyState title="Choose a destination" detail="Connect your computer in Settings or select an external drive in Devices." /> : null}
      <Panel>
        <View style={styles.summary}>
          <View>
            <Label>Selected</Label>
            <Text style={[styles.count, { color: theme.text }]}>{selectedAssets.length}</Text>
          </View>
          <Pressable onPress={selectLoaded} disabled={assets.length === 0 || busy}>
            <Text style={{ color: theme.text, fontWeight: "700" }}>Select loaded</Text>
          </Pressable>
        </View>
        <Pressable onPress={upload} disabled={!baseUrl || !mobileToken || !computerReady || selectedAssets.length === 0 || busy} style={[styles.upload, { backgroundColor: theme.text, opacity: selectedAssets.length && baseUrl && mobileToken && computerReady ? 1 : 0.4 }]}>
          <Text style={{ color: theme.background, fontWeight: "700" }}>Copy selected to computer</Text>
        </Pressable>
        {!computerReady ? <Text style={{ color: theme.muted, fontSize: 11 }}>Pair with OCD and configure a computer inbox to enable network backup.</Text> : null}
        <Pressable onPress={copyToDrive} disabled={!directDriveUri || selectedAssets.length === 0 || busy} style={[styles.upload, { backgroundColor: theme.surfaceAlt, opacity: selectedAssets.length && directDriveUri ? 1 : 0.4 }]}>
          <Text style={{ color: theme.text, fontWeight: "700" }}>Copy selected to USB / external drive</Text>
        </Pressable>
        {!directDriveUri ? <Text style={{ color: theme.muted, fontSize: 11 }}>Choose an external folder in Devices to enable direct backup.</Text> : null}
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
              <Pressable onPress={() => toggle(item)} style={[styles.tile, { borderColor: active ? theme.text : "transparent" }]}>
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
