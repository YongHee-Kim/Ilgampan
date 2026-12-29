type Item = { id: unknown };
const isObject = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null;
const hasId = (value: unknown): value is Item => isObject(value) && "id" in value;

/**
 * Returns `next`, but with every part that didn't change taken from `previous`.
 *
 * Each refresh brings new objects. Without this, one new comment would make every
 * player on the page think that its files had changed. Lists are matched by `id`.
 */
export function reuse<T>(previous: unknown, next: T): T {
  if (Object.is(previous, next) || !isObject(previous) || !isObject(next)) return next;
  if (Array.isArray(previous) !== Array.isArray(next)) return next;

  if (Array.isArray(previous) && Array.isArray(next)) {
    const byId = new Map(previous.filter(hasId).map((item) => [item.id, item]));
    const merged = next.map((item, i) => reuse(hasId(item) ? byId.get(item.id) : previous[i], item));
    const same = merged.length === previous.length && merged.every((item, i) => Object.is(item, previous[i]));
    return (same ? previous : merged) as T;
  }

  const merged = Object.fromEntries(Object.entries(next).map(([key, value]) => [key, reuse(previous[key], value)]));
  const keys = Object.keys(merged);
  const same =
    keys.length === Object.keys(previous).length &&
    keys.every((key) => key in previous && Object.is(merged[key], previous[key]));
  return (same ? previous : merged) as T;
}
