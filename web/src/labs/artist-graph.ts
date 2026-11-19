import { binary } from "../model";
import { palette } from "./model";

export type ArtistNode = { name: string; plays: number };
type Point = { x: number; y: number };
type GenreGroup = { genre: string; artists: ArtistNode[]; tags: Set<string> };

export function genreGraph(artists: ArtistNode[], metadata: ReadonlyMap<string, string[]>) {
  const groups = new Map<string, GenreGroup>();
  for (const artist of artists) {
    const tags = metadata.get(artist.name) ?? [];
    const genre = tags[0] ?? "";
    const group = groups.get(genre) ?? { genre, artists: [], tags: new Set<string>() };
    group.artists.push(artist);
    for (const tag of tags) group.tags.add(tag);
    groups.set(genre, group);
  }
  const ranked = [...groups.values()].sort((a, b) => Number(a.genre === "") - Number(b.genre === "") ||
    b.artists.length - a.artists.length || binary(a.genre, b.genre));
  const links = ranked.flatMap((a, index) => ranked.slice(index + 1).flatMap(b => {
    const shared = [...a.tags].filter(tag => b.tags.has(tag));
    return shared.length ? [{ a: a.genre, b: b.genre, shared }] : [];
  }));
  const strongest = links.sort((a, b) => b.shared.length - a.shared.length).slice(0, ranked.length * 2);

  // Keep connected genres near each other so their paths are easier to follow.
  const ordered: GenreGroup[] = [];
  const remaining = new Set(ranked);
  while (remaining.size) {
    const previous = ordered.at(-1)?.genre;
    const next = strongest.find(link => (link.a === previous && remaining.has(groups.get(link.b)!)) ||
      (link.b === previous && remaining.has(groups.get(link.a)!)));
    const group = next ? groups.get(next.a === previous ? next.b : next.a)! : remaining.values().next().value!;
    ordered.push(group);
    remaining.delete(group);
  }

  const columns = Math.min(3, Math.ceil(Math.sqrt(ordered.length)));
  const lanes = [];
  for (let i = 0; i < ordered.length; i += columns) {
    const entries = ordered.slice(i, i + columns).map(group => {
      const positions: Point[] = [];
      let radius = 98;
      for (let offset = 0; offset < group.artists.length; radius += 100) {
        const count = Math.min(group.artists.length - offset, Math.floor(2 * Math.PI * radius / 100));
        for (let i = 0; i < count; i++) {
          const angle = count === 1 ? Math.PI / 2 : i * 2 * Math.PI / count - Math.PI / 2;
          positions.push({ x: Math.cos(angle) * radius, y: Math.sin(angle) * radius });
        }
        offset += count;
      }
      return { group, positions, size: 2 * (radius - 100) + 117 };
    });
    lanes.push({ entries, width: entries.reduce((width, entry) => width + entry.size, 0), height: Math.max(...entries.map(entry => entry.size)) });
  }
  const width = Math.max(460, ...lanes.map(lane => lane.width));
  let top = 0;
  const hubs = lanes.flatMap(lane => {
    let left = (width - lane.width) / 2;
    const y = top + lane.height / 2;
    top += lane.height;
    return lane.entries.map(({ group, positions, size }) => {
      const x = left + size / 2;
      left += size;
      const color = group.genre ? palette[ranked.indexOf(group) % palette.length] : "var(--muted)";
      return { ...group, x, y, color, nodes: group.artists.map((artist, i) => ({ ...artist, x: x + positions[i].x, y: y + positions[i].y })) };
    });
  });
  return { hubs, links: strongest, width, height: top };
}

export function webPath(from: Point, to: Point) {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  return `M ${from.x} ${from.y} Q ${(from.x + to.x) / 2 - dy * .13} ${(from.y + to.y) / 2 + dx * .13} ${to.x} ${to.y}`;
}

export function packBubbles(values: number[]) {
  const placed: (Point & { radius: number })[] = [];
  if (!values.length) return { left: 0, top: 0, width: 1, height: 1, placed };
  for (const value of values) {
    const radius = Math.max(26, 83 * Math.sqrt(value / values[0]));
    for (let step = 0; ; step++) {
      const angle = step * 2.399963;
      const distance = 12 * Math.sqrt(step);
      const x = Math.cos(angle) * distance;
      const y = Math.sin(angle) * distance;
      if (placed.every(other => Math.hypot(x - other.x, y - other.y) >= radius + other.radius + 9)) {
        placed.push({ x, y, radius });
        break;
      }
    }
  }
  const left = Math.min(...placed.map(node => node.x - node.radius)) - 14;
  const right = Math.max(...placed.map(node => node.x + node.radius)) + 14;
  const top = Math.min(...placed.map(node => node.y - node.radius)) - 14;
  const bottom = Math.max(...placed.map(node => node.y + node.radius)) + 14;
  return { left, top, width: right - left, height: bottom - top, placed };
}
