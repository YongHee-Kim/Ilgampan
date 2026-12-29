/** The parts of an AudioParam that an envelope uses. */
export type GainParam = Pick<
  AudioParam,
  "cancelScheduledValues" | "linearRampToValueAtTime" | "setValueAtTime"
>;

/**
 * A volume that moves in straight lines.
 *
 * It keeps its own copy of the lines, because the browser can't say what a volume will be at a given time.
 * With it, a fade can start in the middle of another one without a jump.
 */
export class Envelope {
  private points: { time: number; value: number }[];
  private readonly param: GainParam;

  constructor(param: GainParam, value: number, time: number) {
    this.param = param;
    this.points = [{ time, value }];
    param.setValueAtTime(value, time);
  }

  valueAt(time: number): number {
    const next = this.points.findIndex((p) => p.time > time);
    if (next === -1) return this.points[this.points.length - 1].value;
    if (next === 0) return this.points[0].value;
    const a = this.points[next - 1];
    const b = this.points[next];
    return a.value + ((b.value - a.value) * (time - a.time)) / (b.time - a.time);
  }

  /** Follows the lines already set until `time`, then moves to `value`. */
  rampTo(value: number, time: number, seconds: number) {
    const from = this.valueAt(time);
    this.param.cancelScheduledValues(time);
    this.points = this.points.filter((p) => p.time < time);
    // Cancelling removed the end of a fade in progress. This puts back its first part, on the same line.
    if (this.points.length) this.param.linearRampToValueAtTime(from, time);
    else this.param.setValueAtTime(from, time);
    this.param.linearRampToValueAtTime(value, time + seconds);
    this.points.push({ time, value: from }, { time: time + seconds, value });
  }
}
