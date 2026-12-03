package simplefin

import (
	"strings"
	"unicode"
)

// merchantPrefixes wrap the merchant in a card descriptor. They carry the
// processor, not the merchant, so the join drops them before comparing.
var merchantPrefixes = map[string]bool{
	"CLOVER":  true,
	"DD":      true,
	"IC":      true,
	"PAYPAL":  true,
	"PP":      true,
	"SHOPIFY": true,
	"SP":      true,
	"SQ":      true,
	"SQUARE":  true,
	"STRIPE":  true,
	"TOAST":   true,
	"TST":     true,
}

// merchantTokenAliases expands common bank abbreviations so one descriptor can meet another.
var merchantTokenAliases = map[string]string{
	"AMZN":     "AMAZON",
	"MKTP":     "MARKETPLACE",
	"MKTPL":    "MARKETPLACE",
	"MKTPLACE": "MARKETPLACE",
}

// merchantNoise carries bank lifecycle or card-network meaning, not merchant
// identity; holds add it around the name, posted descriptors usually drop it.
var merchantNoise = map[string]bool{
	"ACH":           true,
	"AMEX":          true,
	"AUTH":          true,
	"AUTHORIZATION": true,
	"AUTHORIZED":    true,
	"CARD":          true,
	"CHECKCARD":     true,
	"CREDIT":        true,
	"DEBIT":         true,
	"DISCOVER":      true,
	"HOLD":          true,
	"MASTERCARD":    true,
	"ONLINE":        true,
	"PAYMENT":       true,
	"PENDING":       true,
	"PMT":           true,
	"POS":           true,
	"PRE":           true,
	"PREAUTH":       true,
	"PURCHASE":      true,
	"RECURRENCE":    true,
	"RECURRING":     true,
	"TEMP":          true,
	"TEMPORARY":     true,
	"VISA":          true,
	"WEB":           true,
}

// merchantKey reduces a bank descriptor to at most two leading tokens that
// identify the merchant; tokens with digits are never merchant identity.
func merchantKey(name string) []string {
	tokens := strings.FieldsFunc(strings.ToUpper(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for len(tokens) > 0 && merchantPrefixes[tokens[0]] {
		tokens = tokens[1:]
	}
	key := tokens[:0]
	for _, token := range tokens {
		if merchantNoise[token] {
			continue
		}
		if strings.IndexFunc(token, unicode.IsDigit) >= 0 {
			continue
		}
		if alias, ok := merchantTokenAliases[token]; ok {
			token = alias
		}
		key = append(key, token)
		if len(key) == 2 {
			break
		}
	}
	return key
}

func namesContainNormalized(left, right string) bool {
	return strings.Contains(left, right) || strings.Contains(right, left)
}

// Strict containment rule for settled-to-settled dedup: a descriptor
// change can be a genuine second charge.
func merchantNamesContain(a, b string) bool {
	left := strings.ToUpper(strings.TrimSpace(a))
	right := strings.ToUpper(strings.TrimSpace(b))
	return left != "" && right != "" && namesContainNormalized(left, right)
}

// merchantNamesMatch reports whether two descriptors name the same merchant:
// exact containment, or merchant keys agreeing on every token of the shorter
// key, so "LYFT *TEMP AUTH HOLD" meets "LYFT *STANDARD" but "BISTRO UPTOWN"
// never joins "BISTRO DOWNTOWN".
func merchantNamesMatch(a, b string) bool {
	left := strings.ToUpper(strings.TrimSpace(a))
	right := strings.ToUpper(strings.TrimSpace(b))
	if left == "" || right == "" {
		return false
	}
	if namesContainNormalized(left, right) {
		return true
	}
	leftKey := merchantKey(left)
	rightKey := merchantKey(right)
	if len(leftKey) == 0 || len(rightKey) == 0 {
		return false
	}
	shared := len(leftKey)
	if len(rightKey) < shared {
		shared = len(rightKey)
	}
	for i := 0; i < shared; i++ {
		if leftKey[i] != rightKey[i] {
			return false
		}
	}
	return true
}
