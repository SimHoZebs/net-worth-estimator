// Package accountkind holds the shared bridge-account vocabulary: the
// bridge's own type-hint spellings, the known card issuers, and the pure
// inference of a model account kind for a newly provisioned bridge account.
// Inference applies only at provisioning time; an existing account's kind is
// never changed.
package accountkind

import (
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// CardExtraTypes are the bridge's own type hints that name a card. They are
// source-supplied types, not labels we infer, and remain non-name signals.
var CardExtraTypes = map[string]bool{
	"card":        true,
	"credit_card": true,
	"creditcard":  true,
	"charge_card": true,
	"chargecard":  true,
	"revolving":   true,
}

// NormalizeCardExtraType normalizes a bridge type hint or account kind for
// comparison against CardExtraTypes.
func NormalizeCardExtraType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.NewReplacer("-", "_", " ", "_").Replace(value)
}

// CardIssuer follows the BNPL provider catalog pattern: a stable list of
// recognized identities, not a branch in the detector. Keys are normalized
// merchant keys, the same normalization bank descriptors use in payment
// streams. An issuer name is a name signal only and never decides alone.
type CardIssuer struct {
	ID  string
	Key string
}

// CardIssuers lists known card issuers recognized in account names and
// institutions.
var CardIssuers = []CardIssuer{
	{ID: "chase", Key: "chase"},
	{ID: "citi", Key: "citi"},
	{ID: "capital-one", Key: "capital"},
	{ID: "american-express", Key: "amex"},
	{ID: "american-express", Key: "american"},
	{ID: "visa", Key: "visa"},
	{ID: "mastercard", Key: "mastercard"},
	{ID: "discover", Key: "discover"},
	{ID: "wells-fargo", Key: "wells"},
	{ID: "barclays", Key: "barclays"},
	{ID: "synchrony", Key: "synchrony"},
	{ID: "ally", Key: "ally"},
}

var cardIssuerByKey = func() map[string]string {
	byKey := make(map[string]string, len(CardIssuers))
	for _, issuer := range CardIssuers {
		if _, exists := byKey[issuer.Key]; !exists {
			byKey[issuer.Key] = issuer.ID
		}
	}
	return byKey
}()

// CardIssuerFor reports the catalog issuer named by any of the texts. The
// account name is a name signal, so this result only corroborates a
// non-name signal.
func CardIssuerFor(texts ...string) (string, bool) {
	for _, text := range texts {
		key := domain.NormalizedMerchantKey(text)
		if key == "" {
			continue
		}
		if id, ok := cardIssuerByKey[key]; ok {
			return id, true
		}
	}
	return "", false
}

// explicitCardPhrases name a revolving card outright. They win over
// every other keyword class in the same text.
var explicitCardPhrases = []string{
	"credit card", "creditcard", "charge card", "chargecard",
	"rewards card", "reward card",
}

// brandCardKeywords are issuer/brand names that name a card but lose to
// explicit deposit, debt, and investment keywords in the same text. A
// known issuer name alone never decides.
var brandCardKeywords = []string{
	"visa", "mastercard", "master card", "amex", "american express", "sapphire",
}

// debtKeywords name a loan or secured credit balance paid down like a loan.
var debtKeywords = []string{
	"loan", "mortgage", "line of credit", "heloc", "home equity",
}

// investmentKeywords name a brokerage, retirement, or equity-compensation
// account.
var investmentKeywords = []string{
	"brokerage", "ira", "roth", "401k", "401 k", "403b", "403 b",
	"hsa investment", "rsu", "espp", "stock plan",
}

// strongCashKeywords name a deposit account explicitly; they beat
// brand-only card keywords in the same text.
var strongCashKeywords = []string{"checking", "savings", "money market"}

// weakCashKeyword names cash but is weaker than a brand-only card
// keyword in the same text: "Cash Rewards Visa" is still a card while
// "Fidelity Cash Management" is still cash.
const weakCashKeyword = "cash"

// brandBankExclusions are bank identities that share a card brand name
// but are not card accounts; conservative ambiguity stays cash.
var brandBankExclusions = []string{"american express national bank", "amex bank"}

// brokerageOnlyInstitutions are brokerage-only institutions: with no
// contradicting cash keyword, an account there defaults to investment.
var brokerageOnlyInstitutions = []string{
	"fidelity", "vanguard", "schwab", "robinhood", "e trade", "etrade",
}

