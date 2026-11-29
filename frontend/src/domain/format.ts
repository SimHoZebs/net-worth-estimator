import { calendarDayMs } from "./calendarDay.ts";

const currency = new Intl.NumberFormat("en-US", {
	style: "currency",
	currency: "USD",
	maximumFractionDigits: 0,
});
const transactionCurrency = new Intl.NumberFormat("en-US", {
	style: "currency",
	currency: "USD",
	minimumFractionDigits: 2,
	maximumFractionDigits: 2,
});
export const money = (value: number) => currency.format(value);
export const exactMoney = (value: number) => transactionCurrency.format(value);
export const compactMoney = (value: number) => {
	const sign = value < 0 ? "-" : "";
	const magnitude = Math.abs(value);
	if (magnitude >= 1e6) return `${sign}$${(magnitude / 1e6).toFixed(2)}M`;
	if (magnitude >= 1000) return `${sign}$${(magnitude / 1000).toFixed(0)}k`;
	return money(value);
};
export const dateLabel = (value: string, full = false) =>
	new Intl.DateTimeFormat("en-US", {
		month: "short",
		...(full ? { day: "numeric" as const } : {}),
		year: "numeric",
		timeZone: "UTC",
	}).format(utcDate(value));
export const monthDay = (value: string) =>
	new Intl.DateTimeFormat("en-US", {
		month: "short",
		day: "numeric",
		timeZone: "UTC",
	}).format(utcDate(value));
export const percent = (value: number) => `${Math.round(value * 100)}%`;
export const sum = (values: number[]) => values.reduce((a, b) => a + b, 0);
export const isoDate = (value: Date) => value.toISOString().slice(0, 10);
/** Real calendar day in UTC. Display dates anchor on this, never on stale data. */
export const todayIso = () => isoDate(new Date());
export function nextUtcMidnight(timestamp: number): number {
	const tomorrow = shiftDate({ date: isoDate(new Date(timestamp)), days: 1 });
	return utcDate(tomorrow).setUTCHours(0);
}
export function shiftDate({ date, days }: { date: string; days: number }) {
	const value = utcDate(date);
	value.setUTCDate(value.getUTCDate() + days);
	return isoDate(value);
}

/**
 * Lenient display parser, not a validator. It accepts whatever `Date` accepts
 * and rolls impossible days, so production validation must use `isIsoDate`,
 * which delegates to the strict calendar-day authority.
 */
export function utcDate(iso: string): Date {
	return new Date(`${iso.slice(0, 10)}T12:00:00Z`);
}

export function isIsoDate(value: string): boolean {
	return calendarDayMs(value) !== null;
}

/** YYYY-MM-DD from Unix seconds (UTC). */
export function isoDateFromEpochSeconds(seconds: number): string {
	return isoDate(new Date(seconds * 1000));
}

export function clampMonth({
	year,
	month,
	day,
}: {
	year: number;
	month: number;
	day: number;
}): string {
	const maxDay = new Date(Date.UTC(year, month + 1, 0)).getUTCDate();
	return isoDate(
		new Date(Date.UTC(year, month, Math.min(day, maxDay), 12, 0, 0)),
	);
}
