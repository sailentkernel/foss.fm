import { createContext, useEffect, useLayoutEffect, useState } from "react";
import { legacyThemes, seasonalThemes } from "../themes";
import type { Season } from "../themes";

const palettes = {
  default: { label: "Default", light: ["#f8f7ff", "#1b1b29", "#4e58a5"], dark: ["#14151e", "#e7e5f2", "#bdc3ff"] },
  gruvbox: { label: "Gruvbox", light: ["#fbf1c7", "#3c3836", "#076678"], dark: ["#282828", "#ebdbb2", "#83a598"] },
  nord: { label: "Nord", light: ["#eceff4", "#2e3440", "#426780"], dark: ["#2e3440", "#eceff4", "#88c0d0"] },
  catppuccin: { label: "Catppuccin", light: ["#eff1f5", "#4c4f69", "#8839ef"], dark: ["#1e1e2e", "#cdd6f4", "#cba6f7"] },
  everforest: { label: "Everforest", light: ["#f3f3df", "#414a3e", "#48683a"], dark: ["#2d353b", "#d3c6aa", "#a7c080"] },
};
const allPalettes = { ...palettes, ...seasonalThemes };
const classicDefault = { light: ["#ffffff", "#272727", "#444444"], dark: ["#242424", "#eeeeee", "#d8d8d8"] };
const studioDefault = { light: ["#f2f5f7", "#192835", "#244f7c"], dark: ["#181e25", "#eef4fa", "#b0d6ff"] };
const interfaceStyles = { material: "Material You", classic: "Classic", studio: "Studio" } as const;
export const StudioMode = createContext(false);
const fonts = {
  default: ["Interface default", ""],
  system: ["System sans", "system-ui, sans-serif"],
  sans: ["DM Sans", "'DM Sans', sans-serif"],
  serif: ["Serif", "'DM Serif Display', Georgia, serif"],
  mono: ["Monospace", "'IBM Plex Mono', monospace"],
};
type Mode = "system" | "light" | "dark";
type Palette = keyof typeof allPalettes;
type Font = keyof typeof fonts;
const artworkShapes = { rounded: "Padded square", circle: "Circle", square: "Square", cross: "Padded X" } as const;
type ArtworkShape = keyof typeof artworkShapes;
const artworkShape = (value?: ArtworkShape) => value && Object.hasOwn(artworkShapes, value) ? value : "rounded";

type Appearance = {
  artistShape: ArtworkShape;
  albumShape: ArtworkShape;
  interfaceStyle: keyof typeof interfaceStyles;
  mode: Mode;
  palette: Palette | string;
  font: Font;
  layout: "sidebar" | "top";
  nav: string;
  background: string;
  foreground: string;
  accent: string;
};
const defaults: Appearance = {
  interfaceStyle: "material", mode: "system", palette: "default", font: "default", layout: "sidebar", nav: "",
  background: "", foreground: "", accent: "", artistShape: "rounded", albumShape: "rounded",
};
const modes: Mode[] = ["system", "light", "dark"];
const isHex = (value: unknown): value is string => typeof value === "string" && /^#[\da-f]{6}$/i.test(value);
const interfaceStyle = (value?: string): Appearance["interfaceStyle"] =>
  typeof value === "string" && Object.hasOwn(interfaceStyles, value) ? value as Appearance["interfaceStyle"] : defaults.interfaceStyle;

export function stored(key: string, fallback: string) {
  try { return localStorage.getItem(key) || fallback; } catch { return fallback; }
}

export function keep(key: string, value: string) {
  try { localStorage.setItem(key, value); } catch { /* Storage may be disabled. */ }
}

function load(key: string): Appearance {
  const legacy = stored(key + "theme", "");
  try {
    const value = JSON.parse(stored(key + "appearance", "{}")) as Partial<Appearance>;
    return {
      ...defaults,
      artistShape: artworkShape(value.artistShape),
      albumShape: artworkShape(value.albumShape),
      interfaceStyle: interfaceStyle(value.interfaceStyle),
      mode: value.mode && modes.includes(value.mode) ? value.mode : defaults.mode,
      palette: typeof value.palette === "string" ? value.palette : legacy || defaults.palette,
      font: value.font && Object.hasOwn(fonts, value.font) ? value.font : defaults.font,
      layout: value.layout === "top" ? "top" : "sidebar",
      nav: isHex(value.nav) ? value.nav : defaults.nav,
      background: isHex(value.background) ? value.background : "",
      foreground: isHex(value.foreground) ? value.foreground : "",
      accent: isHex(value.accent) ? value.accent : "",
    };
  } catch { return defaults; }
}

function channels(color: string) {
  return color.slice(1).match(/../g)!.map((channel) => parseInt(channel, 16));
}

function luminance(color: string) {
  const [red, green, blue] = channels(color).map((channel) => {
    const value = channel / 255;
    return value <= .04045 ? value / 12.92 : ((value + .055) / 1.055) ** 2.4;
  });
  return red * .2126 + green * .7152 + blue * .0722;
}

