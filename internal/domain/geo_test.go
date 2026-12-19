package domain

import "testing"

func TestParseGeo(t *testing.T) {
	cases := []struct {
		in     string
		region Region
		city   string
	}{
		{"INAP,Guntur", "INAP", "Guntur"},
		{" inap , Vijayawada ", "INAP", "Vijayawada"},
		{"INTS,Hyderabad", "INTG", "Hyderabad"}, // renamed code folds into the reported one
		{"INDD,Daman", "INDH", "Daman"},
		{"USCA,San Jose", RegionOther, "San Jose"},
		{"<script>", RegionOther, ""}, // input text never becomes the region
		{",Mumbai", RegionUnknown, ""},
		{"", RegionUnknown, ""},
	}
	for _, c := range cases {
		g := ParseGeo(c.in)
		if g.Region != c.region || g.City != c.city {
			t.Errorf("ParseGeo(%q) = %+v, want region %q city %q", c.in, g, c.region, c.city)
		}
	}
}

func TestRegionIsKnown(t *testing.T) {
	if !Region("INAP").IsKnown() || RegionOther.IsKnown() || RegionUnknown.IsKnown() {
		t.Fatal("IsKnown must be true only for table regions")
	}
}
