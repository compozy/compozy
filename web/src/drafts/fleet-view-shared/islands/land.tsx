/** Draws one island: water around it, beach, shore, meadows, hills and what stands on them. */
import type { Detail, FleetComputer, PlacePlan } from "../contract";
import type { Field, Pond, Stream } from "./clearings";
import { buildIsland, type Island } from "./island";
import { PropArt } from "./props";
import type { Relief } from "./relief";
import type { Cloud, Scenery } from "./scenery";
import type { Pier } from "./waterside";
import "./palette.css";
import "./art.css";

function Raised({ relief, ground, far }: { relief: Relief; ground: string; far: boolean }) {
  return (
    <>
      <path className="is-outline" d={relief.silhouette} />
      <path className="is-rock" d={relief.middle} />
      <path className="is-rock-light" d={relief.light} />
      <path className="is-rock-dark" d={relief.dark} />
      {far ? null : (
        <>
          <path className="is-rock-foot" d={relief.foot} />
          <path className="is-crack" d={relief.cracks} />
        </>
      )}
      <path className={`${ground}-lip`} d={relief.lip} />
      <path className={ground} d={relief.top} />
    </>
  );
}

const PUFF =
  "M-52 8C-64 8-66-8-52-10C-52-24-32-28-25-19C-18-36 10-36 15-20C26-28 44-20 42-8C56-9 58 8 46 8Z";
const PUFF_SHADE =
  "M-52 8C-60 8-63 1-59-4C-50 3-38-2-30-1C-18 1-10-6 2-3C14 0 26-8 42-8C56-9 58 8 46 8Z";

function Puff({ cloud }: { cloud: Cloud }) {
  return (
    <g transform={`translate(${cloud.at.x} ${cloud.at.y}) scale(${cloud.size})`}>
      <path className="is-cloud" d={PUFF} />
      <path className="is-cloud-shade" d={PUFF_SHADE} />
    </g>
  );
}

function PondArt({ pond, far }: { pond: Pond; far: boolean }) {
  return (
    <>
      <path className="is-bank is-ink" d={pond.bank} />
      <path className="is-pond" d={pond.water} />
      <path className="is-pond-deep" d={pond.deep} />
      {far ? null : <path className="is-glint" d={pond.glint} />}
    </>
  );
}

function FieldArt({ field, far }: { field: Field; far: boolean }) {
  return (
    <>
      <path className="is-soil is-ink" d={field.soil} />
      <path className="is-furrow" d={field.furrows} />
      {far ? null : <path className="is-crop" d={field.crops} />}
    </>
  );
}

function Fall({ stream, far }: { stream: Stream; far: boolean }) {
  return (
    <>
      <path className="is-pond is-ink" d={stream.fall} />
      {far ? null : <path className="is-streak" d={stream.streaks} />}
      <path className="is-splash" d={stream.splash} />
    </>
  );
}

function PierArt({ pier, far }: { pier: Pier; far: boolean }) {
  return (
    <>
      {far ? null : (
        <>
          <path className="is-post-edge" d={pier.posts} />
          <path className="is-post" d={pier.posts} />
        </>
      )}
      <path className="is-wood-dark is-ink" d={pier.side} />
      <path className="is-wood is-ink" d={pier.top} />
      {far ? null : <path className="is-grain" d={pier.gaps} />}
    </>
  );
}

function Water({ scenery, shallow, waves, far }: WaterProps) {
  const { sand, ripples, fish, islets } = scenery;
  return (
    <>
      <path className="is-deep" d={sand.foam[1]} />
      <path className="is-shallow" d={sand.foam[0]} />
      <path className="is-foam" d={sand.foam[0]} />
      {islets.map(islet => (
        <g key={islet.foam}>
          <path className="is-shallow" d={islet.foam} />
          <path className="is-foam" d={islet.foam} />
          <path className="is-wet" d={islet.shallow} />
        </g>
      ))}
      {far ? null : (
        <>
          <path className="is-foam-far" d={sand.foam[1]} />
          <path className="is-wave" d={waves} />
          <path className="is-fish" d={fish} />
          <path className="is-ripple" d={ripples} />
        </>
      )}
      <path className="is-wet" d={shallow} />
    </>
  );
}

interface WaterProps {
  scenery: Scenery;
  shallow: string;
  waves: string;
  far: boolean;
}

