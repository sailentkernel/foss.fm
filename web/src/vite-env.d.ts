/// <reference types="vite/client" />
type Theme = {
  id: string;
  label: string;
  mode: "light" | "dark";
  colors: Record<string, string>;
};
declare const THEMES: Theme[];
declare function applyThemeChoice(id: string): Theme;
