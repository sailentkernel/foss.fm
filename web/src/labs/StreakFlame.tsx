import type { CSSProperties } from "react";
import "./streak-flame.css";

type FlameStage = {
  days: number;
  name: string;
  shape: "ash" | "spark" | "curl" | "torch" | "split" | "flare" | "crown" | "nova";
  colors: readonly [edge: string, body: string, core: string];
  size: number;
  sparks: number;
  tempo: number;
};

const stages: readonly FlameStage[] = [
  { days: 0, name: "Ash", shape: "ash", colors: ["#58545d", "#8a8291", "#b6abb9"], size: .68, sparks: 0, tempo: 0 },
  { days: 1, name: "Spark", shape: "spark", colors: ["#d34425", "#f57b43", "#ffdb94"], size: .65, sparks: 0, tempo: 2.8 },
  { days: 2, name: "Ember", shape: "spark", colors: ["#a8272c", "#eb5140", "#ffa867"], size: .76, sparks: 1, tempo: 2.6 },
  { days: 3, name: "Kindling", shape: "curl", colors: ["#c54b1d", "#ff9a32", "#ffe5a0"], size: .77, sparks: 2, tempo: 2.4 },
  { days: 5, name: "Candlelight", shape: "torch", colors: ["#e46e1a", "#ffbf41", "#fff3be"], size: .81, sparks: 1, tempo: 2.9 },
  { days: 7, name: "Campfire", shape: "split", colors: ["#ce442b", "#ff8f2b", "#ffe49a"], size: .85, sparks: 3, tempo: 2.3 },
  { days: 10, name: "Copper", shape: "curl", colors: ["#982f28", "#ec7752", "#ffc69d"], size: .9, sparks: 3, tempo: 2.1 },
  { days: 14, name: "Bonfire", shape: "flare", colors: ["#c92742", "#ff624a", "#ffd467"], size: .92, sparks: 4, tempo: 2 },
  { days: 21, name: "Forge", shape: "crown", colors: ["#ab2239", "#fc4763", "#ffb578"], size: .94, sparks: 4, tempo: 1.8 },
  { days: 30, name: "Gold", shape: "torch", colors: ["#b9690d", "#ffca38", "#fff4aa"], size: .99, sparks: 5, tempo: 2.5 },
  { days: 45, name: "Rose", shape: "curl", colors: ["#a62371", "#fa648f", "#ffd0d6"], size: 1, sparks: 4, tempo: 2.7 },
  { days: 60, name: "Amethyst", shape: "split", colors: ["#6632be", "#ad6cfc", "#f2cbff"], size: 1.01, sparks: 5, tempo: 2.3 },
  { days: 75, name: "Ultraviolet", shape: "flare", colors: ["#422baf", "#8066ff", "#d7caff"], size: 1.02, sparks: 5, tempo: 1.9 },
  { days: 90, name: "Blue fire", shape: "torch", colors: ["#1556bd", "#38a8ff", "#bbecff"], size: 1.04, sparks: 5, tempo: 2.2 },
  { days: 120, name: "Glacier", shape: "crown", colors: ["#2477a5", "#63dbf7", "#e8ffff"], size: 1.07, sparks: 5, tempo: 2.7 },
  { days: 150, name: "Jade", shape: "curl", colors: ["#177452", "#3fc994", "#b3ffd9"], size: 1.08, sparks: 5, tempo: 2.4 },
  { days: 180, name: "Aurora", shape: "nova", colors: ["#4f43c0", "#38c6b6", "#cbffd6"], size: 1.09, sparks: 6, tempo: 2.8 },
  { days: 210, name: "Lime", shape: "split", colors: ["#3f821c", "#92dd42", "#edffc2"], size: 1.1, sparks: 6, tempo: 2.1 },
  { days: 240, name: "Eclipse", shape: "crown", colors: ["#423662", "#ac73db", "#ffe0a8"], size: 1.11, sparks: 6, tempo: 2.9 },
  { days: 300, name: "Solar flare", shape: "flare", colors: ["#c34414", "#ffac32", "#fff9d5"], size: 1.12, sparks: 7, tempo: 1.8 },
  { days: 365, name: "Supernova", shape: "nova", colors: ["#542bc1", "#f467c7", "#fff6d2"], size: 1.14, sparks: 7, tempo: 2.1 },
];

export function flameStageFor(days: number) {
  const next = stages.findIndex(stage => stage.days > days);
  return stages[next === -1 ? stages.length - 1 : Math.max(0, next - 1)];
}

export function streakDays(days: number) {
  return `${days.toLocaleString()} ${days === 1 ? "day" : "days"}`;
}

const sparks = [
  { left: "34%", bottom: "36%", drift: "-14px", delay: "-.3s" },
  { left: "64%", bottom: "44%", drift: "13px", delay: "-1.1s" },
  { left: "49%", bottom: "61%", drift: "5px", delay: "-1.7s" },
  { left: "24%", bottom: "30%", drift: "-12px", delay: "-2.2s" },
  { left: "73%", bottom: "35%", drift: "11px", delay: "-.7s" },
  { left: "43%", bottom: "53%", drift: "-8px", delay: "-2.7s" },
  { left: "57%", bottom: "59%", drift: "9px", delay: "-3.1s" },
];

export function StreakFlame({ stage, motion = "still", paused = false }: {
  stage: FlameStage; motion?: "still" | "once" | "loop"; paused?: boolean;
}) {
  const [edge, body, core] = stage.colors;
  const style = {
    "--flame-edge": edge,
    "--flame-body": body,
    "--flame-core": core,
    "--flame-size": stage.size,
    "--flame-tempo": `${stage.tempo}s`,
  } as CSSProperties;

  return <span className="streak-flame" data-shape={stage.shape} data-motion={stage.days > 0 ? motion : "still"}
    data-paused={paused} style={style} aria-hidden="true">
    <span className="streak-flame-glow" />
    <span className="streak-flame-body" />
    <span className="streak-flame-core" />
    {motion !== "still" && sparks.slice(0, stage.sparks).map(({ left, bottom, drift, delay }) =>
      <span key={left} className="streak-flame-spark" style={{ left, bottom, "--spark-drift": drift, animationDelay: delay } as CSSProperties} />)}
  </span>;
}

export function FlameGallery({ current }: { current: FlameStage }) {
  return <details className="streak-flame-gallery">
    <summary>Browse streak flames</summary>
    <ul>
      {stages.map(stage => <li key={stage.days} aria-current={current.days === stage.days ? true : undefined}>
        <StreakFlame stage={stage} />
        <span>{stage.name}<small>{streakDays(stage.days)}</small></span>
      </li>)}
    </ul>
  </details>;
}
