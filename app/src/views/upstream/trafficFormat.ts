/** A response time in seconds, in the unit that suits its size. */
export function formatResponseTime(seconds: number | null): string {
  if (seconds === null)
    return '-'
  if (seconds < 1)
    return `${Math.round(seconds * 1000)} ms`
  return `${seconds.toFixed(2)} s`
}

/** The share of errors, without rounding a few errors down to none. */
export function formatErrorRate(errors: number, requests: number): string {
  if (!errors || !requests)
    return '0%'
  const percent = errors / requests * 100
  return percent < 0.01
    ? '<0.01%'
    : `${Number(percent.toFixed(2))}%`
}
