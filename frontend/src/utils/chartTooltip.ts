import * as echarts from 'echarts'

export type ChartTimePoint = [number, number | null]

export interface ChartTooltipSeries {
  name: string
  colorHex: string
  unit: string
  precision: number
  points: ChartTimePoint[]
}

export interface InterpolatedPoint {
  value: number | null
  estimated: boolean
}

/**
 * Estimates a reasonable edge-hold window from a series' observed sample spacing
 * so slight polling offsets at the start/end of a chart still compare cleanly
 * without stretching stale values across long outages.
 */
function computeEdgeHoldMs(points: ChartTimePoint[]): number {
  const deltas: number[] = []
  let prevValidTs: number | null = null
  for (let i = 0; i < points.length && deltas.length < 32; i++) {
    const [t, v] = points[i]
    if (v === null || !Number.isFinite(v)) {
      prevValidTs = null
      continue
    }
    if (prevValidTs !== null && t > prevValidTs) {
      deltas.push(t - prevValidTs)
    }
    prevValidTs = t
  }
  if (deltas.length === 0) return 15_000
  deltas.sort((a, b) => a - b)
  const median = deltas[Math.floor(deltas.length / 2)]
  return Math.min(Math.max(median * 1.5, 5_000), 120_000)
}

/**
 * Resolves a series value at timestamp `ts`:
 * - Returns the exact value when a sample exists at `ts`.
 * - Linearly interpolates between adjacent non-null samples when `ts` falls on a drawn segment.
 * - Respects explicit `null` gaps (never bridges across missing-data breaks).
 * - Holds an edge sample within a bounded tolerance when series polling is slightly offset at chart boundaries.
 */
export function resolveSeriesValueAtTime(points: ChartTimePoint[], ts: number): InterpolatedPoint {
  const len = points.length
  if (len === 0 || !Number.isFinite(ts)) {
    return { value: null, estimated: false }
  }

  // Binary search for first index where points[hi][0] >= ts
  let lo = 0
  let hi = len
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    if (points[mid][0] < ts) {
      lo = mid + 1
    } else {
      hi = mid
    }
  }

  // Exact timestamp hit
  if (hi < len && points[hi][0] === ts) {
    const v = points[hi][1]
    return { value: v !== null && Number.isFinite(v) ? v : null, estimated: false }
  }

  // Before first recorded sample
  if (hi === 0) {
    const [firstTs, firstVal] = points[0]
    if (firstVal !== null && Number.isFinite(firstVal) && firstTs - ts <= computeEdgeHoldMs(points)) {
      return { value: firstVal, estimated: true }
    }
    return { value: null, estimated: false }
  }

  // After last recorded sample
  if (hi === len) {
    const [lastTs, lastVal] = points[len - 1]
    if (lastVal !== null && Number.isFinite(lastVal) && ts - lastTs <= computeEdgeHoldMs(points)) {
      return { value: lastVal, estimated: true }
    }
    return { value: null, estimated: false }
  }

  // Strictly between points[hi - 1] and points[hi]
  const [t0, v0] = points[hi - 1]
  const [t1, v1] = points[hi]
  if (v0 === null || v1 === null || !Number.isFinite(v0) || !Number.isFinite(v1)) {
    return { value: null, estimated: false }
  }
  const span = t1 - t0
  if (span <= 0) {
    return { value: v0, estimated: true }
  }
  const ratio = (ts - t0) / span
  return {
    value: v0 + (v1 - v0) * ratio,
    estimated: true,
  }
}

export function formatChartValue(val: number | null | undefined, precision: number, unit: string): string {
  if (val === null || val === undefined || !Number.isFinite(val)) return '-'
  const digits = precision > 0 ? precision : 0
  const txt = digits > 0 ? val.toFixed(digits) : String(Math.round(val * 100) / 100)
  return unit ? `${txt} ${unit}` : txt
}

export interface BuildTooltipHtmlOptions {
  params: unknown
  seriesList: ChartTooltipSeries[]
  formatTimestamp: (ts: number) => string
  hiddenSeriesNames?: ReadonlySet<string>
}

/**
 * Builds an aligned multi-series tooltip at the hovered axis timestamp so unsynchronized
 * series can be compared directly (interpolated/predicted values are prefixed with `~`).
 */
export function buildAlignedAxisTooltipHtml(opts: BuildTooltipHtmlOptions): string {
  const list = Array.isArray(opts.params) ? opts.params : opts.params ? [opts.params] : []
  if (list.length === 0) return ''

  const first = list[0] as { axisValue?: unknown; value?: [number, number | null] }
  const rawTs = typeof first?.axisValue === 'number' ? first.axisValue : first?.value?.[0]
  if (typeof rawTs !== 'number' || !Number.isFinite(rawTs)) return ''

  const header = echarts.format.encodeHTML(opts.formatTimestamp(rawTs))

  const rows: string[] = []
  for (const ser of opts.seriesList) {
    if (opts.hiddenSeriesNames?.has(ser.name)) continue
    const resolved = resolveSeriesValueAtTime(ser.points, rawTs)
    const safeColor = echarts.format.encodeHTML(ser.colorHex)
    const safeName = echarts.format.encodeHTML(ser.name)
    const dot = `<span style="display:inline-block;width:8px;height:8px;border-radius:9999px;background-color:${safeColor};margin-right:6px;flex-shrink:0;"></span>`

    let valueHtml: string
    if (resolved.value === null) {
      valueHtml = '<span style="font-family:monospace;opacity:0.5;">-</span>'
    } else {
      const formatted = echarts.format.encodeHTML(formatChartValue(resolved.value, ser.precision, ser.unit))
      valueHtml = resolved.estimated
        ? `<strong style="font-family:monospace;opacity:0.85;">${formatted}</strong>`
        : `<strong style="font-family:monospace;">${formatted}</strong>`
    }

    rows.push(
      `<div style="display:flex;align-items:center;justify-content:space-between;gap:12px;line-height:1.45;">` +
        `<span style="display:inline-flex;align-items:center;min-width:0;max-width:220px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${dot}${safeName}</span>` +
        valueHtml +
        `</div>`,
    )
  }

  if (rows.length === 0) return ''
  return `<div style="font-size:10px;opacity:0.75;margin-bottom:4px;">${header}</div>${rows.join('')}`
}
