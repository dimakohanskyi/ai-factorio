// Types of factory.js. It stays plain JavaScript, so that a page without a build step can load it too.
import type { Group } from 'three'
import type { Box, Station } from '..'

export type StationInfo = { name: string; role: string; x: number; z: number; color: string; labelZ: number; w: number; d: number }
export const STATIONS: Record<Station, StationInfo>
export const LANE_Z: number
export type Crate = { box: Box; crate: Group; resting: boolean; hidden: boolean; need: boolean; more: number; spot: string }
export function createFactory(): {
  group: Group
  update(boxes: Box[]): void
  crates(): Crate[]
  launch(): void
  setLab(on: boolean): void
  snap(): void
  animate(seconds: number, calm?: boolean): void
  dispose(): void
}
