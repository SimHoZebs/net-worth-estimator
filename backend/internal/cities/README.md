# City dataset

`cities15000.txt.gz` is a compact gzipped TSV embedded with `go:embed`,
produced by `scripts/refresh-cities` from the GeoNames dump at
`https://download.geonames.org/export/dump/` (`cities15000.zip`,
`admin1CodesASCII.txt`, `countryInfo.txt`).

Each line carries, in order: geonameId, name, ASCII name (empty when
identical to the name), alternate names joined by U+001F, admin1 display
name, ISO 3166-1 alpha-2 country code, English country name, and population.

Alternate names are filtered to keep the embedded file small: Latin-script
alternates (every rune at most U+024F) of at most 40 runes, deduplicated,
excluding duplicates of the name or ASCII name, capped at 12 per city. When
more than 12 survive, up to 4 closest to the city name and up to 8 native
spellings containing a non-ASCII letter are kept, with remaining slots
filled in source order (see `scripts/refresh-cities` for the exact rules).
Other-script transliterations in the dump are not carried; the city name
and ASCII name always are.

## Attribution and source date

GeoNames data is licensed under the Creative Commons Attribution 4.0
International license (CC BY 4.0). Source: GeoNames geographical database,
<https://www.geonames.org/>, dump downloaded 2026-12-09; the latest GeoNames
modification date inside that dump is 2026-12-09.

34,272 cities are carried, with 150,221 alternate names. The gzipped file
is 1,269,208 bytes (raw TSV 3,369,546 bytes). Refresh with
`scripts/refresh-cities` and update this section with the new dump date and
sizes.
