/**
 * Consecutive grouping for transaction lists. Items arrive already sorted,
 * so a new group starts whenever the key changes. This keeps date groups
 * and cadence groups in list order without re-sorting, and repeated keys
 * simply render another header where they reappear after paging.
 */
export function groupConsecutiveBy<T>(
	items: readonly T[],
	getKey: (item: T) => string,
): { key: string; items: T[] }[] {
	const groups: { key: string; items: T[] }[] = [];
	for (const item of items) {
		const key = getKey(item);
		const current = groups.at(-1);
		if (current && current.key === key) {
			current.items.push(item);
		} else {
			groups.push({ key, items: [item] });
		}
	}
	return groups;
}
