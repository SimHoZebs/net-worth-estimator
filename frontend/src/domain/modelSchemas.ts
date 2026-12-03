import { z } from "zod";

// Only user-supplied purchase rows need runtime validation. Other display
// shapes are explicit domain interfaces and never load a validator at boot.
const date = z.iso.date();
const id = z.string().min(1).max(100);
const name = z.string().trim().min(1).max(100);

export const plannedPurchaseSchema = z
	.object({
		id,
		name,
		amount: z.number().finite().positive().max(1e10),
		fromId: id.nullable(),
		startDate: date,
		enabled: z.boolean(),
		readOnly: z.boolean(),
		/**
		 * Funding mode. Null buys from one paycheck; a number saves that much
		 * per paycheck, 0 < amountPerPaycheck <= amount.
		 */
		setAsidePerPaycheck: z.number().finite().positive().max(1e10).nullable(),
	})
	.refine(
		(purchase) =>
			purchase.setAsidePerPaycheck == null ||
			purchase.setAsidePerPaycheck <= purchase.amount,
		{
			message: "Amount per paycheck cannot exceed the cost.",
			path: ["setAsidePerPaycheck"],
		},
	);

export type PlannedPurchase = z.infer<typeof plannedPurchaseSchema>;
