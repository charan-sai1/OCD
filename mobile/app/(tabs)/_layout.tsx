import { Tabs } from "expo-router";
import { Text } from "react-native";
import { useTheme } from "../../src/theme";

const icons: Record<string, string> = {
  index: "▦",
  devices: "▣",
  backups: "↥",
  space: "◉",
  settings: "⚙"
};

export default function TabLayout() {
  const theme = useTheme();
  return (
    <Tabs
      screenOptions={({ route }) => ({
        headerShown: false,
        tabBarActiveTintColor: theme.text,
        tabBarInactiveTintColor: theme.muted,
        tabBarStyle: {
          height: 64,
          paddingTop: 7,
          paddingBottom: 8,
          backgroundColor: theme.surface,
          borderTopColor: theme.border
        },
        tabBarLabelStyle: { fontSize: 10, fontWeight: "600" },
        tabBarIcon: ({ focused, color }) => (
          <Text style={{ color, fontSize: 20, fontWeight: focused ? "700" : "400" }}>
            {icons[route.name] ?? "•"}
          </Text>
        )
      })}
    >
      <Tabs.Screen name="index" options={{ title: "Photos" }} />
      <Tabs.Screen name="devices" options={{ title: "Devices" }} />
      <Tabs.Screen name="backups" options={{ title: "Backups" }} />
      <Tabs.Screen name="space" options={{ title: "Space" }} />
      <Tabs.Screen name="settings" options={{ title: "Settings" }} />
    </Tabs>
  );
}
