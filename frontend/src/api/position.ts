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
	/** Server-owned change since the first bank sync at the cut. */
	changeSinceFirstSync?: {
		date: string;
		amount: number;
		fraction: number | null;
		baselineNetWorth: number;
	} | null;
}
