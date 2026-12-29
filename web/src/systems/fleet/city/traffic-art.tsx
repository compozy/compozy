/** Draws the vehicles of a block. They stand in front of everything on the pavement. */
import type { CSSProperties } from "react";
import type { DrawnPlan } from "./drawn-plan";
import { CityProp } from "./prop";
import { driveOf, parkedOf } from "./traffic";

type DriveStyle = CSSProperties & Record<"--city-from" | "--city-to", string>;

const ORIGIN = { x: 0, y: 0 };

export function Traffic({ plan, night }: { plan: DrawnPlan; night: boolean }) {
  const { name, from, to, seconds, delay } = driveOf(plan);
  const style: DriveStyle = {
    "--city-from": `${from.x.toFixed(1)}px ${from.y.toFixed(1)}px`,
    "--city-to": `${to.x.toFixed(1)}px ${to.y.toFixed(1)}px`,
    animationDuration: `${seconds}s`,
    animationDelay: `-${delay}s`,
  };
  return (
    <>
      {parkedOf(plan).map(car => (
        <CityProp at={car.at} key={car.key} name={car.name} night={night} />
      ))}
      {night ? null : <CityProp at={ORIGIN} className="city-drive" name={name} style={style} />}
    </>
  );
}
