export interface ClientTrafficHistoryPoint {
  t: number;
  up: number;
  down: number;
}

export interface ClientTrafficHistoryInfo {
  email: string;
  range: string;
  points: ClientTrafficHistoryPoint[];
}

const num = (value: unknown, fallback = 0): number =>
  typeof value === 'number' && Number.isFinite(value) ? value : fallback;

// The backend always returns a continuous, zero-filled curve; this only
// guards the chart against a malformed or missing payload.
export function normalizeClientTrafficHistory(raw: unknown): ClientTrafficHistoryInfo {
  const obj = (raw ?? {}) as Record<string, unknown>;
  const points = Array.isArray(obj.points) ? obj.points : [];
  return {
    email: typeof obj.email === 'string' ? obj.email : '',
    range: typeof obj.range === 'string' ? obj.range : '',
    points: points
      .filter((entry): entry is Record<string, unknown> => !!entry && typeof entry === 'object')
      .map((p) => ({ t: num(p.t), up: num(p.up), down: num(p.down) })),
  };
}

export interface ClientTrafficHistorySeries {
  up: number[];
  down: number[];
  labels: string[];
}

// Sparkline takes parallel value/label arrays, not point objects.
export function toTrafficHistorySeries(
  points: ClientTrafficHistoryPoint[],
  formatLabel: (t: number) => string,
): ClientTrafficHistorySeries {
  return {
    up: points.map((p) => p.up),
    down: points.map((p) => p.down),
    labels: points.map((p) => formatLabel(p.t)),
  };
}
