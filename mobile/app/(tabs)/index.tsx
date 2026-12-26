import React, { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "expo-router";
import { ActivityIndicator, FlatList, Image, Pressable, StyleSheet, Text, TextInput, View } from "react-native";
import { EmptyState, Screen } from "../../src/components/Screen";
import { apiGet, PhotoItem, thumbnailUrl } from "../../src/api/client";
import { useConnection } from "../../src/state/ConnectionProvider";
import { useTheme } from "../../src/theme";

type GalleryResponse = {
  items: PhotoItem[];
  hasMore: boolean;
  cursor?: { before: number; name: string };
  indexed: number;
  building: boolean;
  stats?: { total: number; images: number; videos: number; bytes: number };
};

export default function PhotosScreen() {
  const router = useRouter();
  const theme = useTheme();
  const { baseUrl, mobileToken } = useConnection();
  const [items, setItems] = useState<PhotoItem[]>([]);
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("");
  const [favoritesOnly, setFavoritesOnly] = useState(false);
  const [cursor, setCursor] = useState<{ before: number; name: string } | undefined>();
  const [hasMore, setHasMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const requestId = useRef(0);
  const loadingMore = useRef(false);

  const load = useCallback(async (reset: boolean) => {
    if (!baseUrl || (!reset && loadingMore.current)) return;
    const id = ++requestId.current;
    if (!reset) loadingMore.current = true;
    setBusy(true);
    setError("");
    try {
      const params = new URLSearchParams({ limit: "72", stats: "1" });
      if (query.trim()) params.set("q", query.trim());
      if (kind) params.set("kind", kind);
      if (favoritesOnly) params.set("fav", "1");
      if (!reset && cursor) {
        params.set("before", String(cursor.before));
        params.set("befname", cursor.name);
      }
      const result = await apiGet<GalleryResponse>({ baseUrl, token: mobileToken }, "/api/photos?" + params.toString());
      if (id !== requestId.current) return;
      setItems(current => reset ? result.items : [...current, ...result.items]);
      setHasMore(result.hasMore);
      setCursor(result.cursor);
    } catch (e) {
      if (id === requestId.current) setError(e instanceof Error ? e.message : "Could not load photos.");
    } finally {
      if (!reset) loadingMore.current = false;
      if (id === requestId.current) setBusy(false);
    }
  }, [baseUrl, cursor, favoritesOnly, kind, query, mobileToken]);

  useEffect(() => { setItems([]); setCursor(undefined); void load(true); }, [baseUrl, kind, favoritesOnly, mobileToken]);
  useEffect(() => {
    const timer = setTimeout(() => { setItems([]); setCursor(undefined); void load(true); }, 250);
    return () => clearTimeout(timer);
  }, [query]);

  const renderItem = ({ item }: { item: PhotoItem }) => (
    <Pressable style={styles.tile} onPress={() => router.push({ pathname: "/photo", params: { key: item.key } })}>
      <Image source={{ uri: thumbnailUrl(baseUrl, item, 420), headers: mobileToken ? { "X-OCD-Token": mobileToken } : {} }} style={styles.image} />
      {item.kind === "video" ? <View style={styles.play}><Text style={styles.playText}>▶</Text></View> : null}
    </Pressable>
  );

  return (
    <Screen title="Photos" subtitle="Your libraries, together. Stored and indexed on your own devices." scroll={false}>
      <TextInput
        value={query}
        onChangeText={setQuery}
        placeholder="Search photos, folders, camera…"
        placeholderTextColor={theme.muted}
        style={[styles.search, { backgroundColor: theme.surface, borderColor: theme.border, color: theme.text }]}
        autoCapitalize="none"
      />
      <View style={styles.filters}>
        {[["", "All"], ["image", "Photos"], ["video", "Videos"]].map(([value, label]) => (
          <Pressable key={value} onPress={() => setKind(value)} style={[styles.filter, { backgroundColor: kind === value ? theme.text : theme.surface, borderColor: theme.border }]}>
            <Text style={{ color: kind === value ? theme.background : theme.text, fontSize: 12, fontWeight: "600" }}>{label}</Text>
          </Pressable>
        ))}
        <Pressable onPress={() => setFavoritesOnly(value => !value)} style={[styles.filter, { backgroundColor: favoritesOnly ? theme.text : theme.surface, borderColor: theme.border }]}>
          <Text style={{ color: favoritesOnly ? theme.background : theme.text, fontSize: 12, fontWeight: "600" }}>★ Favorites</Text>
        </Pressable>
      </View>
      {!baseUrl ? <EmptyState title="Connect your library" detail="Add your OCD desktop address in Settings to browse your photos here." /> :
        error ? <EmptyState title="Could not load library" detail={error} /> :
        items.length === 0 && busy ? <ActivityIndicator color={theme.text} style={{ marginTop: 50 }} /> :
        items.length === 0 ? <EmptyState title="No photos yet" detail="Add a library folder on your computer and refresh its index." /> :
        <FlatList
          data={items}
          keyExtractor={item => item.key}
          renderItem={renderItem}
          numColumns={3}
          style={{ flex: 1 }}
          columnWrapperStyle={styles.row}
          contentContainerStyle={styles.grid}
          onEndReached={() => { if (hasMore && !busy) void load(false); }}
          onEndReachedThreshold={0.5}
        />}
      {busy && items.length > 0 ? <ActivityIndicator color={theme.text} /> : null}
      {error && items.length > 0 ? <Text style={{ color: theme.muted }}>{error}</Text> : null}
    </Screen>
  );
}

const styles = StyleSheet.create({
  search: { height: 48, borderWidth: 1, borderRadius: 15, paddingHorizontal: 15, fontSize: 14 },
  filters: { flexDirection: "row", gap: 8 },
  filter: { borderWidth: 1, paddingHorizontal: 15, paddingVertical: 9, borderRadius: 99 },
  grid: { gap: 3 },
  row: { gap: 3 },
  tile: { flex: 1, aspectRatio: 1, overflow: "hidden", backgroundColor: "#DADAD6", borderRadius: 5 },
  image: { width: "100%", height: "100%" },
  play: { position: "absolute", right: 7, bottom: 7, width: 22, height: 22, borderRadius: 11, backgroundColor: "rgba(0,0,0,0.55)", alignItems: "center", justifyContent: "center" },
  playText: { color: "#FFFFFF", fontSize: 9 }
});
