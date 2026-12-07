import { calendarDayMs } from "./calendarDay.ts";

const currency = new Intl.NumberFormat("en-US", {
	style: "currency",
	currency: "USD",
	minimumFractionDigits: 2,
	maximumFractionDigits: 2,
});
/**
 * Every served money amount shows cents, rounded with the shared
 * shortest-string rule first (roundMoney) — Intl alone would round the
 * binary value (money(1.005) would give $1.00, not $1.01).
 */
export const money = (value: number) => currency.format(roundMoney(value));
/** Alias of money(): transaction amounts are formatted like every other amount. */
export const exactMoney = money;

/**
 * Integer cents for one dollar amount, half away from zero over the
 * shortest decimal representation (`String(value)`), expanding exponent
 * notation. This mirrors the backend money package exactly — never
 * `Math.round(value * 100) / 100`, which misrounds values like 1.005
 * (binary 100.4999…) — so frontend recomputations agree with served
 * cent values. Returns null for non-finite input or |value| > 1e13.
 */
export function moneyCents(value: number): number | null {
	if (!Number.isFinite(value) || Math.abs(value) > 1e13) return null;
	const text = String(value);
	const negative = text.startsWith("-");
	const unsigned = negative ? text.slice(1) : text;
	const [mantissa = "", exponentText] = unsigned.split(/[eE]/);
	const exponent = exponentText ? Number.parseInt(exponentText, 10) : 0;
	const [intRaw = "0", fracRaw = ""] = mantissa.split(".");
	const digits = intRaw + fracRaw;
	const point = intRaw.length + exponent;
	let intPart: string;
	let fracPart: string;
	if (point <= 0) {
		intPart = "0";
		fracPart = "0".repeat(-point) + digits;
	} else if (point >= digits.length) {
		intPart = digits + "0".repeat(point - digits.length);
		fracPart = "";
	} else {
		intPart = digits.slice(0, point);
		fracPart = digits.slice(point);
	}
	const frac = fracPart + "000";
	let centsText = intPart + frac.slice(0, 2);
	if ((frac[2] ?? "0") >= "5") centsText = (BigInt(centsText) + 1n).toString();
	const cents = Number(BigInt(centsText));
	if (cents === 0) return 0;
	return negative ? -cents : cents;
}

/**
 * Round one dollar amount to cents with the shared shortest-string rule.
 * Non-finite or out-of-range input passes through unchanged (mirrors the
 * backend money.Round passthrough).
 */
export function roundMoney(value: number): number {
	const cents = moneyCents(value);
	return cents === null ? value : cents / 100;
}
/**
 * Chart axis tick labels only; every other amount uses money() at full
 * cents. Whole values below $1,000 stay compact without decimals ($0,
 * $500); non-integer small values show cents so sub-dollar ticks remain
 * distinguishable.
 */
export const compactMoney = (value: number) => {
	const sign = value < 0 ? "-" : "";
	const magnitude = Math.abs(value);
	if (magnitude >= 1e6) return `${sign}$${(magnitude / 1e6).toFixed(2)}M`;
	if (magnitude >= 1000) return `${sign}$${(magnitude / 1000).toFixed(0)}k`;
	if (Number.isInteger(value)) return `${sign}$${magnitude}`;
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
