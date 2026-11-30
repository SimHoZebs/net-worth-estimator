export interface PositionAccount {
	accountId: string;
	balance: number;
	observedBalance?: number | null;
	observedAt?: number | null;
}

export interface CurrentPosition {
	asOfDate: string;
	netWorth: number;
	accounts: PositionAccount[];
}