// normalizePhrase reduces text to lowercase space-separated tokens.
func normalizePhrase(text string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
		} else {
			builder.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

func padded(text string) string { return " " + text + " " }

// hasKeyword reports a whole-token keyword inside padded normalized text.
func hasKeyword(paddedText, keyword string) bool {
	return strings.Contains(paddedText, padded(normalizePhrase(keyword)))
}

func hasAnyKeyword(paddedText string, keywords []string) bool {
	for _, keyword := range keywords {
		if hasKeyword(paddedText, keyword) {
			return true
		}
	}
	return false
}

// RuleVersion versions the provisioning classifier. A change to any rule in
// InferAccountKindWithSignals belongs in a new version so recorded
// classification decisions stay attributable to the rules that made them.
const RuleVersion = "account-kind-v1"

// Signal codes naming which rule fired at provisioning. They are stored on
// the classification log row and mapped to plain-language reasons by
// SignalReason below.
const (
	SignalBridgeTypeCard            = "account-kind.bridge-type-card"
	SignalExplicitCardPhrase        = "account-kind.explicit-card-phrase"
	SignalDebtKeyword               = "account-kind.debt-keyword"
	SignalInvestmentKeyword         = "account-kind.investment-keyword"
	SignalDepositKeyword            = "account-kind.deposit-keyword"
	SignalCardBrandKeyword          = "account-kind.card-brand-keyword"
	SignalCashKeyword               = "account-kind.cash-keyword"
	SignalBrokerageInstitution      = "account-kind.brokerage-institution"
	SignalNegativeBalanceCardIssuer = "account-kind.negative-balance-card-issuer"
	SignalDefaultCash               = "account-kind.default-cash"
)

// SignalReason maps one signal code to the plain-language sentence shown in
// the Inbox notice, following the analysis evidence reason style. Unknown
// codes fall back to a generic automatic-classification sentence.
func SignalReason(code string) string {
	switch code {
	case SignalBridgeTypeCard:
		return "The bank reported this account's type as a card."
	case SignalExplicitCardPhrase:
		return "The account name calls it a credit card."
	case SignalDebtKeyword:
		return "The account name mentions a loan or line of credit."
	case SignalInvestmentKeyword:
		return "The account name mentions an investment account."
	case SignalDepositKeyword:
		return "The account name mentions a checking or savings account."
	case SignalCardBrandKeyword:
		return "The account name mentions a card brand such as Visa or Mastercard."
	case SignalCashKeyword:
		return "The account name mentions cash."
	case SignalBrokerageInstitution:
		return "The bank is known for brokerage accounts."
	case SignalNegativeBalanceCardIssuer:
		return "The balance is negative and the bank is a known card issuer."
	case SignalDefaultCash:
		return "No card, loan, investment, or deposit wording was found, so it was treated as cash."
	default:
		return "This account was classified automatically when it was first synced."
	}
}

// InferAccountKind infers a model account kind for a newly provisioned
// bridge account. It is pure and conservative. Signal order:
//
//  1. an explicit bridge type hint naming a card (CardExtraTypes vocabulary)
//     names a credit card;
//  2. scanning the account name (with the type hint as extra text) then the
//     institution, in order:
//     a. explicit card phrases (credit card, charge card, rewards card, ...)
//     win outright;
//     b. debt keywords;
//     c. investment keywords;
//     d. explicit deposit keywords (checking, savings, money market);
//     e. brand-only card keywords (visa, mastercard, amex, american express,
//     sapphire) lose to deposit, debt, and investment keywords in the
//     same text; a known card-brand bank is not a card;
//     f. weak "cash" loses to a brand-only card keyword;
//  3. a brokerage-only institution defaults to investment when no cash
//     keyword contradicts it;
//  4. a negative first observed balance with no other signal reads as a
//     card at a known card issuer (the sign is supporting evidence only;
//     it never overrides keyword or type-hint evidence, and a negative
//     balance alone stays ambiguous between a card, a loan, and an
//     overdrawn cash account);
//  5. anything ambiguous stays cash, today's provisioning default.
//
// It never returns property. Keyword matching is whole-token; unknown
// spellings fall through to cash. A nil balance (unavailable at
// provision time) never changes the result.
func InferAccountKind(name, institution, typeHint string, balance *float64) types.AccountKind {
	kind, _ := InferAccountKindWithSignals(name, institution, typeHint, balance)
	return kind
}

// InferAccountKindWithSignals is InferAccountKind plus the signal codes
// naming the rule that fired. It makes exactly the same decision as
// InferAccountKind for every input; the signals only record why.
func InferAccountKindWithSignals(name, institution, typeHint string, balance *float64) (types.AccountKind, []string) {
	if CardExtraTypes[NormalizeCardExtraType(typeHint)] {
		return types.AccountKindCreditCard, []string{SignalBridgeTypeCard}
	}
	nameText := padded(normalizePhrase(name) + " " + normalizePhrase(typeHint))
	instText := padded(normalizePhrase(institution))
	texts := []string{nameText, instText}
	// 1. explicit card phrases win outright.
	for _, text := range texts {
		if hasAnyKeyword(text, explicitCardPhrases) {
			return types.AccountKindCreditCard, []string{SignalExplicitCardPhrase}
		}
	}
	// 2. debt keywords.
	for _, text := range texts {
		if hasAnyKeyword(text, debtKeywords) {
			return types.AccountKindDebt, []string{SignalDebtKeyword}
		}
	}
	// 3. investment keywords.
	for _, text := range texts {
		if hasAnyKeyword(text, investmentKeywords) {
			return types.AccountKindInvestment, []string{SignalInvestmentKeyword}
		}
	}
	// 4. explicit deposit keywords.
	for _, text := range texts {
		if hasAnyKeyword(text, strongCashKeywords) {
			return types.AccountKindCash, []string{SignalDepositKeyword}
		}
	}
	// 5. brand-only card keywords (lost to deposit/debt/investment above).
	for _, text := range texts {
		if !hasAnyKeyword(text, brandBankExclusions) && hasAnyKeyword(text, brandCardKeywords) {
			return types.AccountKindCreditCard, []string{SignalCardBrandKeyword}
		}
	}
	// 6. weak "cash" (loses to a brand-only card keyword above).
	for _, text := range texts {
		if hasKeyword(text, weakCashKeyword) {
			return types.AccountKindCash, []string{SignalCashKeyword}
		}
	}
	if hasAnyKeyword(instText, brokerageOnlyInstitutions) {
		return types.AccountKindInvestment, []string{SignalBrokerageInstitution}
	}
	if balance != nil && *balance < 0 {
		if _, ok := CardIssuerFor(name, institution); ok {
			return types.AccountKindCreditCard, []string{SignalNegativeBalanceCardIssuer}
		}
	}
	return types.AccountKindCash, []string{SignalDefaultCash}
}
