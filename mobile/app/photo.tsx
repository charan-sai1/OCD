import React, { useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Image, Pressable, StyleSheet, Text, View } from "react-native";
import { useLocalSearchParams, useRouter } from "expo-router";
import { VideoView, useVideoPlayer } from "expo-video";
import { apiGet, apiPost, PhotoItem, thumbnailUrl, originalUrl, formatBytes } from "../src/api/client";
import { Screen, Panel, EmptyState, Label } from "../src/components/Screen";
import { useConnection } from "../src/state/ConnectionProvider";
import { useTheme } from "../src/theme";

type PhotoDetail = PhotoItem & {
  make?: string; model?: string; iso?: number; fnumber?: number;
  exposure?: number; focal?: number; lat?: number; lon?: number;
};

export default function PhotoViewerScreen() {
  const router = useRouter();
  const theme = useTheme();
  const { baseUrl, mobileToken } = useConnection();
  const params = useLocalSearchParams<{ key: string }>();
  const key = Array.isArray(params.key) ? params.key[0] : params.key;
  const [item, setItem] = useState<PhotoDetail | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const videoSource = useMemo(() => {
    if (!baseUrl || !key || item?.kind !== "video") return null;
    const headers: Record<string, string> = {};
    if (mobileToken) headers["X-OCD-Token"] = mobileToken;
    return { uri: originalUrl(baseUrl, { key }), headers };
  }, [baseUrl, key, item?.kind, mobileToken]);
  const player = useVideoPlayer(null, player => { player.loop = false; });

  useEffect(() => {
    if (!videoSource) return;
    player.replaceAsync(videoSource).catch(e => setError(e instanceof Error ? e.message : "Could not load this video."));
  }, [videoSource, player]);

  useEffect(() => {
    if (!baseUrl || !key) return;
    let active = true;
    apiGet<{ item: PhotoDetail }>({ baseUrl, token: mobileToken }, "/api/item?k=" + encodeURIComponent(key))
      .then(result => { if (active) setItem(result.item); })
      .catch(e => { if (active) setError(e instanceof Error ? e.message : "Could not open this item."); });
    return () => { active = false; };
  }, [baseUrl, key, mobileToken]);

  const toggleFavorite = async () => {
    if (!item || busy) return;
    setBusy(true); setError("");
    try {
      const fav = !item.fav;
      await apiPost({ baseUrl, token: mobileToken }, "/api/fav", { key: item.key, on: fav });
      setItem({ ...item, fav });
    } catch (e) { setError(e instanceof Error ? e.message : "Could not update favorite."); }
    finally { setBusy(false); }
  };

  return (
    <Screen title={item?.name ?? "Media"} subtitle={item ? item.kind.toUpperCase() + " · " + formatBytes(item.size) : "Opening your library item…"}>
      <Pressable onPress={() => router.back()} style={styles.back}><Text style={{ color: theme.muted }}>‹  Back to Photos</Text></Pressable>
      {!baseUrl ? <EmptyState title="Connect your computer" detail="Set your desktop address in Settings to open this item." /> : null}
      {error ? <Text style={{ color: theme.danger }}>{error}</Text> : null}
      {!item && !error ? <ActivityIndicator color={theme.text} /> : null}
      {item?.kind === "video" && baseUrl ? (
        <VideoView player={player} style={styles.video} nativeControls fullscreenOptions={{ enable: true }} contentFit="contain" />
      ) : item && baseUrl ? (
        <Image source={{ uri: thumbnailUrl(baseUrl, item, 1800), headers: mobileToken ? { "X-OCD-Token": mobileToken } : {} }} resizeMode="contain" style={[styles.photo, { backgroundColor: theme.surfaceAlt }]} />
      ) : null}
      {item ? <Panel>
        <View style={styles.row}>
          <View style={{ flex: 1 }}>
            <Label>Details</Label>
            <Text style={{ color: theme.text, fontSize: 13 }}>{item.w} × {item.h}</Text>
            <Text style={{ color: theme.muted, fontSize: 12 }}>{item.shot ? new Date(item.shot * 1000).toLocaleString() : "Date not available"}</Text>
            {item.make || item.model ? <Text style={{ color: theme.muted, fontSize: 12 }}>{[item.make, item.model].filter(Boolean).join(" ")}</Text> : null}
            <Text style={{ color: theme.muted, fontSize: 11 }}>{item.dir}</Text>
          </View>
          <Pressable onPress={toggleFavorite} disabled={busy} style={[styles.favorite, { borderColor: theme.border }]}>
            <Text style={{ color: theme.text, fontSize: 18 }}>{item.fav ? "★" : "☆"}</Text>
            <Text style={{ color: theme.text, fontSize: 11 }}>{item.fav ? "Saved" : "Favorite"}</Text>
          </Pressable>
        </View>
      </Panel> : null}
    </Screen>
  );
}

const styles = StyleSheet.create({
  back: { paddingVertical: 4 },
  photo: { width: "100%", aspectRatio: 1, borderRadius: 14 },
  video: { width: "100%", aspectRatio: 16 / 9, borderRadius: 14, backgroundColor: "#000" },
  row: { flexDirection: "row", alignItems: "flex-start", gap: 12 },
  favorite: { borderWidth: 1, borderRadius: 14, minWidth: 76, minHeight: 64, alignItems: "center", justifyContent: "center", gap: 3 }
});
