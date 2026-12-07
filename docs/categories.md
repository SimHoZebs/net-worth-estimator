# Categories

Alex wants a restaurant charge to show as Food and drink. A **category** is the one spending label the app displays for a transaction. The same transaction can also carry a finding, such as a suggestion that it repeats monthly. The finding describes evidence; it does not consume or replace the category.

The app uses a fixed set of labels, including Income, Food and drink, Transportation, and Rent and utilities. A recognized category supplied by the bank takes precedence over an inferred one. If the bank sends no usable label, a background classifier can infer one from available evidence. It tries keywords first; a configured machine-learning service can fill gaps where keywords do not answer. When there is no usable answer, the row can stay uncategorized.

Alex can set a different category in the transaction editor. That choice wins over both bank and inferred labels. Clearing it brings back the last supported bank label if one exists; otherwise the row can be classified again. The original bank value is retained separately, so correcting “General merchandise” to “Food and drink” does not erase what the bank reported.

![Category precedence runs from Alex's choice to the bank's label to inference. If nothing supplies a category, the transaction stays uncategorized.](diagrams/categories.svg)

The transaction views use the label to describe activity. It does not move money or invalidate a projection. An inferred label can be reconsidered when its evidence changes, while an explicit choice remains in place.

| Behavior | Code |
| --- | --- |
| Supported categories and assignments | `backend/internal/types/category.go`, `backend/internal/store/category.go` |
| Inference and editing | `backend/internal/categorization`, `backend/internal/api/model/categories.go` |
