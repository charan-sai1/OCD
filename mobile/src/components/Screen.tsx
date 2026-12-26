import React from "react";
import { ScrollView, StyleSheet, Text, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { useTheme } from "../theme";

export function Screen({ title, subtitle, children, scroll = true }: React.PropsWithChildren<{
  title: string;
  subtitle?: string;
  scroll?: boolean;
}>) {
  const theme = useTheme();
  const body = (
    <View style={[styles.content, !scroll && styles.fill]}>
      <Text style={[styles.title, { color: theme.text }]}>{title}</Text>
      {subtitle ? <Text style={[styles.subtitle, { color: theme.muted }]}>{subtitle}</Text> : null}
      {children}
    </View>
  );
  return (
    <SafeAreaView style={[styles.safe, { backgroundColor: theme.background }]} edges={["top"]}>
      {scroll ? <ScrollView contentContainerStyle={styles.scroll} showsVerticalScrollIndicator={false}>{body}</ScrollView> : body}
    </SafeAreaView>
  );
}

export function Panel({ children }: React.PropsWithChildren) {
  const theme = useTheme();
  return <View style={[styles.panel, { backgroundColor: theme.surface, borderColor: theme.border }]}>{children}</View>;
}

export function Label({ children }: React.PropsWithChildren) {
  const theme = useTheme();
  return <Text style={[styles.label, { color: theme.muted }]}>{children}</Text>;
}

export function EmptyState({ title, detail }: { title: string; detail: string }) {
  const theme = useTheme();
  return (
    <View style={styles.empty}>
      <Text style={[styles.emptyTitle, { color: theme.text }]}>{title}</Text>
      <Text style={[styles.subtitle, { color: theme.muted, textAlign: "center" }]}>{detail}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  safe: { flex: 1 },
  scroll: { paddingBottom: 28 },
  content: { paddingHorizontal: 20, paddingTop: 16, gap: 14 },
  fill: { flex: 1 },
  title: { fontSize: 30, lineHeight: 36, fontWeight: "700", letterSpacing: -0.8 },
  subtitle: { fontSize: 13, lineHeight: 19 },
  panel: { borderWidth: 1, borderRadius: 20, padding: 16, gap: 12 },
  label: { fontSize: 11, fontWeight: "700", letterSpacing: 1.1, textTransform: "uppercase" },
  empty: { minHeight: 180, alignItems: "center", justifyContent: "center", padding: 24, gap: 8 },
  emptyTitle: { fontSize: 16, fontWeight: "700" }
});
