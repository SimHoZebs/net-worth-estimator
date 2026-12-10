// Package cities owns the bundled GeoNames city dataset and its search.
//
// The dataset is one gzipped TSV embedded from cities15000.txt.gz, produced
// by scripts/refresh-cities. Each line carries, in order: geonameId, name,
// ASCII name (empty when identical to the name), alternate names joined by
// U+001F, admin1 display name, ISO country code, English country name, and
// population. GeoNames data is CC BY 4.0; see README.md in this directory.
package cities

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

//go:embed cities15000.txt.gz
var datasetGZ []byte

// Entry is one canonical city record.
type Entry struct {
	GeonameID   int
	Name        string
	ASCIIName   string
	Alternates  []string
	Region      string
	CountryCode string
	Country     string
	Population  int64
}

// ProfileCity renders the entry in the wire city shape.
func (e Entry) ProfileCity() types.ProfileCity {
	return types.ProfileCity{
		GeonameID:   e.GeonameID,
		Name:        e.Name,
		Region:      e.Region,
		CountryCode: e.CountryCode,
		Country:     e.Country,
	}
}

type searchEntry struct {
	entry     Entry
	nameNorm  string
	asciiNorm string
	altNorms  []string
}

var (
	loadOnce  sync.Once
	loaded    []searchEntry
	byIDIndex map[int]Entry
	// prefixIndex buckets entry positions by the first two runes of any
	// searchable form, so a search scans one bucket instead of the dataset.
	prefixIndex map[string][]int
	loadErr     error
)

func ensureLoaded() {
	loadOnce.Do(func() {
		loaded, byIDIndex, loadErr = load()
		if loadErr == nil {
			prefixIndex = buildPrefixIndex(loaded)
		}
	})
	if loadErr != nil {
		panic(fmt.Sprintf("load embedded city dataset: %v", loadErr))
	}
}

func load() ([]searchEntry, map[int]Entry, error) {
	gz, err := gzip.NewReader(bytes.NewReader(datasetGZ))
	if err != nil {
		return nil, nil, err
	}
	defer gz.Close()
	raw, err := io.ReadAll(gz)
	if err != nil {
		return nil, nil, err
	}
	entries := []searchEntry{}
	byID := map[int]Entry{}
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 8 {
			return nil, nil, fmt.Errorf("city line has %d fields, want 8", len(fields))
		}
		id, err := strconv.Atoi(fields[0])
		if err != nil {
			return nil, nil, fmt.Errorf("city %q: %w", fields[0], err)
		}
		population, err := strconv.ParseInt(fields[7], 10, 64)
		if err != nil {
			return nil, nil, fmt.Errorf("city %d population: %w", id, err)
		}
		var alternates []string
		if fields[3] != "" {
			alternates = strings.Split(fields[3], "\x1f")
		}
		entry := Entry{
			GeonameID:   id,
			Name:        fields[1],
			ASCIIName:   fields[2],
			Alternates:  alternates,
			Region:      fields[4],
			CountryCode: fields[5],
			Country:     fields[6],
			Population:  population,
		}
		altNorms := make([]string, len(alternates))
		for i, alt := range alternates {
			altNorms[i] = normalize(alt)
		}
		entries = append(entries, searchEntry{
			entry:     entry,
			nameNorm:  normalize(entry.Name),
			asciiNorm: normalize(entry.ASCIIName),
			altNorms:  altNorms,
		})
		byID[id] = entry
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	if len(entries) == 0 {
		return nil, nil, fmt.Errorf("embedded city dataset is empty")
	}
	return entries, byID, nil
}

// Count reports how many cities the dataset holds, loading it once.
func Count() int {
	ensureLoaded()
	return len(loaded)
}

// ByID returns the canonical city for a GeoNames id.
func ByID(id int) (types.ProfileCity, bool) {
	ensureLoaded()
	entry, ok := byIDIndex[id]
	if !ok {
		return types.ProfileCity{}, false
	}
	return entry.ProfileCity(), true
}

// buildPrefixIndex buckets each entry once per distinct two-rune form
// prefix. Forms shorter than two runes can never match a valid query.
func buildPrefixIndex(entries []searchEntry) map[string][]int {
	index := map[string][]int{}
	seen := map[string]struct{}{}
	add := func(pos int, form string) {
		runes := []rune(form)
		if len(runes) < 2 {
			return
		}
		key := string(runes[:2])
		seenKey := key + "\x00" + strconv.Itoa(pos)
		if _, dup := seen[seenKey]; dup {
			return
		}
		seen[seenKey] = struct{}{}
		index[key] = append(index[key], pos)
	}
	for pos, candidate := range entries {
		add(pos, candidate.nameNorm)
		add(pos, candidate.asciiNorm)
		for _, alt := range candidate.altNorms {
			add(pos, alt)
		}
	}
	return index
}

func prefixKey(normalized string) string {
	runes := []rune(normalized)
	if len(runes) < 2 {
		return ""
	}
	return string(runes[:2])
}