function contrast(a: string, b: string) {
  const first = luminance(a);
  const second = luminance(b);
  return (Math.max(first, second) + .05) / (Math.min(first, second) + .05);
}

function mix(a: string, b: string, weight: number) {
  const other = channels(b);
  return "#" + channels(a).map((channel, i) => Math.round(channel * weight + other[i] * (1 - weight))
    .toString(16).padStart(2, "0")).join("");
}

function contrastingInk(color: string) {
  return contrast(color, "#000000") >= contrast(color, "#ffffff") ? "#000000" : "#ffffff";
}

function navigationColors(bg: string) {
  const ink = contrastingInk(bg);
  const surface = (weight: number) => {
    const candidate = mix(bg, ink, weight);
    return contrast(candidate, ink) >= 4.5 ? candidate : mix(bg, contrastingInk(ink), weight);
  };
  const hover = surface(.9);
  const active = surface(.82);
  const softInk = mix(ink, bg, .8);
  const muted = [bg, hover, active].every((color) => contrast(color, softInk) >= 4.5) ? softInk : ink;
  return { "--nav-bg": bg, "--nav-ink": ink, "--nav-muted": muted, "--nav-hover": hover, "--nav-active": active,
    "--nav-line": mix(bg, ink, .75) };
}

export function useAppearance(username?: string) {
  const key = username ? "viewer:" + username + ":" : "viewer:";
  const [saved, setSaved] = useState(() => ({ key, value: load(key) }));
  const value = saved.key === key ? saved.value : load(key);
  const [systemDark, setSystemDark] = useState(() => window.matchMedia?.("(prefers-color-scheme: dark)")?.matches ?? false);
  useEffect(() => {
    const media = window.matchMedia?.("(prefers-color-scheme: dark)");
    if (!media) return;
    const change = () => setSystemDark(media.matches);
    media.addEventListener("change", change);
    return () => media.removeEventListener("change", change);
  }, []);

  const legacy = legacyThemes.find((theme) => theme.id === value.palette);
  const season = Object.hasOwn(seasonalThemes, value.palette) ? value.palette as Season : undefined;
  const mode = legacy?.mode ?? (value.mode === "system" ? (systemDark ? "dark" : "light") : value.mode);
  const classic = value.interfaceStyle === "classic";
  const studio = value.interfaceStyle === "studio";
  const palette = Object.hasOwn(allPalettes, value.palette) ? allPalettes[value.palette as Palette] : palettes.default;
  const defaultPalette = classic ? classicDefault : studio ? studioDefault : palettes.default;
  const [bg, ink, accent] = legacy
    ? [legacy.colors.bg, legacy.colors.ink, legacy.colors.accent]
    : (palette === palettes.default ? defaultPalette : palette)[mode];
  const colors = {
    background: value.background || bg,
    foreground: value.foreground || ink,
    accent: value.accent || accent,
  };

  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset.themeMode = mode;
    // Studio shares the Material layout primitives and overrides their presentation.
    root.dataset.interfaceStyle = classic ? "classic" : "material";
    root.toggleAttribute("data-studio", studio);
    root.dataset.artistArtwork = value.artistShape;
    root.dataset.albumArtwork = value.albumShape;
    root.style.setProperty("--bg", colors.background);
    root.style.setProperty("--ink", colors.foreground);
    root.style.setProperty("--accent", colors.accent);
    root.style.setProperty("--accent-ink", contrastingInk(colors.accent));
    root.style.setProperty("--ui-font", fonts[value.font][1]);
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", colors.background);
  }, [mode, colors.background, colors.foreground, colors.accent, value.font, classic, studio, value.artistShape, value.albumShape]);

  function change(next: Partial<Appearance>) {
    const updated = { ...value, ...next };
    setSaved({ key, value: updated });
    keep(key + "appearance", JSON.stringify(updated));
    // The signed-out screens have their own device appearance.
    keep("viewer:appearance", JSON.stringify(updated));
  }
  const navigationColor = value.nav || (classic ? "#000000" : mix(colors.background, colors.accent, .93));
  return { value, change, colors, season, navigationColor,
    navigationColors: classic || value.nav ? navigationColors(navigationColor) : undefined };
}

export type AppearanceSettings = ReturnType<typeof useAppearance>;

function ColorField({ label, color, onChange }: { label: string; color: string; onChange: (value: string) => void }) {
  const [draft, setDraft] = useState<string | null>(null);
  return <span className="color-field">
    <input type="color" aria-label={label} value={color} onChange={(event) => {
      setDraft(null);
      onChange(event.target.value);
    }} />
    <input type="text" aria-label={label + " hex color"} value={draft ?? color}
      aria-invalid={draft !== null && !isHex(draft)} maxLength={7}
      onBlur={() => setDraft(null)} onChange={(event) => {
        const next = event.target.value;
        setDraft(next);
        if (isHex(next)) onChange(next);
      }} />
  </span>;
}

