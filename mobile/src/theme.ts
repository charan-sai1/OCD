import { useColorScheme } from "react-native";

const light = {
  background: "#F4F4F2",
  surface: "#FFFFFF",
  surfaceAlt: "#ECECE9",
  text: "#171717",
  muted: "#777873",
  border: "#E2E2DE",
  accent: "#171717",
  danger: "#B74338",
  success: "#347A57"
};

const dark = {
  background: "#111210",
  surface: "#1B1C19",
  surfaceAlt: "#252622",
  text: "#F2F2EE",
  muted: "#A0A198",
  border: "#30312C",
  accent: "#F2F2EE",
  danger: "#F18B80",
  success: "#7BC49B"
};

export function useTheme() {
  return useColorScheme() === "dark" ? dark : light;
}
