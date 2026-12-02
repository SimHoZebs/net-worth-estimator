/** Null means automatic; an explicit list is authoritative, even when empty.
 * Unknown ids drop out, so an explicit list of only unknown ids selects
 * nothing instead of falling back to the automatic set. Pass `fallback` for
 * the automatic cash account or default set used when `stored` is null. */
export function resolveEffectiveIds(
	stored: string[] | null,
	knownIds: readonly string[],
	fallback?: readonly string[],
): string[] {
	const known = new Set(knownIds);
	if (stored === null)
		return (fallback ?? knownIds).filter((id) => known.has(id));
	return stored.filter((id) => known.has(id));
}

/** Toggle rule for explicit selections (cash accounts and bills). Null means
 * automatic; toggling back to the automatic set collapses to null. An empty
 * result stays an explicit empty list meaning none and never collapses back
 * to null. Not for cards (`null`=all, `[]`=none need no collapse) or income
 * (explicit list, no automatic `null`). */
export function toggleEffectiveId(
	stored: string[] | null,
	knownIds: readonly string[],
	id: string,
	fallback?: readonly string[],
): string[] | null {
	const effective = resolveEffectiveIds(stored, knownIds, fallback);
	const next = effective.includes(id)
		? effective.filter((item) => item !== id)
		: [...effective, id];
	// `null` is the automatic selection. Collapse to it only when the toggle
	// returns to that automatic result. A fallback that is a strict subset
	// (checking account, default cards) must keep an explicit list when the
	// user selects beyond it — `coversAll` alone would silently drop those
	// ids back to the fallback.
	const automatic = resolveEffectiveIds(null, knownIds, fallback);
	const sameAsAutomatic =
		next.length === automatic.length &&
		automatic.every((autoId) => next.includes(autoId));
	return sameAsAutomatic ? null : next;
}
