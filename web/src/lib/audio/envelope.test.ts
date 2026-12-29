import { expect, it } from "vitest";
import { Envelope } from "./envelope";
import { FakeParam } from "./fake-context";

it("starts a new fade from the middle of another one, without a jump", () => {
  const param = new FakeParam();
  const envelope = new Envelope(param, 0, 0);
  envelope.rampTo(1, 1, 0.02);
  const before = param.at(1.005);
  envelope.rampTo(0, 1.01, 0.02);

  expect(before).toBeCloseTo(0.25);
  expect(param.at(1.005)).toBeCloseTo(0.25); // The part before the change stays the same
  expect(param.at(1.01)).toBeCloseTo(0.5);
  expect(param.at(1.02)).toBeCloseTo(0.25);
  expect(param.at(1.03)).toBeCloseTo(0);
});

it("always agrees with the browser's own rules, also for many changes at random times", () => {
  const param = new FakeParam();
  const envelope = new Envelope(param, 1, 0);
  let time = 0;
  let last = 1;
  for (let i = 0; i < 200; i++) {
    const change = time + ((i * 7) % 5) * 0.004;
    envelope.rampTo(i % 2, change, 0.02);
    for (; time < change + 0.008; time += 0.0005) {
      const now = param.at(time);
      expect(now).toBeCloseTo(envelope.valueAt(time), 9);
      expect(Math.abs(now - last)).toBeLessThan(0.0005 / 0.02 + 1e-6); // Never steeper than one fade
      last = now;
    }
  }
});

it("can change twice at the same time", () => {
  const param = new FakeParam();
  const envelope = new Envelope(param, 1, 0);
  envelope.rampTo(0, 1, 0.02);
  envelope.rampTo(1, 1, 0.02);
  expect(param.at(1)).toBe(1);
  expect(param.at(1.01)).toBe(1);
  expect(param.at(2)).toBe(1);
});
