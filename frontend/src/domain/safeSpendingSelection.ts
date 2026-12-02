/** Resolve a stored selection against the server-owned automatic set. Null
 * means the automatic set the server served; an explicit list is
 * authoritative, even when empty, with unknown ids dropped against the
 * current rows. The automatic set is never recomputed here. */
export function resolveStoredIds(
	stored: string[] | null,
	knownIds: readonly string[],
	automatic: readonly string[],
): string[] {
	const known = new Set(knownIds);
	if (stored === null) return automatic.filter((id) => known.has(id));
	return stored.filter((id) => known.has(id));
}

/** Toggle rule for explicit selections (cash accounts and bills). Null means
 * the server-owned automatic set; toggling back to that set collapses to
 * null. An explicit empty list means none and never collapses back to null.
 * Not for cards (`null`=all, `[]`=none need no collapse) or income
 * (explicit list, no automatic `null`). */
export function toggleEffectiveId(
	stored: string[] | null,
	knownIds: readonly string[],
	id: string,
	automatic: readonly string[],
): string[] | null {
	const known = new Set(knownIds);
	const auto = automatic.filter((item) => known.has(item));
	const effective =
		stored === null ? [...auto] : stored.filter((item) => known.has(item));
	const next = effective.includes(id)
		? effective.filter((item) => item !== id)
		: [...effective, id];
	// `null` is the automatic selection. Collapse to it only when the toggle
	// returns to that automatic result. An explicit list that reaches beyond
	// a strict-subset automatic set must stay explicit.
	const sameAsAutomatic =
		next.length === auto.length &&
		auto.every((autoId) => next.includes(autoId));
	return sameAsAutomatic ? null : next;
}