// Search finds cities by case- and accent-insensitive prefix match on the
// city name, ASCII name, and alternate names. A query shorter than two runes
// after trimming matches nothing. Results rank exact-name matches first,
// then population descending, then name. The limit is clamped to 1..20 with
// 8 as the default for a non-positive limit.
func Search(query string, limit int) []types.ProfileCity {
	trimmed := strings.TrimSpace(query)
	if utf8.RuneCountInString(trimmed) < 2 {
		return []types.ProfileCity{}
	}
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	ensureLoaded()
	needle := normalize(trimmed)
	type match struct {
		entry Entry
		tier  int
	}
	matches := []match{}
	for _, pos := range prefixIndex[prefixKey(needle)] {
		candidate := loaded[pos]
		tier := -1
		switch {
		case needle == candidate.nameNorm || (candidate.asciiNorm != "" && needle == candidate.asciiNorm):
			tier = 0
		case strings.HasPrefix(candidate.nameNorm, needle) ||
			(candidate.asciiNorm != "" && strings.HasPrefix(candidate.asciiNorm, needle)):
			tier = 1
		default:
			for _, alt := range candidate.altNorms {
				if strings.HasPrefix(alt, needle) {
					tier = 2
					break
				}
			}
		}
		if tier >= 0 {
			matches = append(matches, match{entry: candidate.entry, tier: tier})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].tier != matches[j].tier {
			return matches[i].tier < matches[j].tier
		}
		if matches[i].entry.Population != matches[j].entry.Population {
			return matches[i].entry.Population > matches[j].entry.Population
		}
		if matches[i].entry.Name != matches[j].entry.Name {
			return matches[i].entry.Name < matches[j].entry.Name
		}
		return matches[i].entry.GeonameID < matches[j].entry.GeonameID
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]types.ProfileCity, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.entry.ProfileCity())
	}
	return out
}

// normalize folds case and common Latin diacritics so prefix comparison is
// case- and accent-insensitive. Only the first differing expansion matters
// for the goal: accented Latin letters fold to their base letter.
func normalize(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if unicode.Is(unicode.Mn, r) {
			// Combining marks fold onto their base letter so NFD input
			// (e.g. u + combining diaeresis) matches precomposed NFC.
			continue
		}
		switch r {
		case 'æ', 'Æ':
			b.WriteString("ae")
			continue
		case 'œ', 'Œ':
			b.WriteString("oe")
			continue
		case 'ß', 'ẞ':
			b.WriteString("ss")
			continue
		case 'þ', 'Þ':
			b.WriteString("th")
			continue
		}
		b.WriteRune(foldRune(unicode.ToLower(r)))
	}
	return b.String()
}

func foldRune(r rune) rune {
	switch r {
	case 'à', 'á', 'â', 'ã', 'ä', 'å', 'ā', 'ă', 'ą', 'ǎ', 'ȁ', 'ȃ', 'ạ', 'ả', 'ấ', 'ầ', 'ẩ', 'ẫ', 'ậ', 'ắ', 'ằ', 'ẳ', 'ẵ', 'ặ':
		return 'a'
	case 'ç', 'ć', 'ĉ', 'ċ', 'č':
		return 'c'
	case 'ď', 'đ', 'ð':
		return 'd'
	case 'è', 'é', 'ê', 'ë', 'ē', 'ĕ', 'ė', 'ę', 'ě', 'ȅ', 'ȇ', 'ẹ', 'ẻ', 'ẽ', 'ế', 'ề', 'ể', 'ễ', 'ệ':
		return 'e'
	case 'ĝ', 'ğ', 'ġ', 'ģ':
		return 'g'
	case 'ĥ', 'ħ':
		return 'h'
	case 'ì', 'í', 'î', 'ï', 'ĩ', 'ī', 'ĭ', 'į', 'ı', 'ǐ', 'ȉ', 'ȋ', 'ị', 'ỉ':
		return 'i'
	case 'ĵ':
		return 'j'
	case 'ķ':
		return 'k'
	case 'ĺ', 'ļ', 'ľ', 'ŀ', 'ł':
		return 'l'
	case 'ñ', 'ń', 'ņ', 'ň':
		return 'n'
	case 'ò', 'ó', 'ô', 'õ', 'ö', 'ø', 'ō', 'ŏ', 'ő', 'ǒ', 'ȍ', 'ȏ', 'ọ', 'ỏ', 'ố', 'ồ', 'ổ', 'ỗ', 'ộ', 'ớ', 'ờ', 'ở', 'ỡ', 'ợ':
		return 'o'
	case 'ŕ', 'ŗ', 'ř':
		return 'r'
	case 'ś', 'ŝ', 'ş', 'š':
		return 's'
	case 'ţ', 'ť', 'ŧ':
		return 't'
	case 'ù', 'ú', 'û', 'ü', 'ũ', 'ū', 'ŭ', 'ů', 'ű', 'ų', 'ǔ', 'ȕ', 'ȗ', 'ụ', 'ủ', 'ứ', 'ừ', 'ử', 'ữ', 'ự':
		return 'u'
	case 'ý', 'ÿ', 'ŷ':
		return 'y'
	case 'ź', 'ż', 'ž':
		return 'z'
	default:
		return r
	}
}