/** The free land under the greens: patches, paths, ponds, fields and small marks. */
function Shore({ island, far }: { island: Island; far: boolean }) {
  const { path, ponds, fields, stream, vines } = island.scenery;
  return (
    <>
      {far ? null : (
        <>
          <path className="is-vine" d={vines} />
          <path className="is-leaves" d={vines} />
        </>
      )}
      <path className="is-patch" d={island.wild.patches} />
      <path className="is-path-edge" d={path.line} data-path={path.kind} />
      <path className="is-path" d={path.line} data-path={path.kind} />
      {far ? null : <path className="is-wild" d={island.wild.grass} />}
      {stream ? (
        <>
          <path className="is-course-edge" d={stream.course} />
          <path className="is-course" d={stream.course} />
        </>
      ) : null}
      {fields.map(field => (
        <FieldArt far={far} field={field} key={field.soil} />
      ))}
      {ponds.map(pond => (
        <PondArt far={far} key={pond.bank} pond={pond} />
      ))}
      {stream ? <Fall far={far} stream={stream} /> : null}
    </>
  );
}

interface Layer {
  key: string;
  y: number;
  node: React.ReactNode;
}

function Standing({ island, far, winter }: { island: Island; far: boolean; winter: boolean }) {
  const layers: Layer[] = [
    ...island.standing.flatMap(prop =>
      far && prop.small
        ? []
        : [
            {
              key: `${prop.sprite}:${prop.at.x}:${prop.at.y}`,
              y: prop.at.y,
              node: <PropArt prop={prop} still={far} winter={winter} />,
            },
          ]
    ),
    ...island.hills.map(hill => ({
      key: hill.id,
      y: hill.y,
      node: (
        <>
          <path className="is-shade" d={hill.shade} />
          {hill.steps.map(({ relief, glow }) => (
            <g key={relief.top}>
              <Raised far={far} ground="is-hill" relief={relief} />
              <path className="is-hill-glow" d={glow} />
            </g>
          ))}
        </>
      ),
    })),
  ];
  return layers.toSorted((a, b) => a.y - b.y).map(({ key, node }) => <g key={key}>{node}</g>);
}

export interface IslandArtProps {
  plan: PlacePlan;
  computer: FleetComputer;
  detail: Detail;
}

/** The content of an SVG with its origin on the grid origin of the island. */
export function IslandArt({ plan, computer, detail }: IslandArtProps) {
  const island = buildIsland(plan, computer);
  const far = detail === "far";
  const { scenery } = island;
  const { biome, clouds, sand, pier, islets, floating } = scenery;
  const winter = biome === "winter";
  return (
    <g
      className="is-island"
      data-biome={biome}
      data-quiet={computer.link !== "online" || undefined}
    >
      <Water far={far} scenery={scenery} shallow={island.shallow} waves={island.waves} />
      <g className="is-land">
        {islets.map(({ relief }) => (
          <Raised far={far} ground="is-shore" key={relief.top} relief={relief} />
        ))}
        {floating
          .filter(prop => !far || !prop.small)
          .toSorted((a, b) => a.at.y - b.at.y)
          .map(prop => (
            <PropArt key={`${prop.at.x}:${prop.at.y}`} prop={prop} still={far} winter={winter} />
          ))}
        <path className="is-sand-wet" d={sand.wet} />
        <path className="is-sand" d={sand.sand} />
        <path className="is-sand-dry" d={sand.dry} />
        {far ? null : <path className="is-pebble" d={scenery.pebbles} />}
        <Raised far={far} ground="is-shore" relief={island.shore} />
        <Shore far={far} island={island} />
        <PierArt far={far} pier={pier} />
        {island.meadows.map(({ id, relief, glow }) => (
          <g key={id}>
            <Raised far={far} ground="is-grass" relief={relief} />
            <path className="is-grass-glow" d={glow} />
          </g>
        ))}
        {far ? null : (
          <>
            <path className="is-trodden" d={island.trodden} />
            <path className="is-tuft" d={island.tufts} />
            <path className="is-petal" d={scenery.petals} />
          </>
        )}
        <Standing far={far} island={island} winter={winter} />
        {clouds.map(cloud => (
          <Puff cloud={cloud} key={cloud.size} />
        ))}
      </g>
    </g>
  );
}