export function AppearancePreferences({ appearance }: { appearance: AppearanceSettings }) {
  const { value, change, colors } = appearance;
  return <section className="preference-section" aria-labelledby="appearance-preferences">
      <h2 id="appearance-preferences">Appearance</h2>
      <p>Changes are saved on this device.</p>
      <label className="preference-row">Interface style
        <select id="appearance-style" value={value.interfaceStyle} onChange={event => change({ interfaceStyle: interfaceStyle(event.target.value) })}>
          {Object.entries(interfaceStyles).map(([id, label]) => <option key={id} value={id}>{label}</option>)}
        </select>
      </label>
      <div className="mode-control">
        <span id="theme-mode-label">Mode</span>
        <div id="theme-mode" className="theme-choices" role="group" aria-labelledby="theme-mode-label">
          {modes.map((mode) => <button className="theme-choice" aria-pressed={value.mode === mode} key={mode}
            onClick={() => change({ mode, palette: Object.hasOwn(allPalettes, value.palette) ? value.palette : "default" })}>
            <span className={"theme-swatch " + mode} aria-hidden="true"><i/><b/><em/></span>{mode[0].toUpperCase() + mode.slice(1)}
          </button>)}
        </div>
      </div>
      <label className="preference-row">Theme
        <select id="appearance-theme" value={value.palette} onChange={(event) => change({ palette: event.target.value })}>
          {Object.entries(palettes).map(([id, palette]) => <option key={id} value={id}>{palette.label}</option>)}
          <optgroup label="Seasonal themes">
            {Object.entries(seasonalThemes).map(([id, palette]) => <option key={id} value={id}>{palette.label}</option>)}
          </optgroup>
          <optgroup label="Viewer themes">
            {legacyThemes.map((theme) => <option key={theme.id} value={theme.id}>{theme.label}</option>)}
          </optgroup>
        </select>
      </label>
      <label className="preference-row">Font
        <select id="appearance-font" value={value.font} onChange={(event) => change({ font: event.target.value as Font })}>
          {Object.entries(fonts).map(([id, [label]]) => <option key={id} value={id}>{label}</option>)}
        </select>
      </label>
      <details className="custom-colors">
        <summary id="appearance-colors">Custom colors <small>Accent, background and text</small></summary>
        {(["accent", "background", "foreground"] as const).map((name) => <div className="preference-row" key={name}>
          {name === "foreground" ? "Text" : name[0].toUpperCase() + name.slice(1)}
          <ColorField label={name === "foreground" ? "Text" : name[0].toUpperCase() + name.slice(1)}
            color={colors[name]} onChange={(color) => change({ [name]: color })} />
        </div>)}
        {contrast(colors.background, colors.foreground) < 4.5 && <p role="status">Text and background have low contrast.</p>}
      </details>
      <button id="appearance-reset" className="text-link" onClick={() => change({
        interfaceStyle: defaults.interfaceStyle, mode: defaults.mode, palette: defaults.palette,
        font: defaults.font, accent: "", background: "", foreground: "",
        artistShape: defaults.artistShape, albumShape: defaults.albumShape,
      })}>Reset appearance</button>
  </section>;
}

export function ArtworkPreferences({ appearance }: { appearance: AppearanceSettings }) {
  const { value, change } = appearance;
  return <section className="preference-section" aria-labelledby="artwork-preferences">
    <h2 id="artwork-preferences">Artwork shapes</h2>
    {([["artistShape", "Artist photos"], ["albumShape", "Album covers"]] as const).map(([field, label]) =>
      <fieldset id={field === "artistShape" ? "artist-artwork-shape" : "album-artwork-shape"} className="artwork-shape-picker" key={field}>
        <legend>{label}</legend>
        <div className="artwork-shape-choices">
          {Object.entries(artworkShapes).map(([shape, name]) =>
            <button type="button" className="theme-choice" key={shape} aria-pressed={value[field] === shape}
              onClick={() => change({ [field]: shape })}>
              <span className="artwork-shape-swatch" data-shape={shape} aria-hidden="true" />{name}
            </button>)}
        </div>
      </fieldset>)}
  </section>;
}

export function NavigationPreferences({ appearance }: { appearance: AppearanceSettings }) {
  const { value, change, navigationColor } = appearance;
  return <section className="preference-section" aria-labelledby="navigation-preferences">
      <h2 id="navigation-preferences">Navigation</h2>
      <label className="preference-row">Layout
        <select id="navigation-layout" value={value.layout} onChange={(event) => change({ layout: event.target.value === "top" ? "top" : "sidebar" })}>
          <option value="sidebar">{value.interfaceStyle === "classic" ? "Sidebar" : "Sidebar / bottom bar"}</option><option value="top">Top navigation</option>
        </select>
      </label>
      <div id="navigation-color" className="preference-row">Color
        <ColorField label="Navigation color" color={navigationColor} onChange={(nav) => change({ nav })} />
      </div>
      <button className="text-link" disabled={!value.nav} onClick={() => change({ nav: defaults.nav })}>Use theme color</button>
  </section>;
}
