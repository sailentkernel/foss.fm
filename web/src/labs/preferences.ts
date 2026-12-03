import { useEffect, useState } from "react";
import { keep, stored } from "../components/Preferences";

export const periodPresets = ["lifetime", "week", "month", "year", "custom"] as const;
export const labDefinitions: Record<string, {
    name: string;
    description: string;
}> = {
    activity: { name: "Activity history", description: "See your listening habits, one day at a time." },
    quilt: { name: "Album quilt", description: "Arrange album covers and export a PNG." },
    velocity: { name: "Artist velocity", description: "Compare cumulative artist plays." },
    pixels: { name: "Listening grid", description: "Daily plays and artist breakdowns." },
    bubbles: { name: "Artist bubbles", description: "Compare artists by share of plays or listening time." },
    wall: { name: "Artist wall", description: "Rank artists and choose how their artwork is displayed." },
    atlas: { name: "Artist map", description: "Explore genre clusters and shared artist credits." },
};

export const wallCounts = [5, 10, 25, 50] as const;
export const mapCounts = [8, 16, 24] as const;
export const velocityPresets = ["7", "30", "90", "365", "custom"] as const;

export type Period = { preset: typeof periodPresets[number]; offset: number; from: string; until: string };
export type WallPreferences = {
  artwork: "album" | "photo" | "fallback";
  sort: "plays" | "seconds" | "recent";
  layout: "gallery" | "list";
  count: typeof wallCounts[number];
  density: "roomy" | "compact";
  fit: "crop" | "whole";
};
export type MapPreferences = { count: typeof mapCounts[number]; genreLinks: boolean; collaborations: boolean };
export type BubbleMeasure = "plays" | "seconds";
export type VelocityPeriod = { preset: typeof velocityPresets[number]; from: string; through: string };

export const defaultPeriod: Period = { preset: "lifetime", offset: 0, from: "", until: "" };

const defaults = {
  remember: true,
  period: defaultPeriod,
  wall: { artwork: "album", sort: "plays", layout: "gallery", count: 10, density: "roomy", fit: "crop" } as WallPreferences,
  map: { count: 24, genreLinks: true, collaborations: true } as MapPreferences,
  bubbles: "plays" as BubbleMeasure,
  activityMonths: 12,
  gridMonth: "",
  velocity: { preset: "365", from: "", through: "" } as VelocityPeriod,
};
export type LabsPreferences = typeof defaults;

function choice<T>(value: unknown, values: readonly T[], fallback: T) {
  return values.includes(value as T) ? value as T : fallback;
}

function calendarDate(value: unknown) {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value) || value.startsWith("0000")) return "";
  const date = new Date(value + "T12:00:00Z");
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value ? value : "";
}

function load(key: string): LabsPreferences {
  try {
    const saved = JSON.parse(stored(key, "{}")) as Partial<LabsPreferences>;
    if (saved.remember === false) return { ...defaults, remember: false };
    const from = calendarDate(saved.period?.from);
    const until = calendarDate(saved.period?.until);
    const offset = saved.period?.offset ?? 0;
    const preset = choice(saved.period?.preset, periodPresets, defaultPeriod.preset);
    const customPeriodValid = from && until && from < until && Date.parse(until) - Date.parse(from) <= 366 * 86400000;
    const velocityFrom = calendarDate(saved.velocity?.from);
    const velocityThrough = calendarDate(saved.velocity?.through);
    const velocityPreset = choice(saved.velocity?.preset, velocityPresets, defaults.velocity.preset);
    return {
      remember: true,
      period: preset === "custom" && !customPeriodValid ? defaultPeriod : {
        preset, offset: Number.isInteger(offset) && offset >= 0 && offset <= 120000 ? offset : 0, from, until,
      },
      wall: {
        artwork: choice(saved.wall?.artwork, ["album", "photo", "fallback"], defaults.wall.artwork),
        sort: choice(saved.wall?.sort, ["plays", "seconds", "recent"], defaults.wall.sort),
        layout: choice(saved.wall?.layout, ["gallery", "list"], defaults.wall.layout),
        count: choice(saved.wall?.count, wallCounts, defaults.wall.count),
        density: choice(saved.wall?.density, ["roomy", "compact"], defaults.wall.density),
        fit: choice(saved.wall?.fit, ["crop", "whole"], defaults.wall.fit),
      },
      map: {
        count: choice(saved.map?.count, mapCounts, defaults.map.count),
        genreLinks: saved.map?.genreLinks !== false,
        collaborations: saved.map?.collaborations !== false,
      },
      bubbles: choice(saved.bubbles, ["plays", "seconds"], defaults.bubbles),
      activityMonths: choice(saved.activityMonths, [3, 6, 12], defaults.activityMonths),
      gridMonth: typeof saved.gridMonth === "string" && /^\d{4}-(0[1-9]|1[0-2])$/.test(saved.gridMonth) &&
        saved.gridMonth >= "0001-01" && saved.gridMonth <= "9999-11" ? saved.gridMonth : "",
      velocity: velocityPreset === "custom" && (!velocityFrom || !velocityThrough) ? defaults.velocity : {
        preset: velocityPreset, from: velocityFrom, through: velocityThrough,
      },
    };
  } catch {
    return defaults;
  }
}

export function useLabsPreferences(key: string) {
  const [preferences, setPreferences] = useState(() => load(key));
  useEffect(() => {
    keep(key, JSON.stringify(preferences.remember ? preferences : { remember: false }));
  }, [key, preferences]);
  const change = (patch: Partial<LabsPreferences>) => setPreferences(previous => ({ ...previous, ...patch }));
  return [preferences, change] as const;
}
