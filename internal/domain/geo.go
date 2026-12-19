package domain

import "strings"

// Region is where a request came from, as a state or union territory code ("INAP", "INKA"). It comes from the
// load balancer's client_region_subdivision, so it is only as trustworthy as the edge that set it.
type Region string

const (
	// RegionUnknown means no usable location arrived: header missing, empty, or edge headers not trusted.
	RegionUnknown Region = ""
	// RegionOther is a location that is not an Indian state or union territory in our table.
	RegionOther Region = "other"
)

// Geo is the parsed X-Client-Geo value, "{client_region_subdivision},{client_city}".
type Geo struct {
	Region Region
	City   string
}

// regionAliases folds renamed or merged codes into the one we report, so a state is never split in rules or logs.
var regionAliases = map[string]string{"CT": "CG", "OR": "OD", "TS": "TG", "UT": "UK", "DD": "DH", "DN": "DH"}

var indianRegionCodes = []string{
	"AN", "AP", "AR", "AS", "BR", "CG", "CH", "DH", "DL", "GA", "GJ", "HP",
	"HR", "JH", "JK", "KA", "KL", "LA", "LD", "MH", "ML", "MN", "MP", "MZ",
	"NL", "OD", "PB", "PY", "RJ", "SK", "TG", "TN", "TR", "UK", "UP", "WB",
}

// indianRegions maps every accepted spelling ("INAP", "INTS") to the code we report. It is built once and read-only.
var indianRegions = func() map[string]Region {
	m := make(map[string]Region, len(indianRegionCodes)+len(regionAliases))
	for _, c := range indianRegionCodes {
		m["IN"+c] = Region("IN" + c)
	}
	for alias, c := range regionAliases {
		m["IN"+alias] = Region("IN" + c)
	}
	return m
}()

// ParseGeo reads the header value. The region is always one of our table values or RegionOther, never the input, so
// header text cannot reach logs or rules. The city is kept for support only and is length-capped.
func ParseGeo(raw string) Geo {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Geo{Region: RegionUnknown}
	}
	region, city, _ := strings.Cut(raw, ",")
	region = strings.ToUpper(strings.TrimSpace(region))
	if region == "" {
		return Geo{Region: RegionUnknown}
	}
	g := Geo{Region: RegionOther, City: capCity(city)}
	if known, ok := indianRegions[region]; ok {
		g.Region = known
	}
	return g
}

func capCity(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// IsKnown reports whether the region is an Indian state or union territory we recognise.
func (r Region) IsKnown() bool { return r != RegionUnknown && r != RegionOther }
