import { useContext } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { Season } from "../themes";
import "./seasonal-decor.css";
import { StudioMode } from "./Preferences";

const bulbs = [
  { color: "#ff797e", x: "11%", y: "29%", tilt: "24deg" },
  { color: "#ffcd82", x: "28%", y: "46%", tilt: "14deg" },
  { color: "#83e8bd", x: "46%", y: "53%", tilt: "0deg" },
  { color: "#91d9ff", x: "64%", y: "51%", tilt: "-9deg" },
  { color: "#ffd885", x: "80%", y: "40%", tilt: "-17deg" },
  { color: "#ff99b2", x: "93%", y: "24%", tilt: "-24deg" },
];

export function SeasonalCorners({ season }: { season?: Season }) {
  const studio = useContext(StudioMode);
  if (studio || !season) return null;

  return <div className="seasonal-corners" data-season={season} aria-hidden="true">
    {["left", "right"].map(side => <div key={side} className={`seasonal-corner seasonal-corner-${side}`}>
      {season === "christmas" ? <>
        <span className="seasonal-cord" />
        {bulbs.map(({ color, x, y, tilt }, index) => <i key={x} className="seasonal-bulb" style={{
          left: x, top: y, "--bulb-color": color, "--bulb-tilt": tilt, "--bulb-delay": `${index * .09}s`,
        } as CSSProperties} />)}
      </> : <>
        <span className="seasonal-web" />
        <span className="seasonal-lantern"><i /></span>
      </>}
    </div>)}
  </div>;
}

export function SeasonalAvatar({ season, children }: { season?: Season; children: ReactNode }) {
  if (!season) return children;

  return <span className="seasonal-avatar" data-season={season}>
    {children}
    <span className="seasonal-avatar-trim" aria-hidden="true" />
    <span className="seasonal-avatar-hat" aria-hidden="true">
      <i className="seasonal-hat-crown" />
      <i className="seasonal-hat-brim" />
      <i className="seasonal-hat-detail" />
    </span>
  </span>;
}
