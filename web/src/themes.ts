// Retain the appearance choices saved by earlier Viewer versions.
export const legacyThemes = [
  { id: "dark", label: "Signal", mode: "dark", colors: { bg: "#20231f", ink: "#e1e5d9", accent: "#c9df8c" } },
  { id: "graphite", label: "Graphite", mode: "dark", colors: { bg: "#242527", ink: "#e5e6e8", accent: "#d1d6df" } },
  { id: "obsidian", label: "Obsidian", mode: "dark", colors: { bg: "#141414", ink: "#eee8dc", accent: "#e9bb77" } },
  { id: "forest", label: "Forest", mode: "dark", colors: { bg: "#14281f", ink: "#e0ede1", accent: "#a6dfb8" } },
  { id: "dusk", label: "Dusk", mode: "dark", colors: { bg: "#2a2331", ink: "#eee2ee", accent: "#dfb2e2" } },
  { id: "light", label: "Daylight", mode: "light", colors: { bg: "#f6f6ee", ink: "#2c3827", accent: "#4e6b32" } },
  { id: "sand", label: "Sand", mode: "light", colors: { bg: "#f5eddf", ink: "#493a27", accent: "#98602c" } },
  { id: "sage", label: "Sage", mode: "light", colors: { bg: "#edf3e7", ink: "#2c412d", accent: "#456d42" } },
  { id: "lavender", label: "Lavender", mode: "light", colors: { bg: "#f2eef8", ink: "#40304f", accent: "#775194" } },
  { id: "rose", label: "Rose", mode: "light", colors: { bg: "#fbf0ef", ink: "#503038", accent: "#9d4d65" } },
] as const;

export const seasonalThemes = {
  christmas: { label: "Christmas", light: ["#f3f8f6", "#142d26", "#9d2441"], dark: ["#111e1b", "#f6f0e6", "#ff8c9a"] },
  halloween: { label: "Halloween", light: ["#f6f0fa", "#30203b", "#9f3c16"], dark: ["#191322", "#f6e6ed", "#ffb164"] },
} as const;

export type Season = keyof typeof seasonalThemes;
