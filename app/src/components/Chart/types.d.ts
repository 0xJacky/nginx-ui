export interface SeriesPoint {
  x: string | number
  // Null leaves a gap.
  y: number | null
}

export interface Series {
  name: string
  data: SeriesPoint[]
}
